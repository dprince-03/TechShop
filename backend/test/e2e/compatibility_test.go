//go:build e2e

package e2e

import "testing"

// TestCompatibility: the catalogue team records accessories that fit a device; verified pairs
// show on the product page and lead the bundle shelf (docs/plan.md 2026-12-10).
func TestCompatibility(t *testing.T) {
	t.Parallel()
	// Take products from the end of the in-stock list, away from TestRecommendations' picks.
	prods := inStock(t, 6)
	device, accessory := prods[len(prods)-1]["slug"].(string), prods[len(prods)-2]["slug"].(string)
	deviceID := prods[len(prods)-1]["id"].(string)
	path := "/api/v1/staff/catalog/products/" + deviceID + "/compatibility"

	editor, auditor := staffLogin(t, "catalog_editor"), staffLogin(t, "auditor")
	expect(t, post(t, path, auditor, map[string]any{"accessorySlug": accessory}), 403, "auditor can't edit")
	expectCode(t, post(t, path, editor, map[string]any{"accessorySlug": "no-such-product"}), 422, "unknown_accessory", "unknown accessory")
	expectCode(t, post(t, path, editor, map[string]any{"accessorySlug": device}), 422, "same_product", "own accessory")

	added := post(t, path, editor, map[string]any{"accessorySlug": accessory})
	expect(t, added, 201, "add pair")
	again := post(t, path, editor, map[string]any{"accessorySlug": accessory})
	expect(t, again, 201, "add the same pair again")
	pairs := again.get("pairs").([]any)
	if len(pairs) != 1 || pairs[0].(map[string]any)["verified"] != true {
		t.Fatalf("one verified pair expected: %s", truncate(string(again.Raw)))
	}
	pairID := pairs[0].(map[string]any)["id"].(string)
	t.Cleanup(func() { call(t, req{method: "DELETE", path: path + "/" + pairID, token: editor}) })
	expect(t, get(t, path, auditor), 200, "auditor can view")

	pd := get(t, "/api/v1/products/"+device, "")
	expect(t, pd, 200, "device page")
	fits := pd.get("accessoriesThatFit").([]any)
	if len(fits) != 1 || fits[0].(map[string]any)["slug"] != accessory {
		t.Fatalf("the product page should list the accessory: %s", truncate(string(pd.Raw)))
	}
	shelf := get(t, "/api/v1/recommendations?surface=pdp_bundle&product="+device, "")
	expect(t, shelf, 200, "bundle shelf")
	items := shelf.get("items").([]any)
	if shelf.str("strategy") != "compatibility" || len(items) == 0 || items[0].(map[string]any)["slug"] != accessory {
		t.Fatalf("the bundle shelf should lead with the verified accessory: %s", truncate(string(shelf.Raw)))
	}

	expect(t, call(t, req{method: "DELETE", path: path + "/" + pairID, token: editor}), 204, "remove pair")
	expectCode(t, call(t, req{method: "DELETE", path: path + "/" + pairID, token: editor}), 404, "not_found", "remove twice")
	if n := len(get(t, "/api/v1/products/"+device, "").get("accessoriesThatFit").([]any)); n != 0 {
		t.Fatalf("removed pair still shown (%d)", n)
	}
}
