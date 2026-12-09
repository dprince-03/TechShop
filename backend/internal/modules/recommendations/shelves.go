package recommendations

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/dprince-03/techshop/backend/internal/modules/catalog"
	"github.com/dprince-03/techshop/backend/internal/platform/httpx"
	"github.com/dprince-03/techshop/backend/internal/store"
)

// Surfaces (shelves) served today. Personal "for you" shelves wait for the pseudonymised export
// (docs/recommendations.md §4.2); until then the home page uses trending.
const (
	SurfaceTrending = "trending"
	SurfaceSimilar  = "pdp_similar"
	SurfaceBundle   = "pdp_bundle"
)

// Strategy says where a shelf's items came from, so quality can be compared per source.
const (
	StrategyModel      = "model"      // the recommender's imported results
	StrategyPopularity = "popularity" // the recommender's imported popularity
	StrategyRules      = "rules"      // Go's own SQL rules
	StrategyNone       = "none"       // nothing to show; the client hides the shelf
)

const (
	defaultLimit = 8
	maxLimit     = 12
	perBrandCap  = 3 // variety: at most this many items of one brand, unless the shelf would run short
)

// Shelf is one recommendation row.
type Shelf struct {
	Surface  string                   `json:"surface"`
	Strategy string                   `json:"strategy" enum:"model,popularity,rules,none"`
	Items    []catalog.ProductSummary `json:"items"`
}

// ShelfQuery asks for one shelf.
type ShelfQuery struct {
	Surface  string
	Product  string // anchor product slug, for product-page shelves
	Category string // optional category slug, for trending
	Limit    int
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

	// Ask each source for more than needed: some candidates drop out (stock, blocks, variety).
	want := int32(limit * 3)
	primary, strategy, err := s.primary(ctx, in, anchor, want)
	if err != nil {
		return out, err
	}
	fallback, err := s.rules(ctx, in, anchor, want)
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

	ids := dedupe(pins, primary, fallback)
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
		out.Strategy = strategy
	}
	return out, nil
}

// primary returns candidates from the recommender's results while they are fresh.
func (s *Service) primary(ctx context.Context, in ShelfQuery, anchor *uuid.UUID, want int32) ([]uuid.UUID, string, error) {
	freshAfter := s.now().Add(-s.d.Cfg.RecsStaleAfter)
	switch in.Surface {
	case SurfaceTrending:
		if in.Category != "" {
			return nil, "", nil // imported popularity is site-wide for now; category trending is Go's
		}
		ids, err := s.d.Q.RecsImportedPopularity(ctx, store.RecsImportedPopularityParams{FreshAfter: freshAfter, MaxRows: want})
		return ids, StrategyPopularity, err
	case SurfaceSimilar, SurfaceBundle:
		v, err := s.d.Q.RecsActiveVersion(ctx)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, "", nil
		}
		if err != nil {
			return nil, "", err
		}
		if v.TrainedAt.Before(freshAfter) {
			return nil, "", nil // stale: serve Go's rules (docs/recommendations.md §4.3)
		}
		kind := "similar"
		if in.Surface == SurfaceBundle {
			kind = "bought_together"
		}
		ids, err := s.d.Q.RecsNeighbours(ctx, store.RecsNeighboursParams{ModelVersionID: v.ID, Kind: kind, ProductID: *anchor, MaxRows: want})
		return ids, StrategyModel, err
	}
	return nil, "", httpx.Invalid("unknown_surface", "unknown shelf")
}

// rules returns Go's own candidates: the permanent fallback for every shelf.
func (s *Service) rules(ctx context.Context, in ShelfQuery, anchor *uuid.UUID, want int32) ([]uuid.UUID, error) {
	switch in.Surface {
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
