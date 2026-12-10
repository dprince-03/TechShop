package recommendations

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/dprince-03/techshop/backend/internal/platform/auth"
	"github.com/dprince-03/techshop/backend/internal/platform/httpx"
	"github.com/dprince-03/techshop/backend/internal/platform/kit"
	"github.com/dprince-03/techshop/backend/internal/store"
)

// Status is the recommender connection as staff see it (never the token).
type Status struct {
	Configured    bool                                `json:"configured" doc:"Whether RECS_API_URL is set"`
	ActiveVersion *ActiveVersion                      `json:"activeVersion,omitempty"`
	StaleAfter    string                              `json:"staleAfter" doc:"Older results fall back to Go's rules"`
	Runs          []store.PersonalisationRecImportRun `json:"runs"`
}

// ActiveVersion is the result set shoppers are seeing.
type ActiveVersion struct {
	SourceVersion string     `json:"sourceVersion"`
	TrainedAt     time.Time  `json:"trainedAt"`
	ActivatedAt   *time.Time `json:"activatedAt,omitempty"`
	Fresh         bool       `json:"fresh"`
}

// StatusOf reports configuration, the active version and the last pulls.
func (s *Service) StatusOf(ctx context.Context) (Status, error) {
	out := Status{Configured: s.d.Cfg.RecsAPIURL != "", StaleAfter: s.d.Cfg.RecsStaleAfter.String()}
	v, err := s.d.Q.RecsActiveVersion(ctx)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
	case err != nil:
		return out, err
	default:
		src := ""
		if v.SourceVersion != nil {
			src = *v.SourceVersion
		}
		out.ActiveVersion = &ActiveVersion{SourceVersion: src, TrainedAt: v.TrainedAt, ActivatedAt: v.ActivatedAt,
			Fresh: v.TrainedAt.After(s.now().Add(-s.d.Cfg.RecsStaleAfter))}
	}
	out.Runs, err = s.d.Q.RecsRecentRuns(ctx, 10)
	return out, err
}

// Routes implements kit.Module.
func (s *Service) Routes(r *kit.Routes) {
	httpx.Register(r.Public, httpx.Op{ID: "recommendations", Method: http.MethodGet, Path: "/api/v1/recommendations",
		Tag: "Recommendations", Auth: []string{auth.AudMarket, auth.AudWholesale, auth.AudCustomerApp}, Optional: true,
		Summary: "One shelf of recommended products (for you, trending, similar, bought together)"},
		func(ctx context.Context, in *struct {
			Surface  string `query:"surface" required:"true" enum:"home_for_you,trending,pdp_similar,pdp_bundle"`
			Product  string `query:"product" maxLength:"200" doc:"Anchor product slug (product-page shelves)"`
			Category string `query:"category" maxLength:"200" doc:"Category slug (trending only)"`
			State    string `query:"state" pattern:"^[A-Z]{2}$" doc:"Delivery state code, e.g. LA (trending only; ignored with a category)"`
			Limit    int    `query:"limit" minimum:"1" maximum:"12" default:"8"`
		}) (*struct{ Body Shelf }, error) {
			q := ShelfQuery{Surface: in.Surface, Product: in.Product, Category: in.Category, State: in.State, Limit: in.Limit}
			if p := httpx.PrincipalFrom(ctx); p != nil {
				q.UserID = &p.UserID // personal only with consent; checked in Shelf
			}
			out, err := s.Shelf(ctx, q)
			return &struct{ Body Shelf }{out}, err
		})
	s.exportRoutes(r)

	op := func(o httpx.Op) httpx.Op {
		o.Tag = "Staff · Recommendations"
		o.Auth = []string{auth.AudStaff}
		o.Perm = "recs.manage"
		return o
	}
	httpx.Register(r.Public, op(httpx.Op{ID: "recsStatus", Method: http.MethodGet, Path: "/api/v1/staff/recommendations/status",
		Summary: "Recommender connection, the result set in use and recent pulls"}),
		func(ctx context.Context, _ *struct{}) (*struct{ Body Status }, error) {
			out, err := s.StatusOf(ctx)
			return &struct{ Body Status }{out}, err
		})
	httpx.Register(r.Public, op(httpx.Op{ID: "recsPull", Method: http.MethodPost, Path: "/api/v1/staff/recommendations/pull",
		Summary: "Pull the latest results from the recommender now"}),
		func(ctx context.Context, _ *struct{}) (*struct{ Body RunResult }, error) {
			out, err := s.Pull(ctx)
			return &struct{ Body RunResult }{out}, err
		})
}
