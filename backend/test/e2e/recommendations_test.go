//go:build e2e

package e2e

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeRecommender stands in for the Python service's results API (docs/recommendations.md §4.2).
type fakeRecommender struct {
	mu       sync.Mutex
	token    string
	manifest map[string]any
	records  []map[string]any
	unauth   int
}

func (f *fakeRecommender) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Header.Get("Authorization") != "Bearer "+f.token {
		f.unauth++
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	version, _ := f.manifest["version"].(string)
	switch r.URL.Path {
	case "/v1/results/latest":
		_ = json.NewEncoder(w).Encode(f.manifest)
	case "/v1/results/" + version + "/records":
		w.Header().Set("Content-Type", "application/x-ndjson")
		for _, rec := range f.records {
			b, _ := json.Marshal(rec)
			_, _ = w.Write(append(b, '\n'))
		}
	default:
		http.NotFound(w, r)
	}
}

func (f *fakeRecommender) serve(version string, records []map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	now := time.Now().UTC()
	f.manifest = map[string]any{"version": version, "trainedAt": now.Add(-time.Hour), "dataCutoff": now.Add(-2 * time.Hour),
		"codeVersion": "e2e", "metrics": map[string]any{"ndcg@10": 0.31}, "rowCounts": map[string]any{"rows": len(records)}}
	f.records = records
}

// startFakeRecommender listens where the API's RECS_API_URL points.
func startFakeRecommender(t *testing.T) (*fakeRecommender, string) {
	t.Helper()
	addr := os.Getenv("RECS_FAKE_ADDR")
	if addr == "" {
		addr = "127.0.0.1:18090" // must match RECS_API_URL in the API's environment
	}
	token := os.Getenv("RECS_API_TOKEN")
	if token == "" {
		token = "dev-recs-token-0123456789abcdef0123456789"
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		t.Skipf("can't listen on %s for the fake recommender: %v", addr, err)
	}
	fake := &fakeRecommender{token: token}
	srv := &http.Server{Handler: fake, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	return fake, addr
}

// inStock returns n in-stock catalogue products.
func inStock(t *testing.T, n int) []map[string]any {
	t.Helper()
	found := get(t, "/api/v1/search?limit=30&inStock=true", "")
	expect(t, found, 200, "search")
	var prods []map[string]any
	for _, it := range found.get("items").([]any) {
		prods = append(prods, it.(map[string]any))
	}
	if len(prods) < n {
		t.Fatalf("need %d in-stock products, got %d", n, len(prods))
	}
	return prods
}

// vec8 is an 8-dimension item vector pointing mostly along axis i.
func vec8(i int, lean float64) []float64 {
	v := make([]float64, 8)
	v[i], v[(i+1)%8] = 1, lean
	return v
}

// TestRecommendations covers the shelves (rules, then imported results), the pull from the
// recommender (rejection of a bad set, import, idempotency) and staff-only access.
func TestRecommendations(t *testing.T) {
	fake, addr := startFakeRecommender(t)
	token := fake.token

	// Three in-stock products to recommend between.
	prods := inStock(t, 3)
	a, b, c := prods[0], prods[1], prods[2]

	// Shelves work before any import (Go's rules), and never error on unknown products.
	tr := get(t, "/api/v1/recommendations?surface=trending&limit=4", "")
	expect(t, tr, 200, "trending")
	if n := len(tr.get("items").([]any)); n < 1 || n > 4 {
		t.Fatalf("trending should have 1-4 items: %s", truncate(string(tr.Raw)))
	}
	unknown := get(t, "/api/v1/recommendations?surface=pdp_similar&product=no-such-product", "")
	expect(t, unknown, 200, "unknown product")
	if unknown.str("strategy") != "none" || len(unknown.get("items").([]any)) != 0 {
		t.Fatalf("unknown product: %s", truncate(string(unknown.Raw)))
	}
	expect(t, get(t, "/api/v1/recommendations?surface=pdp_similar", ""), 422, "similar needs a product")
	expect(t, get(t, "/api/v1/recommendations?surface=for_everyone", ""), 422, "unknown surface")
	sim := get(t, "/api/v1/recommendations?surface=pdp_similar&product="+a["slug"].(string), "")
	expect(t, sim, 200, "similar")
	for _, it := range sim.get("items").([]any) {
		if it.(map[string]any)["id"] == a["id"] {
			t.Fatalf("a product must not be recommended on its own page")
		}
	}

	// Staff only, and only recs.manage.
	expect(t, get(t, "/api/v1/staff/recommendations/status", staffLogin(t, "ops_manager")), 403, "ops manager has no recs.manage")
	admin := staffLogin(t, "admin")
	st := get(t, "/api/v1/staff/recommendations/status", admin)
	expect(t, st, 200, "status")
	if st.get("configured") != true {
		t.Fatalf("the API should be configured with RECS_API_URL=http://%s: %s", addr, truncate(string(st.Raw)))
	}

	run := fmt.Sprint(time.Now().UnixNano())
	// A set that is mostly about products we don't sell is rejected whole.
	fake.serve("e2e-bad-"+run, []map[string]any{
		{"type": "item_neighbour", "kind": "similar", "productId": a["id"], "neighbourProductId": newUUID(), "score": 0.9, "rank": 1},
		{"type": "item_neighbour", "kind": "similar", "productId": a["id"], "neighbourProductId": newUUID(), "score": 0.8, "rank": 2},
		{"type": "item_neighbour", "kind": "similar", "productId": a["id"], "neighbourProductId": b["id"], "score": 0.7, "rank": 3},
	})
	bad := post(t, "/api/v1/staff/recommendations/pull", admin, nil)
	expect(t, bad, 200, "pull bad set")
	if bad.str("status") != "rejected" || !strings.Contains(bad.str("detail"), "invalid") || bad.num("rowsDropped") != 2 {
		t.Fatalf("bad set should be rejected: %s", truncate(string(bad.Raw)))
	}

	// A good set is imported and served: c first, then b, on a's page; popularity drives trending.
	// Category- and state-level popularity: c leads its own category's trending and Lagos's
	// (unknown categories and states are dropped: see the importer's unit test).
	cSlug := get(t, "/api/v1/products/"+c["slug"].(string), "").get("category", "Slug").(string)
	var cCat any
	var cats []map[string]any
	if err := json.Unmarshal(get(t, "/api/v1/categories", "").Raw, &cats); err != nil {
		t.Fatal(err)
	}
	for _, cat := range cats {
		if cat["slug"] == cSlug {
			cCat = cat["id"]
		}
	}
	good := "e2e-" + run
	fake.serve(good, []map[string]any{
		{"type": "popularity", "window": "7d", "categoryId": cCat, "productId": c["id"], "score": 9, "rank": 1},
		{"type": "popularity", "window": "7d", "stateCode": "LA", "productId": c["id"], "score": 9, "rank": 1},
		{"type": "item_neighbour", "kind": "similar", "productId": a["id"], "neighbourProductId": c["id"], "score": 0.95, "rank": 1},
		{"type": "item_neighbour", "kind": "similar", "productId": a["id"], "neighbourProductId": b["id"], "score": 0.9, "rank": 2},
		{"type": "item_neighbour", "kind": "bought_together", "productId": a["id"], "neighbourProductId": b["id"], "score": 3, "rank": 1},
		{"type": "popularity", "window": "7d", "productId": b["id"], "score": 50, "rank": 1},
		{"type": "item_vector", "productId": a["id"], "vector": vec8(0, 0)},
		{"type": "ranker_model", "blob": "not used yet"},
	})
	ok := post(t, "/api/v1/staff/recommendations/pull", admin, nil)
	expect(t, ok, 200, "pull good set")
	if ok.str("status") != "imported" || ok.num("rowsImported") != 7 || ok.num("rowsDropped") != 0 {
		t.Fatalf("good set should import 7 rows: %s", truncate(string(ok.Raw)))
	}
	again := post(t, "/api/v1/staff/recommendations/pull", admin, nil)
	if again.str("status") != "up_to_date" {
		t.Fatalf("the same version must not import twice: %s", truncate(string(again.Raw)))
	}

	sim = get(t, "/api/v1/recommendations?surface=pdp_similar&product="+a["slug"].(string), "")
	items := sim.get("items").([]any)
	if sim.str("strategy") != "model" || len(items) < 2 || items[0].(map[string]any)["id"] != c["id"] || items[1].(map[string]any)["id"] != b["id"] {
		t.Fatalf("similar should come from the model, c then b: %s", truncate(string(sim.Raw)))
	}
	bundle := get(t, "/api/v1/recommendations?surface=pdp_bundle&product="+a["slug"].(string), "")
	if bundle.str("strategy") != "model" || bundle.get("items").([]any)[0].(map[string]any)["id"] != b["id"] {
		t.Fatalf("bundle should come from the model: %s", truncate(string(bundle.Raw)))
	}
	tr = get(t, "/api/v1/recommendations?surface=trending", "")
	if tr.str("strategy") != "popularity" || tr.get("items").([]any)[0].(map[string]any)["id"] != b["id"] {
		t.Fatalf("trending should use imported popularity: %s", truncate(string(tr.Raw)))
	}
	for _, q := range []string{"category=" + cSlug, "state=LA"} {
		tr = get(t, "/api/v1/recommendations?surface=trending&"+q, "")
		if tr.str("strategy") != "popularity" || tr.get("items").([]any)[0].(map[string]any)["id"] != c["id"] {
			t.Fatalf("trending (%s) should lead with c from its own list: %s", q, truncate(string(tr.Raw)))
		}
	}
	tr = get(t, "/api/v1/recommendations?surface=trending&state=KN", "")
	if tr.get("items").([]any)[0].(map[string]any)["id"] != b["id"] {
		t.Fatalf("a state without its own list should fall back to site-wide: %s", truncate(string(tr.Raw)))
	}

	st = get(t, "/api/v1/staff/recommendations/status", admin)
	if st.str("activeVersion", "sourceVersion") != good || st.get("activeVersion", "fresh") != true {
		t.Fatalf("status should show the imported version: %s", truncate(string(st.Raw)))
	}
	if strings.Contains(string(st.Raw), token) {
		t.Fatal("status must never show the token")
	}
	if fake.unauth != 0 {
		t.Fatalf("every call should carry the bearer token; %d did not", fake.unauth)
	}
}
