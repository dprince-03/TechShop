//go:build e2e

package e2e

import "testing"

// Trade prices (docs/plan.md 2026-12-10): shown only to members of a verified business, on the
// wholesale site; everyone else gets no tiers and pays the list price.
func TestTradePrices(t *testing.T) {
	t.Parallel()
	listing := seed.Extra["tierListingId"]
	if listing == "" {
		t.Skip("seed has no listing with tier prices")
	}
	path := "/api/v1/trade-prices?listings=" + listing

	expect(t, get(t, path, ""), 401, "signed out")
	expect(t, get(t, path, customerLogin(t, "customer")), 401, "market token")

	stranger, _ := wholesaleSignupPhone(t, "Tobi", "Ajayi")
	r := get(t, path, stranger)
	expect(t, r, 200, "not a business member")
	if r.get("tradeBuyer") != false || len(r.get("tiers").([]any)) != 0 {
		t.Fatalf("a non-member must get no tiers: %s", truncate(string(r.Raw)))
	}

	r = get(t, path, businessLogin(t, "business_buyer"))
	expect(t, r, 200, "business buyer")
	tiers := r.get("tiers").([]any)
	if r.get("tradeBuyer") != true || len(tiers) == 0 {
		t.Fatalf("a verified business buyer gets the seeded breaks: %s", truncate(string(r.Raw)))
	}
	prevQty, prevPrice := 0.0, 1e18
	for _, x := range tiers {
		m := x.(map[string]any)
		q, p := m["minQuantity"].(float64), m["unitPriceKobo"].(float64)
		if m["listingId"] != listing || q <= prevQty || p >= prevPrice {
			t.Fatalf("breaks must be for this listing, rising quantity, falling price: %v", tiers)
		}
		prevQty, prevPrice = q, p
	}

	expectCode(t, get(t, "/api/v1/trade-prices?listings=nope", businessLogin(t, "business_buyer")), 422, "bad_listing", "bad id")
}
