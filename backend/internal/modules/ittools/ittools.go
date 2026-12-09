// Package ittools is the staff IT screen's backend: feature flags (stored, audited, read on the
// server), which integrations are configured (never their secrets), and API, job and
// recommender health. Everything here needs it.flags. Plan: docs/plan.md "M7 slice 5".
package ittools

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/dprince-03/techshop/backend/internal/modules/recommendations"
	"github.com/dprince-03/techshop/backend/internal/platform/auth"
	"github.com/dprince-03/techshop/backend/internal/platform/config"
	"github.com/dprince-03/techshop/backend/internal/platform/httpx"
	"github.com/dprince-03/techshop/backend/internal/platform/jobs"
	"github.com/dprince-03/techshop/backend/internal/platform/kit"
	"github.com/dprince-03/techshop/backend/internal/platform/outbox"
	"github.com/dprince-03/techshop/backend/internal/platform/uow"
	"github.com/dprince-03/techshop/backend/internal/store"
)

// flagTTL bounds how stale another API instance's view of a flag can be after a change.
const flagTTL = 30 * time.Second

// Service is the IT tools module.
type Service struct {
	d    *kit.Deps
	recs *recommendations.Service

	mu    sync.Mutex
	cache map[string]cachedFlag
}

type cachedFlag struct {
	on bool
	at time.Time
}

// New builds the module.
func New(d *kit.Deps, recs *recommendations.Service) *Service {
	return &Service{d: d, recs: recs, cache: map[string]cachedFlag{}}
}

// Name implements kit.Module.
func (s *Service) Name() string { return "it" }

// Jobs implements kit.Module.
func (s *Service) Jobs(*jobs.Registry) {}

// Events implements kit.Module.
func (s *Service) Events(*outbox.Relay) {}

// Enabled reports whether a flag is on, for server-side checks. It fails closed: an unknown
// flag or a database error reads as off, so a broken lookup never switches a feature on.
func (s *Service) Enabled(ctx context.Context, key string) bool {
	s.mu.Lock()
	c, ok := s.cache[key]
	s.mu.Unlock()
	if ok && time.Since(c.at) < flagTTL {
		return c.on
	}
	on, err := s.d.Q.ItFlagEnabled(ctx, key)
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			s.d.Logger.Warn("feature flag read failed; treating as off", "flag", key, "err", err)
		}
		on = false
	}
	s.mu.Lock()
	s.cache[key] = cachedFlag{on: on, at: time.Now()}
	s.mu.Unlock()
	return on
}

// Flag is one feature flag as staff see it.
type Flag struct {
	Key         string    `json:"key"`
	Description string    `json:"description"`
	Enabled     bool      `json:"enabled"`
	UpdatedAt   time.Time `json:"updatedAt"`
	UpdatedBy   string    `json:"updatedBy,omitempty" doc:"Name of the staff member who last changed it"`
}

// Flags lists every flag. Flags are created by migrations only, so each one is known to code.
func (s *Service) Flags(ctx context.Context) ([]Flag, error) {
	rows, err := s.d.Q.ItListFlags(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Flag, 0, len(rows))
	for _, r := range rows {
		out = append(out, Flag{Key: r.Key, Description: r.Description, Enabled: r.Enabled, UpdatedAt: r.UpdatedAt, UpdatedBy: r.UpdatedByName})
	}
	return out, nil
}

// SetFlag switches a flag on or off and records who did it.
func (s *Service) SetFlag(ctx context.Context, key string, enabled bool) error {
	p := httpx.PrincipalFrom(ctx)
	if p == nil {
		return httpx.Unauthenticated("sign in")
	}
	err := s.d.Runner.Run(ctx, func(tx *uow.Tx) error {
		before, err := tx.Q.ItFlagEnabled(ctx, key)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.E(404, "flag_not_found", "no such flag")
		}
		if err != nil {
			return err
		}
		if _, err := tx.Q.ItSetFlag(ctx, store.ItSetFlagParams{Key: key, Enabled: enabled, UpdatedBy: &p.UserID}); err != nil {
			return err
		}
		tx.AfterCommit(func() {
			s.mu.Lock()
			delete(s.cache, key)
			s.mu.Unlock()
		})
		return tx.Audit("feature_flag.set", "feature_flag", key, map[string]bool{"before": before, "after": enabled})
	})
	return err
}

// Integration is one outside service: how it is set up, never its credentials.
type Integration struct {
	Name       string `json:"name"`
	Purpose    string `json:"purpose"`
	Provider   string `json:"provider"`
	Mode       string `json:"mode" enum:"live,fake,off" doc:"live: real calls; fake: local stand-in; off: not used"`
	Configured bool   `json:"configured" doc:"Credentials or settings the mode needs are present"`
}

// Integrations reports each outside service from configuration alone (no live calls).
func Integrations(c *config.Config) []Integration {
	set := func(vals ...string) bool {
		for _, v := range vals {
			if v == "" {
				return false
			}
		}
		return true
	}
	mode := func(provider string, fakes ...string) string {
		switch {
		case provider == "" || provider == "none" || provider == "off":
			return "off"
		case slices.Contains(fakes, provider):
			return "fake"
		}
		return "live"
	}
	var out []Integration
	payMode := "live"
	if c.PaymentsFake {
		payMode = "fake"
	}
	for _, p := range []struct {
		key, name string
		creds     []string
	}{
		{"paystack", "Paystack", []string{c.PaystackSecretKey}},
		{"moniepoint", "Moniepoint (Monnify)", []string{c.MonnifyAPIKey, c.MonnifySecretKey, c.MonnifyContractCode, c.MonnifyBaseURL}},
		{"opay", "OPay", []string{c.OPayPublicKey, c.OPaySecretKey}},
	} {
		m := payMode
		if !slices.Contains(c.PaymentsEnabledProviders, p.key) {
			m = "off"
		}
		out = append(out, Integration{Name: p.name, Purpose: "Payments", Provider: p.key, Mode: m, Configured: m != "live" || set(p.creds...)})
	}
	add := func(name, purpose, provider, m string, configured bool) {
		out = append(out, Integration{Name: name, Purpose: purpose, Provider: provider, Mode: m, Configured: m != "live" || configured})
	}
	add("SMS", "Codes and order texts", c.SMSProvider, mode(c.SMSProvider, "fake", "log"), set(c.TermiiAPIKey, c.TermiiSenderID))
	add("Email", "Receipts and notices", c.EmailProvider, mode(c.EmailProvider, "fake", "log"), set(c.EmailFrom))
	add("Push", "App notifications", c.PushProvider, mode(c.PushProvider, "fake", "log"), set(c.ExpoAccessToken))
	add("File storage", "Photos and documents", c.StorageProvider, mode(c.StorageProvider, "fake", "local"), set(c.S3AccessKeyID, c.S3SecretAccessKey))
	add("Key management", "Encrypting sensitive fields", c.KMSProvider, mode(c.KMSProvider, "local"), true)
	// "manual" KYC is staff reviewing documents: a real process, so it reads as live.
	add("Identity checks", "Seller and buyer KYC", c.KYCProvider, mode(c.KYCProvider, "fake"), true)
	add("Delivery carrier", "Shipping labels and tracking", c.CarrierProvider, mode(c.CarrierProvider, "fake"), true)
	recsMode := "off"
	if c.RecsAPIURL != "" {
		recsMode = "live"
	}
	add("Recommender results", "Product shelves", "recommendation", recsMode, set(c.RecsAPIToken))
	return out
}

// Health is the API, job and recommender picture for the IT screen.
type Health struct {
	CheckedAt    time.Time                          `json:"checkedAt"`
	Database     Probe                              `json:"database"`
	Outbox       store.PlatformOutboxLagRow         `json:"outbox"`
	JobBacklog   store.ItJobBacklogRow              `json:"jobBacklog"`
	JobStates    []store.PlatformListJobsSummaryRow `json:"jobStates"`
	JobProblems  []store.ItJobProblemsRow           `json:"jobProblems" doc:"Failed jobs in the last 24 hours, by kind (no error text)"`
	Recommender  recommendations.Status             `json:"recommender"`
	Integrations []Integration                      `json:"integrations"`
	Environment  string                             `json:"environment"`
}

// Probe is one timed check.
type Probe struct {
	Up        bool  `json:"up"`
	LatencyMs int64 `json:"latencyMs"`
}

// HealthOf gathers the picture. Each part is independent; a slow part is bounded by ctx.
func (s *Service) HealthOf(ctx context.Context) (Health, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out := Health{CheckedAt: time.Now().UTC(), Integrations: Integrations(s.d.Cfg), Environment: s.d.Cfg.Env}
	start := time.Now()
	out.Database.Up = s.d.Pool.Ping(ctx) == nil
	out.Database.LatencyMs = time.Since(start).Milliseconds()
	var err error
	if out.Outbox, err = s.d.Q.PlatformOutboxLag(ctx); err != nil {
		return out, err
	}
	if out.JobBacklog, err = s.d.Q.ItJobBacklog(ctx); err != nil {
		return out, err
	}
	if out.JobStates, err = s.d.Q.PlatformListJobsSummary(ctx); err != nil {
		return out, err
	}
	if out.JobProblems, err = s.d.Q.ItJobProblems(ctx); err != nil {
		return out, err
	}
	out.Recommender, err = s.recs.StatusOf(ctx)
	return out, err
}

// Routes implements kit.Module.
func (s *Service) Routes(r *kit.Routes) {
	op := func(o httpx.Op) httpx.Op {
		o.Tag = "Staff · IT"
		o.Auth = []string{auth.AudStaff}
		o.Perm = "it.flags"
		return o
	}
	httpx.Register(r.Public, op(httpx.Op{ID: "itFlags", Method: http.MethodGet, Path: "/api/v1/staff/it/flags", Summary: "Feature flags"}),
		func(ctx context.Context, _ *struct{}) (*struct{ Body []Flag }, error) {
			out, err := s.Flags(ctx)
			return &struct{ Body []Flag }{out}, err
		})
	httpx.Register(r.Public, op(httpx.Op{ID: "itSetFlag", Method: http.MethodPut, Path: "/api/v1/staff/it/flags/{key}", Summary: "Switch a feature flag on or off (audited)"}),
		func(ctx context.Context, in *struct {
			Key  string `path:"key" maxLength:"100"`
			Body struct {
				Enabled bool `json:"enabled"`
			}
		}) (*struct{ Body []Flag }, error) {
			if err := s.SetFlag(ctx, in.Key, in.Body.Enabled); err != nil {
				return nil, err
			}
			out, err := s.Flags(ctx)
			return &struct{ Body []Flag }{out}, err
		})
	httpx.Register(r.Public, op(httpx.Op{ID: "itHealth", Method: http.MethodGet, Path: "/api/v1/staff/it/health",
		Summary: "Database, outbox, jobs, recommender and which integrations are configured (no secrets)"}),
		func(ctx context.Context, _ *struct{}) (*struct{ Body Health }, error) {
			out, err := s.HealthOf(ctx)
			return &struct{ Body Health }{out}, err
		})
}
