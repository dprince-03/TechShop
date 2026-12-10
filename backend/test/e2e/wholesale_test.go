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

// The wholesale channel (docs/plan.md 2026-12-10) lists TechShop's own stock only, at TechShop's
// prices, while retail search still covers every seller.
func TestWholesaleChannel(t *testing.T) {
	t.Parallel()
	slugs := func(r resp) map[string]map[string]any {
		out := map[string]map[string]any{}
		for _, it := range r.get("items").([]any) {
			m := it.(map[string]any)
			out[m["slug"].(string)] = m
		}
		return out
	}
	retail := get(t, "/api/v1/search?limit=100", "")
	expect(t, retail, 200, "retail search")
	whole := get(t, "/api/v1/search?channel=wholesale&limit=100", "")
	expect(t, whole, 200, "wholesale search")

	w := slugs(whole)
	if _, ok := slugs(retail)["kestrel-air-13"]; !ok {
		t.Fatal("a vendor product should be in retail search")
	}
	if _, ok := w["kestrel-air-13"]; ok {
		t.Fatal("a vendor-only product must not be in the wholesale catalogue")
	}
	printer, ok := w["fieldwork-laser-printer-m2"]
	if !ok {
		t.Fatal("TechShop's own product should be in the wholesale catalogue")
	}
	if printer["price"] != float64(24500000) {
		t.Fatalf("wholesale shows TechShop's price: %v", printer["price"])
	}
	for slug, m := range w {
		types := m["sellerTypes"].([]any)
		if len(types) != 1 || types[0] != "first_party" {
			t.Fatalf("%s: wholesale rows count TechShop's offers only, got %v", slug, types)
		}
	}

	cat := get(t, "/api/v1/categories/laptops/products?channel=wholesale", "")
	expect(t, cat, 200, "wholesale category")
	if _, ok := slugs(cat)["kestrel-air-13"]; ok {
		t.Fatal("category browse must follow the channel too")
	}
	expect(t, get(t, "/api/v1/search?channel=staff", ""), 422, "unknown channel")
}

// Each storefront has its own cart, and the wholesale cart refuses other sellers' listings
// (docs/plan.md 2026-12-10).
func TestWholesaleCart(t *testing.T) {
	t.Parallel()
	listing := seed.Extra["tierListingId"]
	if listing == "" {
		t.Skip("seed has no TechShop listing with tiers")
	}
	email, _, pw, _, _ := account(t, "customer_b")
	w := post(t, "/api/v1/auth/password", "", map[string]any{"identifier": email, "password": pw, "audience": "wholesale"})
	expect(t, w, 200, "wholesale sign-in")
	wholesale := w.str("tokens", "accessToken")
	market := customerLogin(t, "customer_b")

	added := post(t, "/api/v1/cart/items", wholesale, map[string]any{"listingId": listing, "quantity": 2, "replace": true})
	expect(t, added, 200, "add on wholesale")
	var lineID string
	for _, l := range added.get("lines").([]any) {
		if m := l.(map[string]any); m["listingId"] == listing {
			lineID = m["cartItemId"].(string)
		}
	}
	if lineID == "" {
		t.Fatalf("wholesale cart should hold the item: %s", truncate(string(added.Raw)))
	}
	mc := get(t, "/api/v1/cart", market)
	expect(t, mc, 200, "market cart")
	for _, l := range mc.get("lines").([]any) {
		if l.(map[string]any)["cartItemId"] == lineID {
			t.Fatal("the market cart must not share lines with the wholesale cart")
		}
	}

	pd := get(t, "/api/v1/products/kestrel-air-13", "")
	expect(t, pd, 200, "vendor product")
	vendor := pd.get("offers").([]any)[0].(map[string]any)["listingId"].(string)
	v := post(t, "/api/v1/cart/items", wholesale, map[string]any{"listingId": vendor, "quantity": 1})
	expect(t, v, 200, "add vendor listing")
	var vendorLine string
	for _, l := range v.get("lines").([]any) {
		if m := l.(map[string]any); m["listingId"] == vendor {
			vendorLine = m["cartItemId"].(string)
			if m["problem"] != "not_on_wholesale" {
				t.Fatalf("a vendor listing can't be bought on the wholesale site: %v", m)
			}
		}
	}
	if v.get("purchasable") != false {
		t.Fatal("a wholesale cart with a vendor listing must not be purchasable")
	}
	expect(t, call(t, req{method: "DELETE", path: "/api/v1/cart/items/" + vendorLine, token: wholesale}), 200, "remove vendor line")
}

// A verified business buyer can't take trade prices on a personal order: the business's
// approval limits and credit must apply (docs/plan.md 2026-12-10).
func TestWholesalePersonalOrderNeedsBusiness(t *testing.T) {
	t.Parallel()
	buyer := businessLogin(t, "business_buyer")
	r := call(t, req{method: "POST", path: "/api/v1/orders", token: buyer, headers: map[string]string{"Idempotency-Key": newUUID()},
		body: map[string]any{"addressId": newUUID(), "priceHash": "0123456789abcdef", "provider": "paystack"}})
	expectCode(t, r, 422, "use_business_checkout", "personal wholesale order by a trade buyer")
}
