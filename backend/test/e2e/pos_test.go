//go:build e2e

package e2e

import (
	"strings"
	"testing"
	"time"
)

// sell posts a till sale with a fresh idempotency key.
func sell(t *testing.T, tok string, body map[string]any) resp {
	t.Helper()
	return call(t, req{method: "POST", path: "/api/v1/staff/pos/sales", token: tok, headers: map[string]string{"Idempotency-Key": newKey()}, body: body})
}

// TestPOS: a cashier opens a shift, sells a scanned phone and a plain item for cash and a phone
// by card, and a manager closes the shift with a blind count; the shortage is posted.
func TestPOS(t *testing.T) {
	till1, till2 := seed.Extra["posTill1Id"], seed.Extra["posTill2Id"]
	if till1 == "" {
		t.Skip("seed has no POS tills")
	}
	imei1, imei2, imei3 := seed.Extra["posImei1"], seed.Extra["posImei2"], seed.Extra["posImei3"]
	serial, plain, sku := seed.Extra["posSerialListingId"], seed.Extra["posPlainListingId"], seed.Extra["posPlainSku"]
	cashier, manager := staffLogin(t, "cashier"), staffLogin(t, "store_manager")

	// No shift yet: nothing to sell on.
	expect(t, get(t, "/api/v1/staff/pos/shifts/current", cashier), 404, "no open shift")
	expectCode(t, get(t, "/api/v1/staff/pos/items?code="+imei1, cashier), 409, "no_open_shift", "lookup without a shift")
	expect(t, post(t, "/api/v1/staff/pos/tills", cashier, map[string]any{"storeId": seed.Extra["storeVIId"], "label": "Till 9"}), 403, "cashier can't add tills")

	// Open a shift with a ₦20,000 float; one shift per till and per cashier.
	sh := post(t, "/api/v1/staff/pos/shifts", cashier, map[string]any{"tillId": till1, "openingFloatKobo": 2_000_000})
	expect(t, sh, 201, "open shift")
	shift := sh.str("id")
	expectCode(t, post(t, "/api/v1/staff/pos/shifts", cashier, map[string]any{"tillId": till2, "openingFloatKobo": 0}), 409, "shift_already_open", "second shift")
	expectCode(t, post(t, "/api/v1/staff/pos/shifts", manager, map[string]any{"tillId": till1, "openingFloatKobo": 0}), 409, "till_busy", "busy till")

	// Scanning: an IMEI finds the phone; a SKU finds the plain product.
	it := get(t, "/api/v1/staff/pos/items?code="+imei1, cashier)
	expect(t, it, 200, "lookup IMEI")
	if it.str("0", "listingId") != serial || it.str("0", "unit") != imei1 || it.get("0", "serialised") != true {
		t.Fatalf("IMEI lookup: %s", it.Raw)
	}
	phonePrice := int64(it.num("0", "priceKobo"))
	it = get(t, "/api/v1/staff/pos/items?code="+strings.ToLower(sku), cashier)
	expect(t, it, 200, "lookup SKU")
	if it.str("0", "listingId") != plain || it.num("0", "inStore") != 10 {
		t.Fatalf("SKU lookup: %s", it.Raw)
	}
	plainPrice := int64(it.num("0", "priceKobo"))
	expect(t, get(t, "/api/v1/staff/pos/items?code=NO-SUCH-CODE", cashier), 404, "unknown code")

	// Cash sale: one phone and two plain items. Too little cash is refused.
	total := phonePrice + 2*plainPrice
	lines := []any{map[string]any{"listingId": serial, "units": []string{imei1}}, map[string]any{"listingId": plain, "quantity": 2}}
	expectCode(t, sell(t, cashier, map[string]any{"lines": lines, "tender": "cash", "tenderedKobo": total - 100}), 422, "not_enough_cash", "short cash")
	key := newKey()
	body := map[string]any{"lines": lines, "tender": "cash", "tenderedKobo": total + 500_000, "customerPhone": "0803 123 4501"}
	s1 := call(t, req{method: "POST", path: "/api/v1/staff/pos/sales", token: cashier, headers: map[string]string{"Idempotency-Key": key}, body: body})
	expect(t, s1, 201, "cash sale")
	if int64(s1.num("totalKobo")) != total || int64(s1.num("changeKobo")) != 500_000 || !strings.Contains(string(s1.Raw), `"unit":"`+imei1+`"`) {
		t.Fatalf("cash receipt: %s", s1.Raw)
	}
	waitForText(t, "+2348031234501", "Receipt "+s1.str("number"))
	again := call(t, req{method: "POST", path: "/api/v1/staff/pos/sales", token: cashier, headers: map[string]string{"Idempotency-Key": key}, body: body})
	if again.Status != 201 || again.str("number") != s1.str("number") || again.Header.Get("Idempotent-Replayed") != "true" {
		t.Fatalf("replay: %d %s", again.Status, again.Raw)
	}
	expectCode(t, sell(t, cashier, map[string]any{"lines": []any{map[string]any{"listingId": serial, "units": []string{imei1}}}, "tender": "cash", "tenderedKobo": phonePrice}),
		409, "unit_unavailable", "phone sold twice")
	expectCode(t, sell(t, cashier, map[string]any{"lines": []any{map[string]any{"listingId": serial, "quantity": 1}}, "tender": "cash", "tenderedKobo": phonePrice}),
		422, "units_required", "phone without IMEI")
	expectCode(t, sell(t, cashier, map[string]any{"lines": []any{map[string]any{"listingId": plain, "quantity": 9}}, "tender": "cash", "tenderedKobo": 9 * plainPrice}),
		409, "insufficient_stock", "more than the shelf holds")

	// Card sale on the store terminal; the same slip can't pay a second sale.
	card := map[string]any{"lines": []any{map[string]any{"listingId": serial, "units": []string{imei2}}}, "tender": "card_terminal"}
	expectCode(t, sell(t, cashier, card), 422, "terminal_reference_required", "card without slip")
	card["terminalReference"] = "rrn-4471902"
	s2 := sell(t, cashier, card)
	expect(t, s2, 201, "card sale")
	card["lines"] = []any{map[string]any{"listingId": serial, "units": []string{imei3}}}
	expectCode(t, sell(t, cashier, card), 409, "slip_already_used", "slip reused")

	// While open, the shift shows no cash figures (blind count).
	cur := get(t, "/api/v1/staff/pos/shifts/current", cashier)
	expect(t, cur, 200, "current shift")
	if cur.num("sales") != 2 || int64(cur.num("cardKobo")) != phonePrice || cur.get("expectedCashKobo") != nil || cur.get("cashSalesKobo") != nil {
		t.Fatalf("open shift: %s", cur.Raw)
	}
	expect(t, get(t, "/api/v1/staff/pos/sales/"+s1.str("number"), cashier), 200, "receipt")

	// The cashier can't close; the manager counts ₦500 short and closes it.
	expect(t, post(t, "/api/v1/staff/pos/shifts/"+shift+"/close", cashier, map[string]any{"countedCashKobo": 0}), 403, "cashier closes")
	expected := 2_000_000 + total
	cl := post(t, "/api/v1/staff/pos/shifts/"+shift+"/close", manager, map[string]any{"countedCashKobo": expected - 50_000, "note": "Recounted twice"})
	expect(t, cl, 200, "close shift")
	if int64(cl.num("expectedCashKobo")) != expected || int64(cl.num("varianceKobo")) != -50_000 || cl.str("closedByName") == "" {
		t.Fatalf("closed shift: %s", cl.Raw)
	}
	expectCode(t, post(t, "/api/v1/staff/pos/shifts/"+shift+"/close", manager, map[string]any{"countedCashKobo": 0}), 409, "shift_closed", "close twice")
	expectCode(t, get(t, "/api/v1/staff/pos/items?code="+imei3, cashier), 409, "no_open_shift", "closed shift can't sell")

	// A manager can't close their own shift either.
	own := post(t, "/api/v1/staff/pos/shifts", manager, map[string]any{"tillId": till2, "openingFloatKobo": 0})
	expect(t, own, 201, "manager opens a shift")
	expectCode(t, post(t, "/api/v1/staff/pos/shifts/"+own.str("id")+"/close", manager, map[string]any{"countedCashKobo": 0}), 403, "separation_of_duties", "close own shift")

	list := get(t, "/api/v1/staff/pos/shifts?status=closed", manager)
	expect(t, list, 200, "shifts")
	if !strings.Contains(string(list.Raw), shift) {
		t.Fatalf("closed shift not listed: %s", list.Raw)
	}
	trialBalanced(t)
}

// waitForText waits for a text message to a phone that contains the given words.
func waitForText(t *testing.T, phone, about string) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		for _, m := range get(t, "/dev/messages?to="+urlEncode(phone), "").List {
			payload, _ := m.(map[string]any)["payload"].(map[string]any)
			if body, _ := payload["body"].(string); strings.Contains(body, about) {
				return
			}
		}
		time.Sleep(300 * time.Millisecond)
	}
	t.Fatalf("no %q text to %s", about, phone)
}
