package recommendations

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/riverqueue/river"

	"github.com/dprince-03/techshop/backend/internal/platform/uow"
	"github.com/dprince-03/techshop/backend/internal/store"
)

// The results contract (docs/recommendations.md §4.2). The recommender serves, behind a bearer
// token:
//
//	GET {RECS_API_URL}/v1/results/latest            -> 200 Manifest, or 204 when nothing is ready
//	GET {RECS_API_URL}/v1/results/{version}/records -> 200 NDJSON, one Record per line
//
// Go validates everything: unknown or non-catalogue products are dropped, and the whole set is
// rejected when too much is wrong, so a bad training run never reaches shoppers.

// Manifest describes one finished result set.
type Manifest struct {
	Version     string          `json:"version"`
	TrainedAt   time.Time       `json:"trainedAt"`
	DataCutoff  time.Time       `json:"dataCutoff"`
	CodeVersion string          `json:"codeVersion"`
	Metrics     json.RawMessage `json:"metrics"`
	RowCounts   json.RawMessage `json:"rowCounts"`
}

// Record is one line of the records stream: item_neighbour, popularity, subject_candidate
// (a personal "for you" candidate, keyed by the pseudonymous subject id from the export) or
// item_vector (an item embedding for session re-ranking). Other types, such as ranker_model,
// are skipped until Go uses them.
type Record struct {
	Type               string     `json:"type"`
	Kind               string     `json:"kind,omitempty"`
	Window             string     `json:"window,omitempty"`
	SubjectID          string     `json:"subjectId,omitempty"`
	ProductID          uuid.UUID  `json:"productId"`
	NeighbourProductID uuid.UUID  `json:"neighbourProductId,omitempty"`
	CategoryID         *uuid.UUID `json:"categoryId,omitempty"`
	StateCode          *string    `json:"stateCode,omitempty"`
	Score              float64    `json:"score"`
	Rank               int        `json:"rank"`
	Vector             []float64  `json:"vector,omitempty"`
}

// resultSet is the validated content of one result set, ready to write.
type resultSet struct {
	neighbours []store.RecsCopyNeighboursParams
	popularity []store.RecsCopyPopularityParams
	candidates []store.RecsCopySubjectCandidatesParams
	vectors    []store.RecsCopyItemVectorsParams
}

func (r resultSet) rows() int {
	return len(r.neighbours) + len(r.popularity) + len(r.candidates) + len(r.vectors)
}

// Limits keep one pull bounded in memory and time.
const (
	maxRecords      = 2_000_000
	maxLineBytes    = 64 << 10
	maxBodyBytes    = 512 << 20
	maxManifest     = 64 << 10
	maxRank         = 1000
	maxDroppedShare = 0.05 // reject the set when more than 5% of usable rows are invalid
	minVectorDims   = 8    // rec_item_vectors allows 8-512 dimensions
	maxVectorDims   = 512
)

var versionRe = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,100}$`)

// Run outcomes, as stored in personalisation.rec_import_runs.
const (
	RunImported = "imported"
	RunUpToDate = "up_to_date"
	RunRejected = "rejected"
	RunFailed   = "failed"
)

// RunResult is what one pull did.
type RunResult struct {
	Status        string `json:"status" enum:"imported,up_to_date,rejected,failed"`
	SourceVersion string `json:"sourceVersion,omitempty"`
	RowsImported  int    `json:"rowsImported"`
	RowsDropped   int    `json:"rowsDropped"`
	Detail        string `json:"detail,omitempty"`
}

// errRejected marks a result set that arrived but failed validation.
type errRejected struct{ reason string }

func (e errRejected) Error() string { return e.reason }

func newClient() *http.Client {
	return &http.Client{
		Timeout: 10 * time.Minute, // the records stream can be large; the manifest call has its own deadline
		// Never follow a redirect: the token must only ever go to the configured host.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// Pull checks the recommender for a new result set and imports it. Every call is recorded.
func (s *Service) Pull(ctx context.Context) (RunResult, error) {
	if s.d.Cfg.RecsAPIURL == "" {
		return RunResult{Status: RunFailed, Detail: "the recommender is not configured (RECS_API_URL)"}, nil
	}
	runID, err := s.d.Q.RecsStartRun(ctx)
	if err != nil {
		return RunResult{}, err
	}
	res := s.pull(ctx)
	if err := s.d.Q.RecsFinishRun(context.WithoutCancel(ctx), store.RecsFinishRunParams{
		ID: runID, Status: res.Status, SourceVersion: optional(res.SourceVersion),
		RowsImported: int32(res.RowsImported), RowsDropped: int32(res.RowsDropped), Detail: optional(res.Detail),
	}); err != nil {
		return res, err
	}
	level := s.d.Logger.Info
	if res.Status == RunFailed || res.Status == RunRejected {
		level = s.d.Logger.Warn
	}
	level("recs pull", "status", res.Status, "version", res.SourceVersion, "imported", res.RowsImported, "dropped", res.RowsDropped, "detail", res.Detail)
	return res, nil
}

func (s *Service) pull(ctx context.Context) RunResult {
	m, ok, err := s.fetchManifest(ctx)
	if err != nil {
		return failure(err, "")
	}
	if !ok {
		return RunResult{Status: RunUpToDate, Detail: "no results ready"}
	}
	if known, err := s.d.Q.RecsVersionKnown(ctx, &m.Version); err != nil {
		return failure(err, m.Version)
	} else if known {
		return RunResult{Status: RunUpToDate, SourceVersion: m.Version}
	}
	set, dropped, err := s.fetchRecords(ctx, m)
	if err != nil {
		res := failure(err, m.Version)
		res.RowsDropped = dropped // say how much was wrong when a set is rejected
		return res
	}
	if err := s.activate(ctx, m, set); err != nil {
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23505" { // another pull imported it first
			return RunResult{Status: RunUpToDate, SourceVersion: m.Version}
		}
		return failure(err, m.Version)
	}
	return RunResult{Status: RunImported, SourceVersion: m.Version, RowsImported: set.rows(), RowsDropped: dropped}
}

func failure(err error, version string) RunResult {
	var rej errRejected
	if errors.As(err, &rej) {
		return RunResult{Status: RunRejected, SourceVersion: version, Detail: rej.reason}
	}
	return RunResult{Status: RunFailed, SourceVersion: version, Detail: err.Error()}
}

func (s *Service) get(ctx context.Context, path string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(s.d.Cfg.RecsAPIURL, "/")+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+s.d.Cfg.RecsAPIToken)
	resp, err := s.http.Do(req)
	if err != nil {
		// Drop the URL wrapper: the message stays short and never repeats request details.
		return nil, fmt.Errorf("recommender unreachable: %w", errors.Unwrap(err))
	}
	return resp, nil
}

func (s *Service) fetchManifest(ctx context.Context) (Manifest, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	resp, err := s.get(ctx, "/v1/results/latest")
	if err != nil {
		return Manifest{}, false, err
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case http.StatusNoContent:
		return Manifest{}, false, nil
	case http.StatusOK:
	default:
		return Manifest{}, false, fmt.Errorf("recommender answered %d for the manifest", resp.StatusCode)
	}
	var m Manifest
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxManifest)).Decode(&m); err != nil {
		return Manifest{}, false, errRejected{"manifest is not valid JSON"}
	}
	return m, true, s.checkManifest(m)
}

func (s *Service) checkManifest(m Manifest) error {
	switch {
	case !versionRe.MatchString(m.Version):
		return errRejected{"manifest version is missing or has unexpected characters"}
	case m.TrainedAt.IsZero() || m.TrainedAt.After(s.now().Add(5*time.Minute)):
		return errRejected{"manifest trainedAt is missing or in the future"}
	case m.DataCutoff.IsZero() || m.DataCutoff.After(m.TrainedAt):
		return errRejected{"manifest dataCutoff is missing or after trainedAt"}
	case m.CodeVersion == "" || len(m.CodeVersion) > 100:
		return errRejected{"manifest codeVersion is missing or too long"}
	}
	return nil
}

// fetchRecords streams and validates the records. It returns the usable rows and how many
// usable-type rows were dropped as invalid.
func (s *Service) fetchRecords(ctx context.Context, m Manifest) (resultSet, int, error) {
	resp, err := s.get(ctx, "/v1/results/"+url.PathEscape(m.Version)+"/records")
	if err != nil {
		return resultSet{}, 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return resultSet{}, 0, fmt.Errorf("recommender answered %d for the records", resp.StatusCode)
	}

	var recs []Record
	sc := bufio.NewScanner(io.LimitReader(resp.Body, maxBodyBytes))
	sc.Buffer(make([]byte, 0, 64<<10), maxLineBytes)
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		if len(recs) == maxRecords {
			return resultSet{}, 0, errRejected{fmt.Sprintf("more than %d records", maxRecords)}
		}
		var r Record
		if err := json.Unmarshal(line, &r); err != nil {
			return resultSet{}, 0, errRejected{fmt.Sprintf("record %d is not valid JSON", len(recs)+1)}
		}
		recs = append(recs, r)
	}
	if err := sc.Err(); err != nil {
		return resultSet{}, 0, errRejected{"records stream is unreadable: " + err.Error()}
	}

	refs, err := s.references(ctx, recs)
	if err != nil {
		return resultSet{}, 0, err
	}
	set, dropped := validate(recs, refs, m.TrainedAt)
	usable := set.rows() + dropped
	if set.rows() == 0 {
		return resultSet{}, dropped, errRejected{"no usable records"}
	}
	if float64(dropped)/float64(usable) > maxDroppedShare {
		return resultSet{}, dropped, errRejected{fmt.Sprintf("%d of %d records are invalid (over %.0f%%)", dropped, usable, maxDroppedShare*100)}
	}
	return set, dropped, nil
}

// consentingSubjects maps the subject ids in the set to users who still consent to
// personalisation now. Anyone who withdrew since the export, or deleted their account, is left
// out, so their candidates are never stored.
func (s *Service) consentingSubjects(ctx context.Context, recs []Record) (map[string]uuid.UUID, error) {
	seen := map[string]bool{}
	var ids []string
	for _, r := range recs {
		if r.Type == "subject_candidate" && r.SubjectID != "" && !seen[r.SubjectID] {
			seen[r.SubjectID] = true
			ids = append(ids, r.SubjectID)
		}
	}
	out := map[string]uuid.UUID{}
	for start := 0; start < len(ids); start += 10_000 {
		rows, err := s.d.Q.RecsResolveSubjects(ctx, ids[start:min(start+10_000, len(ids))])
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			out[r.SubjectID] = r.UserID
		}
	}
	return out, nil
}

// refs is what a result set may point at: live products, consenting subjects, product categories
// and Nigerian states. Rows pointing anywhere else are dropped, so the foreign keys never fail.
type refs struct {
	live       map[uuid.UUID]bool
	subjects   map[string]uuid.UUID
	categories map[uuid.UUID]bool
	states     map[string]bool
}

func (s *Service) references(ctx context.Context, recs []Record) (refs, error) {
	var r refs
	var err error
	if r.live, err = s.liveProducts(ctx, recs); err != nil {
		return r, err
	}
	if r.subjects, err = s.consentingSubjects(ctx, recs); err != nil {
		return r, err
	}
	var cats []uuid.UUID
	seen := map[uuid.UUID]bool{}
	for _, rec := range recs {
		if rec.CategoryID != nil && !seen[*rec.CategoryID] {
			seen[*rec.CategoryID] = true
			cats = append(cats, *rec.CategoryID)
		}
	}
	r.categories = map[uuid.UUID]bool{}
	if len(cats) > 0 {
		known, err := s.d.Q.RecsKnownCategories(ctx, cats)
		if err != nil {
			return r, err
		}
		for _, id := range known {
			r.categories[id] = true
		}
	}
	codes, err := s.d.Q.RecsStateCodes(ctx)
	if err != nil {
		return r, err
	}
	r.states = make(map[string]bool, len(codes))
	for _, c := range codes {
		r.states[c] = true
	}
	return r, nil
}

// liveProducts looks up which referenced products are live catalogue products.
func (s *Service) liveProducts(ctx context.Context, recs []Record) (map[uuid.UUID]bool, error) {
	seen := map[uuid.UUID]bool{}
	var ids []uuid.UUID
	for _, r := range recs {
		for _, id := range []uuid.UUID{r.ProductID, r.NeighbourProductID} {
			if id != uuid.Nil && !seen[id] {
				seen[id] = true
				ids = append(ids, id)
			}
		}
	}
	live := map[uuid.UUID]bool{}
	for start := 0; start < len(ids); start += 10_000 {
		rows, err := s.d.Q.RecsCatalogueProducts(ctx, ids[start:min(start+10_000, len(ids))])
		if err != nil {
			return nil, err
		}
		for _, id := range rows {
			live[id] = true
		}
	}
	return live, nil
}

// validate keeps well-formed rows about live products and counts the rest. Personal candidates
// for subjects who no longer consent are skipped without counting as invalid: that is a choice
// the person made, not a fault in the set.
func validate(recs []Record, ref refs, computedAt time.Time) (resultSet, int) {
	live, subjects := ref.live, ref.subjects
	var set resultSet
	dropped := 0
	type nKey struct {
		kind    string
		product uuid.UUID
		rank    int
	}
	type pKey struct {
		window   string
		category uuid.UUID
		state    string
		rank     int
	}
	type cKey struct {
		subject string
		rank    int
	}
	nSeen, pSeen, cSeen, vSeen := map[nKey]bool{}, map[pKey]bool{}, map[cKey]bool{}, map[uuid.UUID]bool{}
	dims := 0 // every vector in a set has the same length as the first good one
	okScore := func(f float64) bool { return !math.IsNaN(f) && !math.IsInf(f, 0) && math.Abs(f) < math.MaxFloat32 }
	okRank := func(r int) bool { return r >= 1 && r <= maxRank }
	for _, r := range recs {
		switch r.Type {
		case "item_neighbour":
			k := nKey{r.Kind, r.ProductID, r.Rank}
			if (r.Kind != "similar" && r.Kind != "bought_together" && r.Kind != "also_viewed") ||
				!live[r.ProductID] || !live[r.NeighbourProductID] || r.ProductID == r.NeighbourProductID ||
				!okRank(r.Rank) || !okScore(r.Score) || nSeen[k] {
				dropped++
				continue
			}
			nSeen[k] = true
			set.neighbours = append(set.neighbours, store.RecsCopyNeighboursParams{
				Kind: r.Kind, ProductID: r.ProductID, NeighbourProductID: r.NeighbourProductID, Score: float32(r.Score), Rank: int16(r.Rank),
			})
		case "popularity":
			var cat uuid.UUID
			if r.CategoryID != nil {
				cat = *r.CategoryID
			}
			state := ""
			if r.StateCode != nil {
				state = *r.StateCode
			}
			k := pKey{r.Window, cat, state, r.Rank}
			// Site-wide, per product category or per state; a category or state Go doesn't know is dropped.
			if (r.Window != "7d" && r.Window != "30d") || (r.CategoryID != nil && !ref.categories[cat]) ||
				(r.StateCode != nil && !ref.states[state]) || !live[r.ProductID] || !okRank(r.Rank) || !okScore(r.Score) || pSeen[k] {
				dropped++
				continue
			}
			pSeen[k] = true
			set.popularity = append(set.popularity, store.RecsCopyPopularityParams{
				ComputedAt: computedAt, PopularityWindow: r.Window, CategoryID: r.CategoryID, StateCode: r.StateCode, ProductID: r.ProductID,
				Score: float32(r.Score), Rank: int16(r.Rank),
			})
		case "subject_candidate":
			k := cKey{r.SubjectID, r.Rank}
			if r.SubjectID == "" || !live[r.ProductID] || !okRank(r.Rank) || !okScore(r.Score) || cSeen[k] {
				dropped++
				continue
			}
			cSeen[k] = true
			user, ok := subjects[r.SubjectID]
			if !ok {
				continue // withdrew consent, deleted the account, or unknown: never stored
			}
			set.candidates = append(set.candidates, store.RecsCopySubjectCandidatesParams{
				UserID: user, ProductID: r.ProductID, Score: float32(r.Score), Rank: int16(r.Rank),
			})
		case "item_vector":
			n := len(r.Vector)
			if !live[r.ProductID] || vSeen[r.ProductID] || n < minVectorDims || n > maxVectorDims || (dims != 0 && n != dims) || !finite(r.Vector) {
				dropped++
				continue
			}
			dims = n
			vSeen[r.ProductID] = true
			v := make([]float32, n)
			for i, x := range r.Vector {
				v[i] = float32(x)
			}
			set.vectors = append(set.vectors, store.RecsCopyItemVectorsParams{ProductID: r.ProductID, Vector: v})
		default:
			// Known future types and unknown ones alike: not used yet, not an error.
		}
	}
	return set, dropped
}

func finite(v []float64) bool {
	for _, x := range v {
		if math.IsNaN(x) || math.IsInf(x, 0) || math.Abs(x) >= math.MaxFloat32 {
			return false
		}
	}
	return true
}

// activate writes the set and switches to it in one transaction: shoppers see either the old
// results or the new ones, never a half-written mix. The previous version is kept for rollback.
func (s *Service) activate(ctx context.Context, m Manifest, set resultSet) error {
	metrics, counts := m.Metrics, m.RowCounts
	if !json.Valid(metrics) {
		metrics = json.RawMessage(`{}`)
	}
	if !json.Valid(counts) {
		counts = json.RawMessage(`{}`)
	}
	return s.d.Runner.Run(ctx, func(tx *uow.Tx) error {
		id, err := tx.Q.RecsInsertVersion(ctx, store.RecsInsertVersionParams{
			TrainedAt: m.TrainedAt, DataCutoff: m.DataCutoff, CodeVersion: m.CodeVersion,
			Metrics: metrics, RowCounts: counts, SourceVersion: &m.Version,
		})
		if err != nil {
			return err
		}
		for i := range set.neighbours {
			set.neighbours[i].ModelVersionID = id
		}
		for i := range set.candidates {
			set.candidates[i].ModelVersionID = id
		}
		for i := range set.vectors {
			set.vectors[i].ModelVersionID = id
		}
		if _, err := tx.Q.RecsCopyNeighbours(ctx, set.neighbours); err != nil {
			return err
		}
		if _, err := tx.Q.RecsCopySubjectCandidates(ctx, set.candidates); err != nil {
			return err
		}
		if _, err := tx.Q.RecsCopyItemVectors(ctx, set.vectors); err != nil {
			return err
		}
		if len(set.popularity) > 0 { // a set without popularity keeps the previous popularity
			if err := tx.Q.RecsClearPopularity(ctx); err != nil {
				return err
			}
			if _, err := tx.Q.RecsCopyPopularity(ctx, set.popularity); err != nil {
				return err
			}
		}
		if err := tx.Q.RecsRetireActive(ctx); err != nil {
			return err
		}
		if err := tx.Q.RecsActivate(ctx, id); err != nil {
			return err
		}
		return tx.Q.RecsPruneRetired(ctx)
	})
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// PullArgs is the scheduled pull.
type PullArgs struct{}

// Kind identifies the job.
func (PullArgs) Kind() string { return "recommendations.pull" }

// PullWorker runs the pull and trims old run records.
type PullWorker struct {
	river.WorkerDefaults[PullArgs]
	s *Service
}

// Work pulls once. Failures are recorded on the run, not retried: the next scheduled pull is
// the retry, and the current results keep serving meanwhile.
func (w *PullWorker) Work(ctx context.Context, _ *river.Job[PullArgs]) error {
	if _, err := w.s.Pull(ctx); err != nil {
		return err
	}
	return w.s.d.Q.RecsPruneRuns(ctx)
}
