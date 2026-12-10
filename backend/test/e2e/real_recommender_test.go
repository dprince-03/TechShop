//go:build e2e

package e2e

import (
	"os"
	"testing"
)

// TestRealRecommender checks the API against the real Python service (not the fake): Go pulls the
// newest result set, validates it and serves from it. Opt-in, because it needs the recommender
// running at RECS_API_URL with a finished run (techshop-recs run-nightly); set RECS_REAL_URL to
// that address to enable it. The other recommendation tests start a fake on the same port.
func TestRealRecommender(t *testing.T) {
	if os.Getenv("RECS_REAL_URL") == "" {
		t.Skip("set RECS_REAL_URL when the Python recommender is running")
	}
	admin := staffLogin(t, "admin")
	pulled := post(t, "/api/v1/staff/recommendations/pull", admin, nil)
	expect(t, pulled, 200, "pull")
	status := pulled.str("status")
	if status != "imported" && status != "up_to_date" {
		t.Fatalf("the real result set should import: %s", truncate(string(pulled.Raw)))
	}
	if status == "imported" && (pulled.num("rowsImported") == 0 || pulled.num("rowsDropped") != 0) {
		t.Fatalf("expected rows and none dropped: %s", truncate(string(pulled.Raw)))
	}
	t.Logf("pull: %s", truncate(string(pulled.Raw)))

	a := inStock(t, 1)[0]
	sim := get(t, "/api/v1/recommendations?surface=pdp_similar&product="+a["slug"].(string), "")
	expect(t, sim, 200, "similar")
	if sim.str("strategy") != "model" || len(sim.get("items").([]any)) == 0 {
		t.Fatalf("similar products should come from the imported model: %s", truncate(string(sim.Raw)))
	}
	tr := get(t, "/api/v1/recommendations?surface=trending", "")
	expect(t, tr, 200, "trending")
	t.Logf("similar strategy %s, trending strategy %s", sim.str("strategy"), tr.str("strategy"))
}
