package recommendations

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/dprince-03/techshop/backend/internal/modules/catalog"
)

func TestValidateDropsBadRows(t *testing.T) {
	a, b, c, gone := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	live := map[uuid.UUID]bool{a: true, b: true, c: true}
	cat, other := uuid.New(), uuid.New()
	lagos, nowhere := "LA", "ZZ"
	recs := []Record{
		{Type: "item_neighbour", Kind: "similar", ProductID: a, NeighbourProductID: b, Score: 0.9, Rank: 1},
		{Type: "item_neighbour", Kind: "similar", ProductID: a, NeighbourProductID: c, Score: 0.8, Rank: 1},        // duplicate rank
		{Type: "item_neighbour", Kind: "similar", ProductID: a, NeighbourProductID: a, Score: 0.8, Rank: 2},        // self
		{Type: "item_neighbour", Kind: "similar", ProductID: a, NeighbourProductID: gone, Score: 0.8, Rank: 3},     // not live
		{Type: "item_neighbour", Kind: "weird", ProductID: a, NeighbourProductID: b, Score: 0.8, Rank: 4},          // bad kind
		{Type: "item_neighbour", Kind: "similar", ProductID: b, NeighbourProductID: a, Score: math.NaN(), Rank: 1}, // NaN
		{Type: "item_neighbour", Kind: "bought_together", ProductID: b, NeighbourProductID: c, Score: 2, Rank: 1},
		{Type: "popularity", Window: "7d", ProductID: c, Score: 10, Rank: 1},
		{Type: "popularity", Window: "7d", ProductID: b, Score: 9, Rank: 0},                      // rank 0
		{Type: "popularity", Window: "7d", CategoryID: &cat, ProductID: b, Score: 9, Rank: 1},    // known category
		{Type: "popularity", Window: "7d", CategoryID: &other, ProductID: b, Score: 9, Rank: 1},  // unknown category
		{Type: "popularity", Window: "7d", StateCode: &lagos, ProductID: b, Score: 9, Rank: 1},   // known state
		{Type: "popularity", Window: "7d", StateCode: &nowhere, ProductID: b, Score: 9, Rank: 1}, // unknown state
		{Type: "ranker_model"}, // not used yet: skipped, not counted
	}
	ref := refs{live: live, categories: map[uuid.UUID]bool{cat: true}, states: map[string]bool{"LA": true}}
	set, dropped := validate(recs, ref, time.Now())
	n, p := set.neighbours, set.popularity
	if len(n) != 2 || len(p) != 3 || dropped != 8 {
		t.Fatalf("neighbours %d popularity %d dropped %d; want 2, 3, 8", len(n), len(p), dropped)
	}
	if p[1].CategoryID == nil || *p[1].CategoryID != cat || p[2].StateCode == nil || *p[2].StateCode != "LA" {
		t.Fatalf("category and state rows should keep their keys: %+v", p[1:])
	}
	if n[1].Kind != "bought_together" || n[1].Rank != 1 {
		t.Fatalf("second neighbour: %+v", n[1])
	}
}

func TestValidatePersonalCandidatesAndVectors(t *testing.T) {
	a, b, gone := uuid.New(), uuid.New(), uuid.New()
	live := map[uuid.UUID]bool{a: true, b: true}
	user := uuid.New()
	subjects := map[string]uuid.UUID{"subjectConsenting0001": user} // the withdrawn subject is absent
	vec := func(n int) []float64 { v := make([]float64, n); v[0] = 1; return v }
	recs := []Record{
		{Type: "subject_candidate", SubjectID: "subjectConsenting0001", ProductID: a, Score: 0.9, Rank: 1},
		{Type: "subject_candidate", SubjectID: "subjectConsenting0001", ProductID: b, Score: 0.8, Rank: 1}, // duplicate rank
		{Type: "subject_candidate", SubjectID: "subjectWithdrawn00001", ProductID: a, Score: 0.9, Rank: 1}, // skipped, not counted
		{Type: "subject_candidate", ProductID: b, Score: 0.9, Rank: 2},                                     // no subject
		{Type: "subject_candidate", SubjectID: "subjectConsenting0001", ProductID: gone, Score: 0.7, Rank: 3},
		{Type: "item_vector", ProductID: a, Vector: vec(16)},
		{Type: "item_vector", ProductID: b, Vector: vec(8)},  // differs from the set's size
		{Type: "item_vector", ProductID: b, Vector: vec(4)},  // too short
		{Type: "item_vector", ProductID: a, Vector: vec(16)}, // duplicate product
	}
	set, dropped := validate(recs, refs{live: live, subjects: subjects}, time.Now())
	if len(set.candidates) != 1 || set.candidates[0].UserID != user || len(set.vectors) != 1 || dropped != 6 {
		t.Fatalf("candidates %d vectors %d dropped %d; want 1, 1, 6", len(set.candidates), len(set.vectors), dropped)
	}
}

func TestPseudonymIsStableAndKeyed(t *testing.T) {
	id := uuid.NewString()
	a, b := pseudonym("key-one", "subject", id), pseudonym("key-one", "subject", id)
	if a != b || len(a) != 32 {
		t.Fatalf("not stable: %q %q", a, b)
	}
	if a == pseudonym("key-two", "subject", id) || a == pseudonym("key-one", "visit", id) {
		t.Fatal("ids must differ by key and by kind")
	}
	if strings.Contains(a, id[:8]) {
		t.Fatal("the user id must not show through")
	}
}

func TestReorderAndBreaker(t *testing.T) {
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	got := reorder([]uuid.UUID{a, b, c}, map[uuid.UUID]float64{c: 0.9, b: 0.1})
	if got[0] != c || got[1] != b || got[2] != a {
		t.Fatalf("scored first by score, then the rest in order: %v", got)
	}
	var br breaker
	now := time.Now()
	for range breakerThreshold {
		if !br.allow(now) {
			t.Fatal("should allow until the threshold")
		}
		br.record(false, now)
	}
	if br.allow(now) || !br.allow(now.Add(breakerCooldown)) {
		t.Fatal("should be open during the cooldown, then allow a trial")
	}
}

func TestCosineRerankNeedsVectors(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	vec := map[uuid.UUID][]float32{a: {1, 0}, b: {0, 1}}
	c := centroid([]uuid.UUID{a}, vec)
	if cosine(c, vec[a]) < 0.99 || cosine(c, vec[b]) > 0.01 {
		t.Fatalf("cosine: %v", c)
	}
	if centroid([]uuid.UUID{uuid.New()}, vec) != nil {
		t.Fatal("no vectors, no centre")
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
