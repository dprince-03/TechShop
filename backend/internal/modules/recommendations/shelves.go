package recommendations

import (
	"time"

	"context"
	"errors"
	"math"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/dprince-03/techshop/backend/internal/modules/catalog"
	"github.com/dprince-03/techshop/backend/internal/platform/httpx"
	"github.com/dprince-03/techshop/backend/internal/store"
)

// Surfaces (shelves) served today (docs/recommendations.md §5).
const (
	SurfaceForYou   = "home_for_you" // personal for signed-in shoppers who consent; trending otherwise
	SurfaceTrending = "trending"
	SurfaceSimilar  = "pdp_similar"
	SurfaceBundle   = "pdp_bundle"
)

// Strategy says where a shelf's items came from, so quality can be compared per source.
const (
	StrategyModel      = "model"      // the recommender's imported results
	StrategyPopularity = "popularity" // the recommender's imported popularity
	StrategyRules      = "rules"      // Go's own SQL rules
	// StrategyCompatibility: the shelf leads with accessories the catalogue team verified as fitting.
	StrategyCompatibility = "compatibility"
	StrategyNone          = "none" // nothing to show; the client hides the shelf
)

const (
	defaultLimit = 8
	maxLimit     = 12
	perBrandCap  = 3 // variety: at most this many items of one brand, unless the shelf would run short
)

// Shelf is one recommendation row.
type Shelf struct {
	Surface  string `json:"surface"`
	Strategy string `json:"strategy" enum:"model,popularity,rules,compatibility,none"`
	Personal bool   `json:"personal" doc:"Built from this shopper's own activity (home_for_you only)"`
	// RequestID ties the shelf's rec_impression and rec_click events together, so the ranker can
	// learn which shown products were opened (exported as labelled lists).
	RequestID string                   `json:"requestId,omitempty" doc:"Send with this shelf's rec_impression and rec_click events"`
	Items     []catalog.ProductSummary `json:"items"`
}

// ShelfQuery asks for one shelf.
type ShelfQuery struct {
	Surface  string
	Product  string     // anchor product slug, for product-page shelves
	Category string     // optional category slug, for trending
	State    string     // optional delivery state code, for trending (site-wide only)
	UserID   *uuid.UUID // signed-in shopper, if any (home_for_you)
	Limit    int
}

// shopper is what a personal shelf knows about the person asking: only set when they are signed
// in and their latest personalisation consent is granted.
type shopper struct {
	user    uuid.UUID
	subject string      // pseudonymous id the recommender knows them by, if exported yet
	recent  []uuid.UUID // latest viewed, saved or carted products, newest first
}

// Shelf builds one shelf: candidates from the freshest source, topped up from Go's rules,
// staff blocks removed, staff pins first, brand variety, in-stock retail products only.
func (s *Service) Shelf(ctx context.Context, in ShelfQuery) (Shelf, error) {
	limit := in.Limit
	if limit <= 0 {
		limit = defaultLimit
	}
	limit = min(limit, maxLimit)
	out := Shelf{Surface: in.Surface, Strategy: StrategyNone, Items: []catalog.ProductSummary{}}

	var anchor *uuid.UUID
	if in.Surface == SurfaceSimilar || in.Surface == SurfaceBundle {
		if in.Product == "" {
			return out, httpx.Invalid("product_required", "this shelf needs a product")
		}
		id, err := s.d.Q.RecsProductBySlug(ctx, in.Product)
		if errors.Is(err, pgx.ErrNoRows) {
			return out, nil // unknown or archived product: nothing to recommend, not an error
		}
		if err != nil {
			return out, err
		}
		anchor = &id
	}
	var who *shopper
	if in.Surface == SurfaceForYou && in.UserID != nil {
		var err error
		if who, err = s.shopperFor(ctx, *in.UserID); err != nil {
			return out, err
		}
		out.Personal = who != nil
	}

	// Ask each source for more than needed: some candidates drop out (stock, blocks, variety).
	want := int32(limit * 3)
	primary, strategy, err := s.primary(ctx, in, anchor, who, want)
	if err != nil {
		return out, err
	}
	fallback, err := s.rules(ctx, in, anchor, who, want)
	if err != nil {
		return out, err
	}
	if len(primary) == 0 {
		primary, strategy = fallback, StrategyRules
	}

	overrides, err := s.d.Q.RecsOverrides(ctx, store.RecsOverridesParams{Surface: in.Surface, AnchorProductID: anchor})
	if err != nil {
		return out, err
	}
	var pins []uuid.UUID
	blocked := map[uuid.UUID]bool{}
	for _, o := range overrides {
		if o.Action == "block" {
			blocked[o.ProductID] = true
		} else {
			pins = append(pins, o.ProductID)
		}
	}
	if anchor != nil {
		blocked[*anchor] = true
	}
	if who != nil {
		for _, id := range who.recent { // "for you" looks forward; recently viewed is its own shelf
			blocked[id] = true
		}
	}

	ids := s.rerank(ctx, in.Surface, anchor, who, dedupe(primary, fallback))
	// Verified accessories lead the bundle shelf: they are known to fit (docs/plan.md 2026-12-10).
	var fits []uuid.UUID
	if in.Surface == SurfaceBundle {
		if fits, err = s.d.Q.RecsCompatibleAccessories(ctx, store.RecsCompatibleAccessoriesParams{ProductID: anchor, MaxRows: int32(limit)}); err != nil {
			return out, err
		}
	}
	ids = dedupe(pins, fits, ids)
	rows, err := s.d.Q.RecsSummaries(ctx, ids)
	if err != nil {
		return out, err
	}
	cards := map[uuid.UUID]catalog.ProductSummary{}
	for _, r := range rows {
		cards[r.ProductID] = summary(r)
	}
	out.Items = pick(ids, cards, blocked, pinSet(pins), limit)
	if len(out.Items) > 0 {
		out.Strategy, out.RequestID = strategy, uuid.NewString()
		if leadsWithAny(out.Items, fits) {
			out.Strategy = StrategyCompatibility
		}
	}
	return out, nil
}

// trending reads imported popularity: the category's own list for a category shelf, else the
// shopper's state, then site-wide. Each falls through when the recommender had too little data
// for it (it only sends lists with enough activity behind them).
func (s *Service) trending(ctx context.Context, in ShelfQuery, freshAfter time.Time, want int32) ([]uuid.UUID, string, error) {
	q := store.RecsImportedPopularityParams{FreshAfter: freshAfter, MaxRows: want}
	if in.Category != "" {
		q.CategorySlug = &in.Category
		ids, err := s.d.Q.RecsImportedPopularity(ctx, q)
		return ids, StrategyPopularity, err
	}
	if in.State != "" {
		q.StateCode = &in.State
		if ids, err := s.d.Q.RecsImportedPopularity(ctx, q); err != nil || len(ids) > 0 {
			return ids, StrategyPopularity, err
		}
		q.StateCode = nil
	}
	ids, err := s.d.Q.RecsImportedPopularity(ctx, q)
	return ids, StrategyPopularity, err
}

// primary returns candidates from the recommender's results while they are fresh.
func (s *Service) primary(ctx context.Context, in ShelfQuery, anchor *uuid.UUID, who *shopper, want int32) ([]uuid.UUID, string, error) {
	freshAfter := s.now().Add(-s.d.Cfg.RecsStaleAfter)
	switch in.Surface {
	case SurfaceForYou:
		if who == nil {
			ids, err := s.d.Q.RecsImportedPopularity(ctx, store.RecsImportedPopularityParams{FreshAfter: freshAfter, MaxRows: want})
			return ids, StrategyPopularity, err
		}
		v, ok, err := s.freshVersion(ctx)
		if err != nil || !ok {
			return nil, "", err
		}
		ids, err := s.d.Q.RecsSubjectCandidates(ctx, store.RecsSubjectCandidatesParams{ModelVersionID: v, UserID: who.user, MaxRows: want})
		return ids, StrategyModel, err
	case SurfaceTrending:
		return s.trending(ctx, in, freshAfter, want)
	case SurfaceSimilar, SurfaceBundle:
		v, ok, err := s.freshVersion(ctx)
		if err != nil || !ok {
			return nil, "", err
		}
		kind := "similar"
		if in.Surface == SurfaceBundle {
			kind = "bought_together"
		}
		ids, err := s.d.Q.RecsNeighbours(ctx, store.RecsNeighboursParams{ModelVersionID: v, Kind: kind, ProductID: *anchor, MaxRows: want})
		return ids, StrategyModel, err
	}
	return nil, "", httpx.Invalid("unknown_surface", "unknown shelf")
}

// freshVersion is the active result set, if there is one and it isn't stale. Stale results fall
// back to Go's rules (docs/recommendations.md §4.3).
func (s *Service) freshVersion(ctx context.Context) (uuid.UUID, bool, error) {
	v, err := s.d.Q.RecsActiveVersion(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, false, nil
	}
	if err != nil {
		return uuid.Nil, false, err
	}
	return v.ID, !v.TrainedAt.Before(s.now().Add(-s.d.Cfg.RecsStaleAfter)), nil
}

// shopperFor returns the person's personal context, or nil when they haven't consented to
// personalisation (then "for you" is the same for everyone).
func (s *Service) shopperFor(ctx context.Context, user uuid.UUID) (*shopper, error) {
	ok, err := s.d.Q.IdentityHasConsent(ctx, store.IdentityHasConsentParams{UserID: &user, Purpose: "personalisation"})
	if err != nil || !ok {
		return nil, err
	}
	who := &shopper{user: user}
	if who.recent, err = s.d.Q.RecsRecentlyViewed(ctx, store.RecsRecentlyViewedParams{UserID: &user, MaxRows: 10}); err != nil {
		return nil, err
	}
	switch sub, err := s.d.Q.RecsSubjectOf(ctx, user); {
	case errors.Is(err, pgx.ErrNoRows):
	case err != nil:
		return nil, err
	default:
		who.subject = sub
	}
	return who, nil
}

// rules returns Go's own candidates: the permanent fallback for every shelf.
func (s *Service) rules(ctx context.Context, in ShelfQuery, anchor *uuid.UUID, who *shopper, want int32) ([]uuid.UUID, error) {
	switch in.Surface {
	case SurfaceForYou:
		// Like what they looked at last: similar items and what others bought with them, for the
		// three most recent products, then what's trending to fill the shelf.
		var lists [][]uuid.UUID
		if who != nil {
			for _, p := range who.recent[:min(3, len(who.recent))] {
				sim, err := s.d.Q.RecsSimilarRules(ctx, store.RecsSimilarRulesParams{ProductID: p, MaxRows: want / 3})
				if err != nil {
					return nil, err
				}
				bt, err := s.d.Q.RecsBoughtTogetherRules(ctx, store.RecsBoughtTogetherRulesParams{ProductID: p, MaxRows: want / 6})
				if err != nil {
					return nil, err
				}
				lists = append(lists, sim, bt)
			}
		}
		trending, err := s.d.Q.RecsTrendingRules(ctx, store.RecsTrendingRulesParams{MaxRows: want})
		if err != nil {
			return nil, err
		}
		return dedupe(append(lists, trending)...), nil
	case SurfaceSimilar:
		return s.d.Q.RecsSimilarRules(ctx, store.RecsSimilarRulesParams{ProductID: *anchor, MaxRows: want})
	case SurfaceBundle:
		return s.d.Q.RecsBoughtTogetherRules(ctx, store.RecsBoughtTogetherRulesParams{ProductID: *anchor, MaxRows: want})
	default:
		var cat *string
		if in.Category != "" {
			cat = &in.Category
		}
		return s.d.Q.RecsTrendingRules(ctx, store.RecsTrendingRulesParams{CategorySlug: cat, MaxRows: want})
	}
}

// rerank re-orders a personal or similar-items shelf by what the shopper has just looked at:
// first with the active result set's item vectors (cheap, in Go), then, if switched on, with the
// live scoring service. Both only re-order; neither adds products.
func (s *Service) rerank(ctx context.Context, surface string, anchor *uuid.UUID, who *shopper, ids []uuid.UUID) []uuid.UUID {
	var seen []uuid.UUID
	switch {
	case surface == SurfaceForYou && who != nil:
		seen = who.recent
	case surface == SurfaceSimilar && anchor != nil:
		seen = []uuid.UUID{*anchor}
	default:
		return ids
	}
	if len(seen) == 0 || len(ids) < 2 {
		return ids
	}
	if surface == SurfaceForYou {
		ids = s.vectorRerank(ctx, seen, ids)
	}
	req := ScoreRequest{Surface: surface, Context: seen, Candidates: ids}
	if who != nil {
		req.SubjectID = who.subject
	}
	return s.liveRerank(ctx, req)
}

// vectorRerank orders candidates by cosine similarity to the centre of the seen products'
// vectors. Candidates without a vector keep their order after the ones with. Any error keeps
// the original order: re-ranking is an improvement, never a requirement.
func (s *Service) vectorRerank(ctx context.Context, seen, ids []uuid.UUID) []uuid.UUID {
	v, ok, err := s.freshVersion(ctx)
	if err != nil || !ok {
		return ids
	}
	rows, err := s.d.Q.RecsItemVectors(ctx, store.RecsItemVectorsParams{ModelVersionID: v, Ids: dedupe(seen, ids)})
	if err != nil || len(rows) == 0 {
		return ids
	}
	vec := make(map[uuid.UUID][]float32, len(rows))
	for _, r := range rows {
		vec[r.ProductID] = r.Vector
	}
	centre := centroid(seen, vec)
	if centre == nil {
		return ids
	}
	scores := map[uuid.UUID]float64{}
	for _, id := range ids {
		if x, ok := vec[id]; ok && len(x) == len(centre) {
			scores[id] = cosine(centre, x)
		}
	}
	return reorder(ids, scores)
}

func centroid(ids []uuid.UUID, vec map[uuid.UUID][]float32) []float64 {
	var c []float64
	n := 0
	for _, id := range ids {
		x, ok := vec[id]
		if !ok || (c != nil && len(x) != len(c)) {
			continue
		}
		if c == nil {
			c = make([]float64, len(x))
		}
		for i, f := range x {
			c[i] += float64(f)
		}
		n++
	}
	if n == 0 {
		return nil
	}
	for i := range c {
		c[i] /= float64(n)
	}
	return c
}

func cosine(a []float64, b []float32) float64 {
	var dot, na, nb float64
	for i := range a {
		dot += a[i] * float64(b[i])
		na += a[i] * a[i]
		nb += float64(b[i]) * float64(b[i])
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / math.Sqrt(na*nb)
}

// pick walks the candidates in order and keeps the first `limit` that are in stock (have a
// card) and not blocked. Pins skip the brand cap; others are capped per brand on a first pass,
// and a second pass fills any shortfall, so variety never empties a shelf.
func pick(ids []uuid.UUID, cards map[uuid.UUID]catalog.ProductSummary, blocked, pinned map[uuid.UUID]bool, limit int) []catalog.ProductSummary {
	out := make([]catalog.ProductSummary, 0, limit)
	taken := map[uuid.UUID]bool{}
	perBrand := map[string]int{}
	for pass := 0; pass < 2 && len(out) < limit; pass++ {
		for _, id := range ids {
			if len(out) == limit {
				break
			}
			c, ok := cards[id]
			if !ok || blocked[id] || taken[id] {
				continue
			}
			brand := ""
			if c.BrandName != nil {
				brand = *c.BrandName
			}
			if pass == 0 && !pinned[id] && brand != "" && perBrand[brand] >= perBrandCap {
				continue
			}
			taken[id] = true
			perBrand[brand]++
			out = append(out, c)
		}
	}
	return out
}

func dedupe(lists ...[]uuid.UUID) []uuid.UUID {
	seen := map[uuid.UUID]bool{}
	var out []uuid.UUID
	for _, l := range lists {
		for _, id := range l {
			if !seen[id] {
				seen[id] = true
				out = append(out, id)
			}
		}
	}
	return out
}

func pinSet(pins []uuid.UUID) map[uuid.UUID]bool {
	m := make(map[uuid.UUID]bool, len(pins))
	for _, p := range pins {
		m[p] = true
	}
	return m
}

func summary(r store.RecsSummariesRow) catalog.ProductSummary {
	p := catalog.ProductSummary{
		ID: r.ProductID, Slug: r.Slug, Name: r.Title, BrandName: r.BrandName, Price: r.MinPriceKobo,
		CompareAt: r.CompareAtKobo, PromoPrice: r.PromoPriceKobo, DiscountPct: r.DiscountPct, OfferCount: r.OfferCount,
		Conditions: r.Conditions, SellerTypes: r.SellerTypes, InStock: r.InStock, StockBand: r.StockBand, RatingCount: r.RatingCount,
	}
	if r.RatingCount > 0 { // the average is only meaningful with ratings
		avg := r.RatingAvg
		p.RatingAvg = &avg
	}
	return p
}

// leadsWithAny reports whether the shelf contains any of the given products (here: verified
// accessories, which sort first, so their presence means the shelf leads with them).
func leadsWithAny(items []catalog.ProductSummary, ids []uuid.UUID) bool {
	want := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		want[id] = true
	}
	for _, it := range items {
		if want[it.ID] {
			return true
		}
	}
	return false
}
