//go:build e2e

package e2e

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

// businessTokens caches wholesale sessions per seeded role (the admin signs in with an
// authenticator code, which works once per 30-second step).
var (
	bizMu     sync.Mutex
	bizTokens = map[string]struct {
		token string
		at    time.Time
	}{}
)

// businessLogin signs a seeded business member in on the wholesale site.
func businessLogin(t *testing.T, role string) string {
	t.Helper()
	bizMu.Lock()
	defer bizMu.Unlock()
	if c, ok := bizTokens[role]; ok && time.Since(c.at) < 8*time.Minute {
		return c.token
	}
	email, _, pw, secret, _ := account(t, role)
	r := post(t, "/api/v1/auth/password", "", map[string]any{"identifier": email, "password": pw, "audience": "wholesale"})
	expect(t, r, 200, "wholesale password "+role)
	tok := r.str("tokens", "accessToken")
	if r.str("mfaToken") != "" {
		v := post(t, "/api/v1/auth/mfa/totp", "", map[string]any{"mfaToken": r.str("mfaToken"), "code": totpCode(t, secret, 0), "audience": "wholesale"})
		if v.str("code") == "code_reused" {
			time.Sleep(31 * time.Second)
			v = post(t, "/api/v1/auth/mfa/totp", "", map[string]any{"mfaToken": r.str("mfaToken"), "code": totpCode(t, secret, 0), "audience": "wholesale"})
		}
		expect(t, v, 200, "wholesale totp "+role)
		tok = v.str("accessToken")
	}
	if tok == "" {
		t.Fatalf("no wholesale token for %s: %s", role, r.Raw)
	}
	bizTokens[role] = struct {
		token string
		at    time.Time
	}{tok, time.Now()}
	return tok
}

// wholesaleSignupPhone creates a new account on the wholesale site by phone code.
func wholesaleSignupPhone(t *testing.T, first, last string) (string, string) {
	t.Helper()
	phone := randomPhone()
	r := post(t, "/api/v1/auth/otp/request", "", map[string]any{"phone": phone})
	expect(t, r, 200, "wholesale otp request")
	v := post(t, "/api/v1/auth/otp/verify", "", map[string]any{"challengeId": r.str("challengeId"), "code": latestCode(t, phone, ""), "audience": "wholesale"})
	expect(t, v, 200, "wholesale otp verify")
	s := post(t, "/api/v1/auth/otp/signup", "", map[string]any{"signupToken": v.str("signupToken"), "firstName": first, "lastName": last, "audience": "wholesale", "deviceName": "e2e"})
	expect(t, s, 200, "wholesale signup")
	return s.str("accessToken"), phone
}

// uniqueRC is a CAC number no other test run uses.
func uniqueRC() string { return fmt.Sprintf("RC%d", 1_000_000+time.Now().UnixNano()%8_999_999) }

// Business accounts (docs/plan.md 2026-12-07 slice 1): register, staff verify, trade prices only
// once verified, invites tied to the invitee, the last admin stays, admins need an authenticator.
func TestBusinessAccountAndTeam(t *testing.T) {
	t.Parallel()
	admin, _ := wholesaleSignupPhone(t, "Ngozi", "Eze")
	colleague, colleaguePhone := wholesaleSignupPhone(t, "Segun", "Bakare")
	stranger, _ := wholesaleSignupPhone(t, "Ife", "Stranger")
	rc := uniqueRC()
	body := map[string]any{"legalName": "Eze Schools Ltd", "rcNumber": strings.ToLower(rc[:2]) + " " + rc[2:], "tin": "87654321-0001", "type": "school",
		"email": "bursar@ezeschools.ng", "phone": "08031112222", "stateCode": "EN", "city": "Enugu", "addressLine": "3 Ogui Road"}

	expectCode(t, post(t, "/api/v1/business", admin, map[string]any{"legalName": "X Ltd", "rcNumber": "AB12", "type": "other", "email": "a@b.ng",
		"phone": "08031112222", "stateCode": "LA", "city": "Ikeja", "addressLine": "1 Road St"}), 422, "invalid_rc", "bad CAC number")
	reg := post(t, "/api/v1/business", admin, body)
	expect(t, reg, 201, "register business")
	if reg.str("status") != "pending_verification" || reg.str("role") != "admin" || reg.str("rcNumber") != rc {
		t.Fatalf("new business: %s", reg.Raw)
	}
	biz := reg.str("id")
	expectCode(t, post(t, "/api/v1/business", stranger, body), 409, "rc_taken", "same CAC number twice")
	expectCode(t, post(t, "/api/v1/business", admin, map[string]any{"legalName": "Eze Two", "rcNumber": uniqueRC(), "type": "school", "email": "x@ez.ng",
		"phone": "08031112222", "stateCode": "EN", "city": "Enugu", "addressLine": "3 Ogui Road"}), 409, "business_exists", "second business")
	expect(t, get(t, "/api/v1/business/"+biz, stranger), 404, "stranger can't see it")
	if l := get(t, "/api/v1/me/businesses", admin); len(l.List) != 1 {
		t.Fatalf("my businesses: %s", l.Raw)
	}

	// Not verified yet: no invites.
	secret := enrolAuthenticator(t, admin)
	team := "/api/v1/business/" + biz + "/team"
	expectCode(t, post(t, team+"/invites", admin, map[string]any{"phone": colleaguePhone, "role": "buyer"}), 409, "business_not_verified", "invite before verification")

	// Staff verify it; the verifier becomes the account manager.
	mgr := staffLogin(t, "b2b_manager")
	expect(t, post(t, "/api/v1/staff/b2b/businesses/"+biz+"/status", staffLogin(t, "support_agent"), map[string]any{"status": "active"}), 403, "support can't verify")
	expectCode(t, post(t, "/api/v1/staff/b2b/businesses/"+biz+"/status", mgr, map[string]any{"status": "suspended"}), 422, "reason_required", "suspend without reason")
	expectCode(t, post(t, "/api/v1/staff/b2b/businesses/"+biz+"/status", mgr, map[string]any{"status": "suspended", "reason": "x"}), 409, "bad_status", "suspend a pending business")
	v := post(t, "/api/v1/staff/b2b/businesses/"+biz+"/status", mgr, map[string]any{"status": "active"})
	expect(t, v, 200, "verify")
	if v.str("status") != "active" || v.str("accountManager") == "" || len(v.get("members").([]any)) != 1 {
		t.Fatalf("verified business: %s", v.Raw)
	}
	if l := get(t, "/api/v1/staff/b2b/businesses?q="+rc, mgr); len(l.List) != 1 || l.str("0", "status") != "active" {
		t.Fatalf("staff search by CAC number: %s", l.Raw)
	}

	// Invites: tied to the invitee's account, single use, buyers carry a limit.
	inv := post(t, team+"/invites", admin, map[string]any{"phone": colleaguePhone, "role": "buyer", "approvalLimitKobo": 20_000_000})
	expect(t, inv, 201, "invite buyer")
	expectCode(t, post(t, team+"/invites", admin, map[string]any{"phone": colleaguePhone, "role": "approver"}), 409, "already_invited", "second open invite")
	tok := inviteToken(t, inv)
	if !strings.Contains(latestSMS(t, colleaguePhone, "invited you"), "/business/invite/"+tok) {
		t.Fatal("invite text should carry the link")
	}
	p := post(t, "/api/v1/business-invites/preview", stranger, map[string]any{"token": tok})
	expect(t, p, 200, "preview")
	if p.str("role") != "buyer" || strings.Contains(string(p.Raw), colleaguePhone) {
		t.Fatalf("preview shows role and a masked contact: %s", p.Raw)
	}
	expectCode(t, post(t, "/api/v1/business-invites/accept", stranger, map[string]any{"token": tok}), 403, "forbidden", "someone else accepts")
	acc := post(t, "/api/v1/business-invites/accept", colleague, map[string]any{"token": tok})
	expect(t, acc, 200, "accept")
	if acc.str("role") != "buyer" || acc.num("approvalLimitKobo") != 20_000_000 {
		t.Fatalf("joined as buyer with a limit: %s", acc.Raw)
	}
	expectCode(t, post(t, "/api/v1/business-invites/accept", colleague, map[string]any{"token": tok}), 422, "invite_invalid", "reuse")
	expect(t, get(t, team, colleague), 403, "buyers can't see the team")

	// The last admin stays; promoting the buyer first lets the founder step down.
	tm := get(t, team, admin)
	expect(t, tm, 200, "team")
	var adminID, buyerID string
	for _, m := range tm.get("members").([]any) {
		mm := m.(map[string]any)
		if mm["role"] == "admin" {
			adminID = mm["userId"].(string)
		} else {
			buyerID = mm["userId"].(string)
		}
	}
	if strings.Contains(string(tm.Raw), colleaguePhone) {
		t.Fatalf("team must mask phones: %s", tm.Raw)
	}
	expectCode(t, call(t, req{method: "PUT", path: team + "/members/" + adminID, token: admin, body: map[string]any{"role": "buyer"}}), 409, "last_admin", "demote last admin")
	expectCode(t, call(t, req{method: "DELETE", path: team + "/members/" + adminID, token: admin}), 409, "last_admin", "last admin leaves")
	up := call(t, req{method: "PUT", path: team + "/members/" + buyerID, token: admin, body: map[string]any{"role": "approver", "approvalLimitKobo": 5}})
	expect(t, up, 200, "make approver")
	for _, m := range up.get("members").([]any) {
		if mm := m.(map[string]any); mm["userId"] == buyerID && (mm["role"] != "approver" || mm["approvalLimitKobo"] != nil) {
			t.Fatalf("approvers carry no limit: %s", up.Raw)
		}
	}

	// Invites by email can be cancelled; the colleague can leave.
	x := post(t, team+"/invites", admin, map[string]any{"email": "later@ezeschools.ng", "role": "buyer"})
	expect(t, x, 201, "invite by email")
	expect(t, call(t, req{method: "DELETE", path: team + "/invites/" + x.str("id"), token: admin}), 204, "revoke")
	expectCode(t, post(t, "/api/v1/business-invites/preview", stranger, map[string]any{"token": inviteToken(t, x)}), 422, "invite_invalid", "revoked link")
	expect(t, call(t, req{method: "DELETE", path: team + "/members/" + buyerID, token: colleague}), 204, "colleague leaves")
	expect(t, get(t, "/api/v1/business/"+biz, colleague), 404, "gone")
	_ = secret

	// Suspension is visible to the business with its reason.
	expect(t, post(t, "/api/v1/staff/b2b/businesses/"+biz+"/status", mgr, map[string]any{"status": "suspended", "reason": "Unpaid invoices"}), 200, "suspend")
	if b := get(t, "/api/v1/business/"+biz, admin); b.str("status") != "suspended" || b.str("statusReason") != "Unpaid invoices" {
		t.Fatalf("suspended business: %s", b.Raw)
	}
}

// Wholesale quantity breaks are for members of a verified business only.
func TestTradePricesNeedVerifiedBusiness(t *testing.T) {
	t.Parallel()
	listing := seed.Extra["tierListingId"]
	if listing == "" {
		t.Skip("seed has no listing with tier prices")
	}
	price := func(tok string) float64 {
		t.Helper()
		expect(t, post(t, "/api/v1/cart/items", tok, map[string]any{"listingId": listing, "quantity": 10, "replace": true}), 200, "add to cart")
		v := get(t, "/api/v1/cart", tok)
		expect(t, v, 200, "cart")
		return v.num("lines", "0", "unitPriceKobo")
	}
	stranger, _ := wholesaleSignupPhone(t, "Retail", "Buyer")
	buyer := businessLogin(t, "business_buyer")
	if a, b := price(stranger), price(buyer); !(b < a) {
		t.Fatalf("verified business should get the tier price: stranger %v, business %v", a, b)
	}
}
