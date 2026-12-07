//go:build e2e

package e2e

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// TestPurchasing: a supplier, a small PO sent straight away, a large PO that finance approves
// (never its author), deliveries that put stock in, the 5 % over-receipt limit, and a delivery
// holding a blocklisted IMEI that is refused whole with a risk case opened.
func TestPurchasing(t *testing.T) {
	phone, tablet, wh := seed.Extra["variant_p1"], seed.Extra["variant_p21"], seed.Extra["warehouseIkejaId"]
	lead, manager := staffLogin(t, "warehouse_lead"), staffLoginFresh(t, "finance_manager")
	base := "/api/v1/staff/purchasing"
	stamp := fmt.Sprint(time.Now().UnixNano() % 1e9)

	sup := post(t, base+"/suppliers", lead, map[string]any{"name": "Ikeja Gadgets Ltd " + stamp, "rcNumber": "rc" + stamp, "phone": "0803 555 0101"})
	expect(t, sup, 201, "add supplier")
	expectCode(t, post(t, base+"/suppliers", lead, map[string]any{"name": "ikeja gadgets ltd " + stamp}), 409, "supplier_exists", "same name")
	supplier := sup.str("id")
	if found := get(t, base+"/variants?q=P21-", lead); !strings.Contains(string(found.Raw), tablet) {
		t.Fatalf("variant search by SKU: %s", found.Raw)
	}

	// Small order (₦300,000): straight to the supplier.
	small := post(t, base+"/orders", lead, map[string]any{"supplierId": supplier, "warehouseId": wh,
		"lines": []any{map[string]any{"variantId": tablet, "quantity": 20, "unitCostKobo": 1_500_000}}})
	expect(t, small, 201, "draft small PO")
	if small.num("totalKobo") != 30_000_000 || small.str("status") != "draft" {
		t.Fatalf("small PO: %s", small.Raw)
	}
	sn := small.str("number")
	expect(t, post(t, base+"/orders/"+sn+"/submit", lead, nil), 200, "submit small")
	if got := get(t, base+"/orders/"+sn, lead); got.str("status") != "sent" {
		t.Fatalf("small PO should be sent: %s", got.Raw)
	}
	tabletLine := get(t, base+"/orders/"+sn, lead).str("lines", "0", "id")

	before := stockOnHand(t, lead, tablet, wh)
	over := map[string]any{"lines": []any{map[string]any{"lineId": tabletLine, "quantity": 22}}}
	expectCode(t, post(t, base+"/orders/"+sn+"/receipts", lead, over), 422, "over_receipt", "more than 5 % over")
	part := post(t, base+"/orders/"+sn+"/receipts", lead, map[string]any{"notes": "DN-77", "lines": []any{map[string]any{"lineId": tabletLine, "quantity": 12}}})
	expect(t, part, 201, "first delivery")
	if part.str("status") != "partially_received" {
		t.Fatalf("after 12 of 20: %s", part.Raw)
	}
	expect(t, post(t, base+"/orders/"+sn+"/receipts", lead, map[string]any{"lines": []any{map[string]any{"lineId": tabletLine, "quantity": 9}}}), 201, "second delivery (1 over, within 5 %)")
	if got := get(t, base+"/orders/"+sn, lead); got.str("status") != "received" || got.str("receipts", "1", "id") == "" {
		t.Fatalf("after 21 of 20: %s", got.Raw)
	}
	if after := stockOnHand(t, lead, tablet, wh); after != before+21 {
		t.Fatalf("stock: before %d, after %d, want +21", before, after)
	}
	expectCode(t, post(t, base+"/orders/"+sn+"/cancel", lead, map[string]any{"reason": "too late"}), 409, "cannot_cancel", "cancel a received PO")

	// Large order (₦6,000,000 of phones): finance approves, never the author.
	big := post(t, base+"/orders", lead, map[string]any{"supplierId": supplier, "warehouseId": wh, "notes": "Q1 restock",
		"lines": []any{map[string]any{"variantId": phone, "quantity": 3, "unitCostKobo": 200_000_000}}})
	expect(t, big, 201, "draft large PO")
	bn := big.str("number")
	expect(t, post(t, base+"/orders/"+bn+"/submit", lead, nil), 200, "submit large")
	if got := get(t, base+"/orders/"+bn, manager); got.str("status") != "awaiting_approval" || got.str("needsApproval") != "true" {
		t.Fatalf("large PO should wait for approval: %s", got.Raw)
	}
	expect(t, post(t, base+"/orders/"+bn+"/decision", lead, map[string]any{"approve": true}), 403, "warehouse lead can't approve")
	expectCode(t, post(t, base+"/orders/"+bn+"/decision", manager, map[string]any{"approve": false}), 422, "reason_required", "reject without reason")
	expect(t, post(t, base+"/orders/"+bn+"/decision", manager, map[string]any{"approve": true}), 200, "finance approves")
	big = get(t, base+"/orders/"+bn, lead)
	if big.str("status") != "sent" || big.str("approvedBy") == "" {
		t.Fatalf("approved PO: %s", big.Raw)
	}
	phoneLine := big.str("lines", "0", "id")

	// Serialised: one IMEI per unit; a blocklisted one stops the whole delivery.
	var imeis []string
	for i := 0; i < 3; i++ {
		imeis = append(imeis, luhnIMEI(fmt.Sprintf("35%09d%03d", time.Now().UnixNano()%1e9, i)))
	}
	expectCode(t, post(t, base+"/orders/"+bn+"/receipts", lead, map[string]any{"lines": []any{map[string]any{"lineId": phoneLine, "quantity": 2,
		"units": []any{map[string]any{"imei": imeis[0]}}}}}), 422, "units_required", "fewer IMEIs than units")
	expect(t, post(t, "/api/v1/staff/risk/devices", staffLogin(t, "risk_analyst"), map[string]any{"imei": imeis[2], "reason": "reported_stolen", "source": "Police extract"}), 201, "block one")
	unitsBefore := len(get(t, "/api/v1/staff/inventory/device-units?variantId="+phone, lead).List)
	expectCode(t, post(t, base+"/orders/"+bn+"/receipts", lead, map[string]any{"lines": []any{map[string]any{"lineId": phoneLine, "quantity": 3,
		"units": []any{map[string]any{"imei": imeis[0]}, map[string]any{"imei": imeis[1]}, map[string]any{"imei": imeis[2]}}}}}), 422, "device_blocked", "blocked IMEI")
	if n := len(get(t, "/api/v1/staff/inventory/device-units?variantId="+phone, lead).List); n != unitsBefore {
		t.Fatalf("a refused delivery must book nothing: %d units, was %d", n, unitsBefore)
	}
	cases := get(t, "/api/v1/staff/risk/cases", staffLogin(t, "risk_analyst"))
	if !strings.Contains(string(cases.Raw), imeis[2]) {
		t.Fatalf("a risk case should name the blocked IMEI: %s", truncate(string(cases.Raw)))
	}
	got := post(t, base+"/orders/"+bn+"/receipts", lead, map[string]any{"lines": []any{map[string]any{"lineId": phoneLine, "quantity": 2,
		"units": []any{map[string]any{"imei": imeis[0]}, map[string]any{"imei": imeis[1]}}}}})
	expect(t, got, 201, "receive two phones")
	units := get(t, "/api/v1/staff/inventory/device-units?variantId="+phone, lead)
	if !strings.Contains(string(units.Raw), imeis[0]) || !strings.Contains(string(units.Raw), `"costKobo":200000000`) {
		t.Fatalf("units should carry the PO cost: %s", truncate(string(units.Raw)))
	}

	// Cancelling: a sent PO with nothing received can be cancelled.
	c := post(t, base+"/orders", lead, map[string]any{"supplierId": supplier, "warehouseId": wh, "lines": []any{map[string]any{"variantId": tablet, "quantity": 1, "unitCostKobo": 100}}})
	expect(t, post(t, base+"/orders/"+c.str("number")+"/cancel", lead, map[string]any{"reason": "ordered by mistake"}), 200, "cancel draft")
	// A supplier on hold takes no new orders.
	expect(t, post(t, base+"/suppliers/"+supplier+"/status", lead, map[string]any{"status": "on_hold", "reason": "late deliveries"}), 200, "hold supplier")
	expectCode(t, post(t, base+"/orders", lead, map[string]any{"supplierId": supplier, "warehouseId": wh, "lines": []any{map[string]any{"variantId": tablet, "quantity": 1, "unitCostKobo": 100}}}),
		409, "supplier_not_active", "order from a supplier on hold")
}

// stockOnHand sums on-hand stock of a variant in condition new at a warehouse.
func stockOnHand(t *testing.T, tok, variant, wh string) int {
	t.Helper()
	n := 0
	for _, x := range get(t, "/api/v1/staff/inventory/levels?variantId="+variant, tok).List {
		if m := x.(map[string]any); m["warehouseId"] == wh && m["condition"] == "new" {
			n += int(m["onHand"].(float64))
		}
	}
	return n
}
