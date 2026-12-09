//go:build e2e

package e2e

import (
	"strings"
	"testing"
	"time"
)

// TestAnalytics checks the staff report: permission, range checks, shape, and that it carries
// no personal data.
func TestAnalytics(t *testing.T) {
	ops := staffLogin(t, "ops_manager")
	cashier := staffLogin(t, "cashier")

	expect(t, get(t, "/api/v1/staff/analytics", cashier), 403, "cashier has no analytics.view")
	expect(t, get(t, "/api/v1/staff/analytics?from=2026-12-10&to=2026-12-01", ops), 422, "reversed range")
	expect(t, get(t, "/api/v1/staff/analytics?from=2024-01-01&to=2026-12-01", ops), 422, "range over a year")

	r := get(t, "/api/v1/staff/analytics", ops)
	expect(t, r, 200, "analytics")
	days := r.get("days").([]any)
	if len(days) != 30 {
		t.Fatalf("default range should be 30 days, got %d", len(days))
	}
	today := time.Now().In(time.FixedZone("WAT", 3600)).Format(time.DateOnly)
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
	if r.num("totals", "orders") < 1 {
		t.Fatalf("earlier tests placed paid orders; expected at least one in the last 30 days: %s", truncate(string(r.Raw)))
	}
	for _, leak := range []string{"+234", "@", "phone", "email", "address"} {
		if strings.Contains(string(r.Raw), leak) {
			t.Fatalf("report contains %q", leak)
		}
	}
	one := get(t, "/api/v1/staff/analytics?from="+today+"&to="+today, ops)
	expect(t, one, 200, "one day")
	if len(one.get("days").([]any)) != 1 {
		t.Fatalf("one-day range: %s", truncate(string(one.Raw)))
	}
}
