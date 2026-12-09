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

// Record is one line of the records stream. Types other than item_neighbour and popularity
// (subject_candidate, item_vector, ranker_model) are counted and skipped until Go uses them.
type Record struct {
	Type               string     `json:"type"`
	Kind               string     `json:"kind,omitempty"`
	Window             string     `json:"window,omitempty"`
	ProductID          uuid.UUID  `json:"productId"`
	NeighbourProductID uuid.UUID  `json:"neighbourProductId,omitempty"`
	CategoryID         *uuid.UUID `json:"categoryId,omitempty"`
	StateCode          *string    `json:"stateCode,omitempty"`
	Score              float64    `json:"score"`
	Rank               int        `json:"rank"`
}

// Limits keep one pull bounded in memory and time.
const (
	maxRecords      = 2_000_000
	maxLineBytes    = 64 << 10
	maxBodyBytes    = 512 << 20
	maxManifest     = 64 << 10
	maxRank         = 1000
	maxDroppedShare = 0.05 // reject the set when more than 5% of usable rows are invalid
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
	neighbours, popularity, dropped, err := s.fetchRecords(ctx, m)
	if err != nil {
		res := failure(err, m.Version)
		res.RowsDropped = dropped // say how much was wrong when a set is rejected
		return res
	}
	if err := s.activate(ctx, m, neighbours, popularity); err != nil {
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23505" { // another pull imported it first
			return RunResult{Status: RunUpToDate, SourceVersion: m.Version}
		}
		return failure(err, m.Version)
	}
	return RunResult{Status: RunImported, SourceVersion: m.Version, RowsImported: len(neighbours) + len(popularity), RowsDropped: dropped}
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
func (s *Service) fetchRecords(ctx context.Context, m Manifest) ([]store.RecsCopyNeighboursParams, []store.RecsCopyPopularityParams, int, error) {
	resp, err := s.get(ctx, "/v1/results/"+url.PathEscape(m.Version)+"/records")
	if err != nil {
		return nil, nil, 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, nil, 0, fmt.Errorf("recommender answered %d for the records", resp.StatusCode)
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
			return nil, nil, 0, errRejected{fmt.Sprintf("more than %d records", maxRecords)}
		}
		var r Record
		if err := json.Unmarshal(line, &r); err != nil {
			return nil, nil, 0, errRejected{fmt.Sprintf("record %d is not valid JSON", len(recs)+1)}
		}
		recs = append(recs, r)
	}
	if err := sc.Err(); err != nil {
		return nil, nil, 0, errRejected{"records stream is unreadable: " + err.Error()}
	}

	live, err := s.liveProducts(ctx, recs)
	if err != nil {
		return nil, nil, 0, err
	}
	n, p, dropped := validate(recs, live, m.TrainedAt)
	usable := len(n) + len(p) + dropped
	if usable == 0 || len(n)+len(p) == 0 {
		return nil, nil, dropped, errRejected{"no usable records"}
	}
	if float64(dropped)/float64(usable) > maxDroppedShare {
		return nil, nil, dropped, errRejected{fmt.Sprintf("%d of %d records are invalid (over %.0f%%)", dropped, usable, maxDroppedShare*100)}
	}
	return n, p, dropped, nil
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

// validate keeps well-formed rows about live products and counts the rest.
func validate(recs []Record, live map[uuid.UUID]bool, computedAt time.Time) ([]store.RecsCopyNeighboursParams, []store.RecsCopyPopularityParams, int) {
	var neighbours []store.RecsCopyNeighboursParams
	var popularity []store.RecsCopyPopularityParams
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
	nSeen, pSeen := map[nKey]bool{}, map[pKey]bool{}
	okScore := func(f float64) bool { return !math.IsNaN(f) && !math.IsInf(f, 0) && math.Abs(f) < math.MaxFloat32 }
	for _, r := range recs {
		switch r.Type {
		case "item_neighbour":
			k := nKey{r.Kind, r.ProductID, r.Rank}
			if (r.Kind != "similar" && r.Kind != "bought_together" && r.Kind != "also_viewed") ||
				!live[r.ProductID] || !live[r.NeighbourProductID] || r.ProductID == r.NeighbourProductID ||
				r.Rank < 1 || r.Rank > maxRank || !okScore(r.Score) || nSeen[k] {
				dropped++
				continue
			}
			nSeen[k] = true
			neighbours = append(neighbours, store.RecsCopyNeighboursParams{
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
			// Category- and state-level popularity need FK checks Go doesn't run yet: site-wide only.
			if (r.Window != "7d" && r.Window != "30d") || r.CategoryID != nil || r.StateCode != nil ||
				!live[r.ProductID] || r.Rank < 1 || r.Rank > maxRank || !okScore(r.Score) || pSeen[k] {
				dropped++
				continue
			}
			pSeen[k] = true
			popularity = append(popularity, store.RecsCopyPopularityParams{
				ComputedAt: computedAt, PopularityWindow: r.Window, ProductID: r.ProductID, Score: float32(r.Score), Rank: int16(r.Rank),
			})
		default:
			// Known future types and unknown ones alike: not used yet, not an error.
		}
	}
	return neighbours, popularity, dropped
}

// activate writes the set and switches to it in one transaction: shoppers see either the old
// results or the new ones, never a half-written mix. The previous version is kept for rollback.
func (s *Service) activate(ctx context.Context, m Manifest, neighbours []store.RecsCopyNeighboursParams, popularity []store.RecsCopyPopularityParams) error {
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
		for i := range neighbours {
			neighbours[i].ModelVersionID = id
		}
		if _, err := tx.Q.RecsCopyNeighbours(ctx, neighbours); err != nil {
			return err
		}
		if len(popularity) > 0 { // a set without popularity keeps the previous popularity
			if err := tx.Q.RecsClearPopularity(ctx); err != nil {
				return err
			}
			if _, err := tx.Q.RecsCopyPopularity(ctx, popularity); err != nil {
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
