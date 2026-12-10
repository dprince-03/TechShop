package recommendations

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"github.com/dprince-03/techshop/backend/internal/platform/auth"
	"github.com/dprince-03/techshop/backend/internal/platform/httpx"
	"github.com/dprince-03/techshop/backend/internal/platform/kit"
	"github.com/dprince-03/techshop/backend/internal/store"
	"github.com/dprince-03/techshop/backend/pkg/crypto"
)

// Exports feed the recommender's nightly training (docs/recommendations.md §4.2). They are served
// only on the internal listener, to a machine client holding the `recs.export` scope, and carry
// no personal data:
//   - people appear only as subject ids, an HMAC of the user id under RECS_PSEUDONYM_KEY, and only
//     when their latest personalisation consent is granted; everyone else is anonymous;
//   - sessions and orders appear only as group ids (another HMAC), which tie together the products
//     of one visit or one basket for "bought together" and "also viewed", and can't be reversed;
//   - no names, phones, emails, addresses, IPs, search text, prices paid or order numbers.
//
// The key never leaves Go: imported personal candidates are mapped back through rec_subjects.

// ExportScope is the service-token scope the recommender needs.
const ExportScope = "recs.export"

const (
	exportPage        = 5_000
	defaultExportDays = 180
	maxExportDays     = 400 // raw events are kept 13 months
)

// CatalogueRow is one line of the catalogue export.
type CatalogueRow struct {
	ProductID   uuid.UUID       `json:"productId"`
	CategoryID  uuid.UUID       `json:"categoryId"`
	CategoryIDs []uuid.UUID     `json:"categoryIds" doc:"The category and its parents"`
	Brand       string          `json:"brand,omitempty"`
	Title       string          `json:"title"`
	Attributes  json.RawMessage `json:"attributes" doc:"Spec values by attribute key"`
	PriceKobo   *int64          `json:"priceKobo,omitempty" doc:"Lowest retail offer"`
	RatingAvg   float64         `json:"ratingAvg"`
	RatingCount int32           `json:"ratingCount"`
	InStock     bool            `json:"inStock"`
	SellerTypes []string        `json:"sellerTypes"`
	Conditions  []string        `json:"conditions"`
	CreatedAt   time.Time       `json:"createdAt"`
}

// InteractionRow is one line of the interactions export.
type InteractionRow struct {
	SubjectID  string    `json:"subjectId,omitempty" doc:"Pseudonymous person; only with personalisation consent"`
	GroupID    string    `json:"groupId" doc:"Pseudonymous visit or order, for items seen or bought together"`
	Event      string    `json:"event" enum:"product_view,add_to_cart,save,begin_checkout,purchase,rec_click,search_click"`
	ProductID  uuid.UUID `json:"productId"`
	Quantity   int32     `json:"quantity,omitempty"`
	OccurredAt time.Time `json:"occurredAt" doc:"Truncated to the minute"`
	StateCode  string    `json:"stateCode,omitempty"`
	Source     string    `json:"source" enum:"event,order"`
}

// ImpressionRow is one product shown on a shelf, for training the ranker.
type ImpressionRow struct {
	ListID    string    `json:"listId" doc:"Pseudonymous id of one visitor's view of one shelf"`
	SubjectID string    `json:"subjectId" doc:"Pseudonymous person (always set: only consenting signed-in shoppers are exported)"`
	Surface   string    `json:"surface"`
	Strategy  string    `json:"strategy,omitempty" doc:"How the shelf was built when shown"`
	ProductID uuid.UUID `json:"productId"`
	Position  int32     `json:"position" doc:"0-based place on the shelf"`
	Clicked   bool      `json:"clicked" doc:"The visitor opened this product from this shelf"`
	ShownAt   time.Time `json:"shownAt" doc:"Truncated to the minute"`
}

// pseudonym returns a stable, URL-safe id for a value under the export key. Each kind (subject,
// group) uses its own prefix, so ids of different kinds never match.
func pseudonym(key, kind, value string) string {
	return base64.RawURLEncoding.EncodeToString(crypto.HMAC(key, kind+":"+value))[:32]
}

func (s *Service) exportRoutes(r *kit.Routes) {
	op := func(o httpx.Op) httpx.Op {
		o.Method, o.Tag, o.Auth, o.Scope = http.MethodGet, "Internal · Recommender", []string{auth.AudInternal}, ExportScope
		return o
	}
	httpx.Register(r.Internal, op(httpx.Op{ID: "recsExportCatalogue", Path: "/internal/recs/export/catalogue",
		Summary: "Live retail catalogue as NDJSON (no vehicles)"}),
		func(ctx context.Context, _ *struct{}) (*huma.StreamResponse, error) {
			return ndjson(func(w *bufio.Writer) error { return s.exportCatalogue(ctx, w) }), nil
		})
	httpx.Register(r.Internal, op(httpx.Op{ID: "recsExportInteractions", Path: "/internal/recs/export/interactions",
		Summary: "Pseudonymised product events and order lines as NDJSON"}),
		func(ctx context.Context, in *exportWindow) (*huma.StreamResponse, error) {
			since, until, err := s.window(in)
			if err != nil {
				return nil, err
			}
			return ndjson(func(w *bufio.Writer) error { return s.exportInteractions(ctx, w, since, until) }), nil
		})
	httpx.Register(r.Internal, op(httpx.Op{ID: "recsExportImpressions", Path: "/internal/recs/export/impressions",
		Summary: "Pseudonymised shelf impressions labelled with clicks, as NDJSON (for the ranker)"}),
		func(ctx context.Context, in *exportWindow) (*huma.StreamResponse, error) {
			since, until, err := s.window(in)
			if err != nil {
				return nil, err
			}
			return ndjson(func(w *bufio.Writer) error { return s.exportImpressions(ctx, w, since, until) }), nil
		})
}

type exportWindow struct {
	Since time.Time `query:"since" doc:"Start (default 180 days ago, at most 400)"`
	Until time.Time `query:"until" doc:"End, exclusive (default now)"`
}

// window checks an export's time window; exports that carry people need the pseudonym key.
func (s *Service) window(in *exportWindow) (since, until time.Time, err error) {
	if s.d.Cfg.RecsPseudonymKey == "" {
		return since, until, httpx.E(http.StatusServiceUnavailable, "export_disabled", "RECS_PSEUDONYM_KEY is not set")
	}
	until = in.Until
	if until.IsZero() || until.After(s.now()) {
		until = s.now()
	}
	since = in.Since
	if since.IsZero() {
		since = until.AddDate(0, 0, -defaultExportDays)
	}
	if since.Before(until.AddDate(0, 0, -maxExportDays)) || !since.Before(until) {
		return since, until, httpx.Invalid("bad_window", "since must be before until and at most 400 days earlier")
	}
	return since, until, nil
}

// ndjson streams rows written by fill. A failure part-way ends the stream early; the client
// detects it because the last line is the {"end":true} trailer only on success.
func ndjson(fill func(w *bufio.Writer) error) *huma.StreamResponse {
	return &huma.StreamResponse{Body: func(hc huma.Context) {
		hc.SetHeader("Content-Type", "application/x-ndjson")
		hc.SetHeader("Cache-Control", "no-store")
		hc.SetStatus(http.StatusOK)
		w := bufio.NewWriterSize(hc.BodyWriter(), 64<<10)
		if err := fill(w); err != nil {
			_ = w.Flush()
			return
		}
		_, _ = w.WriteString(`{"end":true}` + "\n")
		_ = w.Flush()
	}}
}

func writeLine(w *bufio.Writer, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, _ = w.Write(b)
	return w.WriteByte('\n')
}

func (s *Service) exportCatalogue(ctx context.Context, w *bufio.Writer) error {
	after := uuid.Nil
	for {
		rows, err := s.d.Q.RecsExportCatalogue(ctx, store.RecsExportCatalogueParams{AfterID: after, MaxRows: exportPage})
		if err != nil {
			return err
		}
		for _, r := range rows {
			row := CatalogueRow{ProductID: r.ProductID, CategoryID: r.CategoryID, CategoryIDs: r.CategoryIds, Title: r.Title,
				Attributes: r.Attrs, PriceKobo: r.MinPriceKobo, RatingAvg: r.RatingAvg, RatingCount: r.RatingCount, InStock: r.InStock,
				SellerTypes: r.SellerTypes, Conditions: r.Conditions, CreatedAt: r.CreatedAt}
			if r.BrandName != nil {
				row.Brand = *r.BrandName
			}
			if err := writeLine(w, row); err != nil {
				return err
			}
			after = r.ProductID
		}
		if len(rows) < exportPage {
			return nil
		}
	}
}

// subjects hands out subject ids and records the ones handed out in rec_subjects, page by page,
// so personal candidates can be mapped back on import.
type subjects struct {
	s       *Service
	pending map[uuid.UUID]string
}

func (s *Service) newSubjects() *subjects { return &subjects{s: s, pending: map[uuid.UUID]string{}} }

// id is the person's subject id, or "" for a guest or someone without personalisation consent.
func (x *subjects) id(user uuid.UUID, personal bool) string {
	if !personal || user == uuid.Nil {
		return ""
	}
	id, ok := x.pending[user]
	if !ok {
		id = pseudonym(x.s.d.Cfg.RecsPseudonymKey, "subject", user.String())
		x.pending[user] = id
	}
	return id
}

func (x *subjects) flush(ctx context.Context) error {
	if len(x.pending) == 0 {
		return nil
	}
	p := store.RecsUpsertSubjectsParams{}
	for u, id := range x.pending {
		p.UserIds, p.SubjectIds = append(p.UserIds, u), append(p.SubjectIds, id)
	}
	clear(x.pending)
	return x.s.d.Q.RecsUpsertSubjects(ctx, p)
}

// exportImpressions writes shelf impressions of consenting signed-in shoppers, each labelled
// with whether it was clicked. A list is one visitor's view of one shelf response.
func (s *Service) exportImpressions(ctx context.Context, w *bufio.Writer, since, until time.Time) error {
	key := s.d.Cfg.RecsPseudonymKey
	subs := s.newSubjects()
	var after int64
	for {
		rows, err := s.d.Q.RecsExportImpressions(ctx, store.RecsExportImpressionsParams{AfterID: after, Since: since, Until: until, MaxRows: exportPage})
		if err != nil {
			return err
		}
		for _, r := range rows {
			row := ImpressionRow{ListID: pseudonym(key, "list", r.AnonymousID.String()+"/"+r.RecRequestID), SubjectID: subs.id(r.PersonID, true),
				Surface: r.Surface, Strategy: r.Strategy, ProductID: r.ProductID, Position: r.Position, Clicked: r.Clicked,
				ShownAt: r.OccurredAt.UTC().Truncate(time.Minute)}
			if err := writeLine(w, row); err != nil {
				return err
			}
			after = r.ID
		}
		if err := subs.flush(ctx); err != nil {
			return err
		}
		if len(rows) < exportPage {
			return nil
		}
	}
}

// exportInteractions writes product events, then order lines. Subject ids handed out are recorded
// in rec_subjects, page by page, so personal candidates can be mapped back on import.
func (s *Service) exportInteractions(ctx context.Context, w *bufio.Writer, since, until time.Time) error {
	key := s.d.Cfg.RecsPseudonymKey
	subs := s.newSubjects()
	subject, flush := subs.id, func() error { return subs.flush(ctx) }

	var afterEvent int64
	for {
		rows, err := s.d.Q.RecsExportEvents(ctx, store.RecsExportEventsParams{AfterID: afterEvent, Since: since, Until: until, MaxRows: exportPage})
		if err != nil {
			return err
		}
		for _, r := range rows {
			visit := r.AnonymousID.String() + "/" + r.OccurredAt.UTC().Format(time.DateOnly)
			if r.SessionID != nil && *r.SessionID != "" {
				visit = r.AnonymousID.String() + "/" + *r.SessionID
			}
			row := InteractionRow{SubjectID: subject(r.PersonID, r.Personal), GroupID: pseudonym(key, "visit", visit), Event: r.EventType,
				ProductID: r.ProductID, OccurredAt: r.OccurredAt.UTC().Truncate(time.Minute), Source: "event"}
			if r.StateCode != nil {
				row.StateCode = *r.StateCode
			}
			if err := writeLine(w, row); err != nil {
				return err
			}
			afterEvent = r.ID
		}
		if err := flush(); err != nil {
			return err
		}
		if len(rows) < exportPage {
			break
		}
	}

	afterOrder := uuid.Nil
	const ordersPerPage = 1_000
	for {
		rows, err := s.d.Q.RecsExportOrderLines(ctx, store.RecsExportOrderLinesParams{AfterID: afterOrder, Since: since, Until: until, MaxOrders: ordersPerPage})
		if err != nil {
			return err
		}
		orders := 0
		for _, r := range rows {
			if r.OrderID != afterOrder {
				orders++
				afterOrder = r.OrderID
			}
			if r.ProductID == uuid.Nil {
				continue // no catalogue lines (e.g. only a car)
			}
			user := uuid.Nil
			if r.CustomerUserID != nil {
				user = *r.CustomerUserID
			}
			row := InteractionRow{SubjectID: subject(user, r.Personal), GroupID: pseudonym(key, "order", r.OrderID.String()), Event: "purchase",
				ProductID: r.ProductID, Quantity: r.Quantity, OccurredAt: r.PlacedAt.UTC().Truncate(time.Minute), Source: "order"}
			if err := writeLine(w, row); err != nil {
				return err
			}
		}
		if err := flush(); err != nil {
			return err
		}
		if orders < ordersPerPage {
			return nil
		}
	}
}
