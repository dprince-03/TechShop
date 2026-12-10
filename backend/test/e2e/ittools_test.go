//go:build e2e

package e2e

import (
	"strings"
	"testing"
)

// TestITTools covers feature flags (switch, who changed it, unknown key), health and the integration
// report, and that only it.flags holders get in.
func TestITTools(t *testing.T) {
	expect(t, get(t, "/api/v1/staff/it/flags", staffLogin(t, "ops_manager")), 403, "ops manager has no it.flags")
	admin := staffLogin(t, "admin")
	// The IT role holds it.flags without being an admin: flags and health, not the role list.
	itAdmin := staffLogin(t, "it_admin")
	expect(t, get(t, "/api/v1/staff/it/flags", itAdmin), 200, "IT administrator reads flags")
	expect(t, get(t, "/api/v1/staff/it/health", itAdmin), 200, "IT administrator reads health")
	expect(t, get(t, "/api/v1/staff/admin/roles", itAdmin), 403, "IT administrator is not an admin")

	flags := get(t, "/api/v1/staff/it/flags", admin)
	expect(t, flags, 200, "flags")
	if !strings.Contains(string(flags.Raw), `"recs.live_service"`) {
		t.Fatalf("seeded flag missing: %s", truncate(string(flags.Raw)))
	}
	on := call(t, req{method: "PUT", path: "/api/v1/staff/it/flags/recs.live_service", token: admin, body: map[string]any{"enabled": true}})
	expect(t, on, 200, "switch on")
	var found bool
	for _, f := range on.List {
		m := f.(map[string]any)
		if m["key"] == "recs.live_service" {
			found = true
			if m["enabled"] != true || m["updatedBy"] == "" || m["updatedBy"] == nil {
				t.Fatalf("flag should be on and show who changed it: %v", m)
			}
		}
	}
	if !found {
		t.Fatalf("switched flag not in the list: %s", truncate(string(on.Raw)))
	}
	// Put it back, so the live service stays off for everything else.
	expect(t, call(t, req{method: "PUT", path: "/api/v1/staff/it/flags/recs.live_service", token: admin, body: map[string]any{"enabled": false}}), 200, "switch off")
	expect(t, call(t, req{method: "PUT", path: "/api/v1/staff/it/flags/no.such.flag", token: admin, body: map[string]any{"enabled": true}}), 404, "unknown flag")

	h := get(t, "/api/v1/staff/it/health", admin)
	expect(t, h, 200, "health")
	if h.get("database", "up") != true || len(h.get("integrations").([]any)) < 8 {
		t.Fatalf("health: %s", truncate(string(h.Raw)))
	}
	raw := string(h.Raw)
	for _, leak := range []string{"dev-recs-token", "postgres://", "sk_", "password"} {
		if strings.Contains(raw, leak) {
			t.Fatalf("health leaks %q", leak)
		}
	}
	if h.get("recommender", "configured") != true {
		t.Fatalf("recommender should show as configured on the test stack: %s", truncate(raw))
	}
}
