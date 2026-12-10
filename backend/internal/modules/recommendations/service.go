// Package recommendations serves product shelves (for you, trending, similar, bought together),
// exports pseudonymised training data to the Python recommender and pulls its finished results
// on a schedule. Go owns serving: imported results are used while fresh, Go's own rules fill gaps
// and take over when the recommender is down or stale, and staff pins and blocks always apply. Plan: docs/recommendations.md §4–5.
package recommendations

import (
	"context"
	"net/http"
	"time"

	"github.com/riverqueue/river"

	"github.com/dprince-03/techshop/backend/internal/platform/jobs"
	"github.com/dprince-03/techshop/backend/internal/platform/kit"
	"github.com/dprince-03/techshop/backend/internal/platform/outbox"
)

// Service is the recommendations module.
type Service struct {
	d       *kit.Deps
	http    *http.Client
	now     func() time.Time
	flags   func(ctx context.Context, key string) bool // feature flags (IT tools); nil = all off
	breaker breaker                                    // live scoring circuit breaker
}

// UseFlags connects the feature-flag reader. It is set after construction because the IT tools
// module, which owns the flags, itself reads this module's status.
func (s *Service) UseFlags(read func(ctx context.Context, key string) bool) { s.flags = read }

// New builds the module.
func New(d *kit.Deps) *Service {
	return &Service{d: d, http: newClient(), now: time.Now}
}

// Name implements kit.Module.
func (s *Service) Name() string { return "recommendations" }

// Jobs registers the pull from the recommender, only when its URL is configured.
func (s *Service) Jobs(reg *jobs.Registry) {
	river.AddWorker(reg.Workers, &PullWorker{s: s})
	if s.d.Cfg.RecsAPIURL == "" {
		return
	}
	reg.Every(s.d.Cfg.RecsPullEvery, func() (river.JobArgs, *river.InsertOpts) {
		return PullArgs{}, &river.InsertOpts{UniqueOpts: river.UniqueOpts{ByPeriod: s.d.Cfg.RecsPullEvery}}
	})
}

// Events implements kit.Module.
func (s *Service) Events(*outbox.Relay) {}
