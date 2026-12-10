//go:build e2e

package e2e

import (
	"regexp"
	"testing"
	"time"
)

// TestAnalytics checks the staff report: permission, range checks, shape, that a paid order
// shows up in today's figures, and that it carries no personal data. It places its own order,
// so it doesn't depend on which tests ran before it.
func TestAnalytics(t *testing.T) {
	ops := staffLogin(t, "ops_manager")
	cashier := staffLogin(t, "cashier")
	today := time.Now().In(time.FixedZone("WAT", 3600)).Format(time.DateOnly)
	todayURL := "/api/v1/staff/analytics?from=" + today + "&to=" + today
	before := get(t, todayURL, ops)
	expect(t, before, 200, "today before")
	cust := customerLogin(t, "customer")
	number, _ := buyAndPay(t, cust, seed.Extra["listing_p21"])
	total := get(t, "/api/v1/me/orders/"+number, cust).num("totalKobo")

	expect(t, get(t, "/api/v1/staff/analytics", cashier), 403, "cashier has no analytics.view")
	expect(t, get(t, "/api/v1/staff/analytics?from=2026-12-10&to=2026-12-01", ops), 422, "reversed range")
	expect(t, get(t, "/api/v1/staff/analytics?from=2024-01-01&to=2026-12-01", ops), 422, "range over a year")

	r := get(t, "/api/v1/staff/analytics", ops)
	expect(t, r, 200, "analytics")
	days := r.get("days").([]any)
	if len(days) != 30 {
		t.Fatalf("default range should be 30 days, got %d", len(days))
	}
	if r.str("to") != today {
		t.Fatalf("range should end today (%s): %s", today, r.str("to"))
	}
	if len(r.get("channels").([]any)) != 4 || len(r.get("funnel").([]any)) != 4 {
		t.Fatalf("channels and funnel: %s", truncate(string(r.Raw)))
	}
	var sum float64
	for _, d := range days {
		sum += d.(map[string]any)["salesKobo"].(float64)
	}
	if sum != r.num("totals", "salesKobo") {
		t.Fatalf("days should add up to the total: %v vs %v", sum, r.num("totals", "salesKobo"))
	}
	after := get(t, todayURL, ops)
	if after.num("totals", "orders")-before.num("totals", "orders") < 1 ||
		after.num("totals", "salesKobo")-before.num("totals", "salesKobo") < total || total <= 0 {
		t.Fatalf("the paid order (%v kobo) should be in today's figures: before %s after %s", total, truncate(string(before.Raw)), truncate(string(after.Raw)))
	}
	var market float64
	for _, c := range after.get("channels").([]any) {
		if m := c.(map[string]any); m["channel"] == "market" {
			market = m["salesKobo"].(float64)
		}
	}
	if market < total {
		t.Fatalf("a website order counts under the market channel: %s", truncate(string(after.Raw)))
	}
	if len(after.get("topProducts").([]any)) == 0 {
		t.Fatalf("today's top products should include the order's product: %s", truncate(string(after.Raw)))
	}
	// Personal data would show up as contact keys or as phone/email values.
	pii := regexp.MustCompile(`(?i)"(phone|email|address|firstName|lastName|name)"\s*:|\+234\d{6,}|\b0[789][01]\d{8}\b|[\w.+-]+@[\w-]+\.[\w.]+`)
	for _, raw := range [][]byte{r.Raw, after.Raw} {
		if m := pii.Find(raw); m != nil {
			t.Fatalf("report contains personal data: %q", m)
		}
	}
	if len(after.get("days").([]any)) != 1 {
		t.Fatalf("one-day range: %s", truncate(string(after.Raw)))
	}
}
