package recommendations

import (
	"math"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/dprince-03/techshop/backend/internal/modules/catalog"
)

func TestValidateDropsBadRows(t *testing.T) {
	a, b, c, gone := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	live := map[uuid.UUID]bool{a: true, b: true, c: true}
	cat := uuid.New()
	recs := []Record{
		{Type: "item_neighbour", Kind: "similar", ProductID: a, NeighbourProductID: b, Score: 0.9, Rank: 1},
		{Type: "item_neighbour", Kind: "similar", ProductID: a, NeighbourProductID: c, Score: 0.8, Rank: 1},        // duplicate rank
		{Type: "item_neighbour", Kind: "similar", ProductID: a, NeighbourProductID: a, Score: 0.8, Rank: 2},        // self
		{Type: "item_neighbour", Kind: "similar", ProductID: a, NeighbourProductID: gone, Score: 0.8, Rank: 3},     // not live
		{Type: "item_neighbour", Kind: "weird", ProductID: a, NeighbourProductID: b, Score: 0.8, Rank: 4},          // bad kind
		{Type: "item_neighbour", Kind: "similar", ProductID: b, NeighbourProductID: a, Score: math.NaN(), Rank: 1}, // NaN
		{Type: "item_neighbour", Kind: "bought_together", ProductID: b, NeighbourProductID: c, Score: 2, Rank: 1},
		{Type: "popularity", Window: "7d", ProductID: c, Score: 10, Rank: 1},
		{Type: "popularity", Window: "7d", ProductID: b, Score: 9, Rank: 0},                   // rank 0
		{Type: "popularity", Window: "7d", CategoryID: &cat, ProductID: b, Score: 9, Rank: 1}, // category-level not yet
		{Type: "item_vector", ProductID: a}, // skipped, not counted
	}
	n, p, dropped := validate(recs, live, time.Now())
	if len(n) != 2 || len(p) != 1 || dropped != 7 {
		t.Fatalf("neighbours %d popularity %d dropped %d; want 2, 1, 7", len(n), len(p), dropped)
	}
	if n[1].Kind != "bought_together" || n[1].Rank != 1 {
		t.Fatalf("second neighbour: %+v", n[1])
	}
}

func TestCheckManifest(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	s := &Service{now: func() time.Time { return now }}
	good := Manifest{Version: "2026-12-09T02:00Z.a1", TrainedAt: now.Add(-time.Hour), DataCutoff: now.Add(-2 * time.Hour), CodeVersion: "abc123"}
	if err := s.checkManifest(good); err != nil {
		t.Fatalf("good manifest: %v", err)
	}
	for name, m := range map[string]Manifest{
		"path in version": {Version: "../x", TrainedAt: good.TrainedAt, DataCutoff: good.DataCutoff, CodeVersion: "a"},
		"future":          {Version: "v1", TrainedAt: now.Add(time.Hour), DataCutoff: good.DataCutoff, CodeVersion: "a"},
		"cutoff after":    {Version: "v1", TrainedAt: good.TrainedAt, DataCutoff: now, CodeVersion: "a"},
		"no code":         {Version: "v1", TrainedAt: good.TrainedAt, DataCutoff: good.DataCutoff},
	} {
		if s.checkManifest(m) == nil {
			t.Errorf("%s: should be rejected", name)
		}
	}
}

func TestPickCapsBrandsButFillsShelf(t *testing.T) {
	nova, orbit := "Nova", "Orbit"
	var ids []uuid.UUID
	cards := map[uuid.UUID]catalog.ProductSummary{}
	add := func(brand *string) uuid.UUID {
		id := uuid.New()
		ids = append(ids, id)
		cards[id] = catalog.ProductSummary{ID: id, BrandName: brand}
		return id
	}
	for range 5 {
		add(&nova)
	}
	o := add(&orbit)
	blockedID := add(&orbit)
	missing := uuid.New() // out of stock: no card
	ids = append([]uuid.UUID{missing}, ids...)

	got := pick(ids, cards, map[uuid.UUID]bool{blockedID: true}, nil, 5)
	if len(got) != 5 {
		t.Fatalf("shelf should fill to 5, got %d", len(got))
	}
	if got[3].ID != o {
		t.Fatalf("after 3 Nova items the Orbit item should come before more Nova: %+v", got)
	}
	for _, g := range got {
		if g.ID == blockedID || g.ID == missing {
			t.Fatalf("blocked or out-of-stock item on the shelf")
		}
	}
	// Pins skip the cap.
	pinned := map[uuid.UUID]bool{ids[1]: true, ids[2]: true, ids[3]: true, ids[4]: true}
	if got := pick(ids, cards, nil, pinned, 4); got[3].ID != ids[4] {
		t.Fatalf("four pinned Nova items should all show: %+v", got)
	}
}
