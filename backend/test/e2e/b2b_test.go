//go:build e2e

package e2e

import (
	"fmt"
	"net/url"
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

// sentQuote has the buyer ask for a quote and a B2B manager price and send it.
func sentQuote(t *testing.T, buyer, mgr, biz, listing string, qty int, unitKobo int64) string {
	t.Helper()
	r := post(t, "/api/v1/quotes", buyer, map[string]any{"businessId": biz, "deliveryState": "LA",
		"lines": []any{map[string]any{"listingId": listing, "description": "Office laptops", "quantity": qty}}})
	expect(t, r, 201, "request quote")
	number := r.str("quoteNumber")
	until := time.Now().Add(7 * 24 * time.Hour).Format(time.DateOnly)
	expect(t, call(t, req{method: "PUT", path: "/api/v1/staff/b2b/quotes/" + number + "/pricing", token: mgr, body: map[string]any{
		"lines":           []any{map[string]any{"listingId": listing, "description": "Office laptops", "quantity": qty, "unitPriceKobo": unitKobo}},
		"deliveryFeeKobo": 0, "validUntil": until, "staffNote": "Bulk price"}}), 200, "price quote")
	expect(t, post(t, "/api/v1/staff/b2b/quotes/"+number+"/send", mgr, nil), 200, "send quote")
	return number
}

func acceptQuote(t *testing.T, tok, biz, number, address, provider string) resp {
	t.Helper()
	return call(t, req{method: "POST", path: "/api/v1/business/" + biz + "/quotes/" + number + "/accept", token: tok,
		headers: map[string]string{"Idempotency-Key": newKey()}, body: map[string]any{"addressId": address, "provider": provider}})
}

func TestQuotesAndApprovals(t *testing.T) {
	listing, biz := seed.Extra["tierListingId"], seed.Extra["businessId"]
	if listing == "" || biz == "" {
		t.Skip("seed has no business or tier listing")
	}
	buyer, approver := businessLogin(t, "business_buyer"), businessLogin(t, "business_approver")
	mgr := staffLogin(t, "b2b_manager")
	buyerAddr := lagosAddress(t, buyer)

	// Public form: contact details required; the honeypot looks successful but stores nothing.
	pub := map[string]any{"contactName": "Ngozi Eze", "companyName": "Bright Minds School", "contactEmail": "bursar@example.com",
		"lines": []any{map[string]any{"description": "40 Chromebooks", "quantity": 40}}}
	r := post(t, "/api/v1/quotes", "", pub)
	expect(t, r, 201, "public quote")
	public := r.str("quoteNumber")
	pub["website"] = "http://spam.example"
	if r = post(t, "/api/v1/quotes", "", pub); r.Status != 201 || r.str("quoteNumber") != "" {
		t.Fatalf("honeypot: %d %s", r.Status, r.Raw)
	}
	expectCode(t, post(t, "/api/v1/quotes", "", map[string]any{"lines": pub["lines"]}), 422, "contact_required", "public quote without contact")

	// Staff queue; free-text lines can't be sent until matched to TechShop listings.
	q := get(t, "/api/v1/staff/b2b/quotes?status=open&q="+public, mgr)
	expect(t, q, 200, "staff queue")
	if q.str("0", "number") != public {
		t.Fatalf("public request not in the queue: %s", q.Raw)
	}
	expect(t, post(t, "/api/v1/staff/b2b/quotes/"+public+"/claim", staffLogin(t, "support_agent"), nil), 403, "support can't claim")
	expect(t, post(t, "/api/v1/staff/b2b/quotes/"+public+"/claim", mgr, nil), 200, "claim")
	expectCode(t, post(t, "/api/v1/staff/b2b/quotes/"+public+"/send", mgr, nil), 409, "quote_not_priced", "send unpriced")
	expect(t, post(t, "/api/v1/staff/b2b/quotes/"+public+"/close", mgr, map[string]any{"reason": "We don't stock Chromebooks"}), 200, "close")

	// ₦300,000 × 2 is above the buyer's ₦500,000 limit: the order waits for an approver.
	number := sentQuote(t, buyer, mgr, biz, listing, 2, 30_000_000)
	v := get(t, "/api/v1/business/"+biz+"/quotes/"+number, buyer)
	expect(t, v, 200, "buyer quote")
	if v.str("status") != "sent" || v.num("totalKobo") != 60_000_000 || v.num("vatKobo") <= 0 {
		t.Fatalf("sent quote: %s", v.Raw)
	}
	expect(t, get(t, "/api/v1/business/"+biz+"/quotes/"+number, customerLogin(t, "customer")), 401, "retail token on wholesale route")

	placed := acceptQuote(t, buyer, biz, number, buyerAddr, "paystack")
	expect(t, placed, 201, "accept quote")
	if placed.str("payment", "status") != "awaiting_approval" {
		t.Fatalf("order above the limit should wait: %s", placed.Raw)
	}
	order := placed.str("orderId")
	expectCode(t, acceptQuote(t, buyer, biz, number, buyerAddr, "paystack"), 409, "quote_not_open", "accept twice")
	expect(t, post(t, "/api/v1/business/"+biz+"/approvals/"+order, buyer, map[string]any{"approve": true}), 403, "buyer can't approve")

	list := get(t, "/api/v1/business/"+biz+"/approvals?status=pending", approver)
	expect(t, list, 200, "approvals")
	if !strings.Contains(string(list.Raw), order) {
		t.Fatalf("pending approval missing: %s", list.Raw)
	}
	ok := post(t, "/api/v1/business/"+biz+"/approvals/"+order, approver, map[string]any{"approve": true})
	expect(t, ok, 200, "approve")
	if ok.str("provider") != "paystack" || ok.str("paymentId") == "" {
		t.Fatalf("approval should open the payment: %s", ok.Raw)
	}
	expectCode(t, post(t, "/api/v1/business/"+biz+"/approvals/"+order, approver, map[string]any{"approve": true}), 409, "approval_closed", "approve twice")
	if v = get(t, "/api/v1/business/"+biz+"/quotes/"+number, buyer); v.str("status") != "accepted" || v.str("orderNumber") != placed.str("orderNumber") {
		t.Fatalf("accepted quote: %s", v.Raw)
	}

	// Rejected: the order is cancelled and its stock released.
	second := sentQuote(t, buyer, mgr, biz, listing, 2, 30_000_000)
	placed = acceptQuote(t, buyer, biz, second, buyerAddr, "paystack")
	expect(t, placed, 201, "accept second")
	expectCode(t, post(t, "/api/v1/business/"+biz+"/approvals/"+placed.str("orderId"), approver, map[string]any{"approve": false}), 422, "reason_required", "reject without reason")
	expect(t, post(t, "/api/v1/business/"+biz+"/approvals/"+placed.str("orderId"), approver, map[string]any{"approve": false, "reason": "Over budget"}), 200, "reject")
	if o := get(t, "/api/v1/me/orders/"+placed.str("orderNumber"), buyer); o.str("status") != "cancelled" {
		t.Fatalf("rejected order should be cancelled: %s", o.Raw)
	}

	// Declined by the business.
	third := sentQuote(t, buyer, mgr, biz, listing, 1, 25_000_000)
	expect(t, post(t, "/api/v1/business/"+biz+"/quotes/"+third+"/decline", buyer, map[string]any{"reason": "Found it cheaper"}), 200, "decline")
	expectCode(t, acceptQuote(t, buyer, biz, third, buyerAddr, "paystack"), 409, "quote_not_open", "accept declined")
}

func lagosAddress(t *testing.T, tok string) string {
	t.Helper()
	a := post(t, "/api/v1/me/addresses", tok, map[string]any{"recipientName": "Stores Officer", "phone": "0803 123 4590", "line1": "3 Allen Avenue", "city": "Ikeja", "stateCode": "LA"})
	expect(t, a, 201, "address")
	return a.str("id")
}

// TestCreditTerms runs after TestQuotesAndApprovals (same seeded business; not parallel).
func TestCreditTerms(t *testing.T) {
	listing, biz := seed.Extra["tierListingId"], seed.Extra["businessId"]
	if listing == "" || biz == "" {
		t.Skip("seed has no business or tier listing")
	}
	admin, buyer, approver := businessLogin(t, "business_admin"), businessLogin(t, "business_buyer"), businessLogin(t, "business_approver")
	mgr, finance := staffLogin(t, "b2b_manager"), staffLoginFresh(t, "finance_manager")
	addr := lagosAddress(t, approver)
	base := "/api/v1/business/" + biz + "/credit"
	staff := "/api/v1/staff/b2b/businesses/" + biz + "/credit"

	if c := get(t, base, buyer); c.str("status") != "none" {
		t.Fatalf("no credit yet: %s", c.Raw)
	}
	number := sentQuote(t, buyer, mgr, biz, listing, 2, 30_000_000)
	expectCode(t, acceptQuote(t, approver, biz, number, addr, "credit"), 409, "no_credit", "on account without credit")

	expect(t, post(t, base, buyer, map[string]any{"limitKobo": 200_000_000, "termDays": 30}), 403, "buyer applies")
	expect(t, post(t, base, admin, map[string]any{"limitKobo": 200_000_000, "termDays": 45}), 422, "bad term")
	expect(t, post(t, base, admin, map[string]any{"limitKobo": 200_000_000, "termDays": 30, "note": "About ₦1m a month"}), 201, "apply")
	expectCode(t, post(t, base, admin, map[string]any{"limitKobo": 200_000_000, "termDays": 30}), 409, "credit_exists", "apply twice")

	// Dual control: the account manager proposes, finance approves; neither can do the other's step.
	expectCode(t, post(t, staff+"/decision", finance, map[string]any{"approve": true}), 409, "nothing_proposed", "approve before proposal")
	expect(t, post(t, staff+"/proposal", finance, map[string]any{"limitKobo": 150_000_000, "termDays": 30, "note": "x"}), 403, "finance proposes")
	expect(t, post(t, staff+"/proposal", mgr, map[string]any{"limitKobo": 150_000_000, "termDays": 30, "note": "Two years of card orders, references checked"}), 200, "propose")
	expect(t, post(t, staff+"/decision", mgr, map[string]any{"approve": true}), 403, "manager approves own proposal")
	ok := post(t, staff+"/decision", finance, map[string]any{"approve": true, "note": "OK"})
	expect(t, ok, 200, "approve")
	if ok.str("status") != "approved" || ok.num("limitKobo") != 150_000_000 {
		t.Fatalf("approved credit: %s", ok.Raw)
	}

	// Pay on account: confirmed at once; the second order doesn't fit what is left.
	placed := acceptQuote(t, approver, biz, number, addr, "credit")
	expect(t, placed, 201, "accept on account")
	if placed.str("payment", "status") != "succeeded" {
		t.Fatalf("on-account order should be paid: %s", placed.Raw)
	}
	if c := get(t, base, buyer); c.num("usedKobo") != 60_000_000 || c.num("availableKobo") != 90_000_000 {
		t.Fatalf("credit after order: %s", c.Raw)
	}
	big := sentQuote(t, buyer, mgr, biz, listing, 2, 50_000_000)
	expectCode(t, acceptQuote(t, approver, biz, big, addr, "credit"), 409, "credit_limit", "over the available credit")

	// Hold blocks on-account orders; closing needs nothing outstanding.
	expect(t, post(t, staff+"/status", finance, map[string]any{"status": "on_hold", "reason": "Cheque bounced"}), 200, "hold")
	small := sentQuote(t, buyer, mgr, biz, listing, 1, 20_000_000)
	expectCode(t, acceptQuote(t, approver, biz, small, addr, "credit"), 409, "credit_on_hold", "on hold")
	expect(t, post(t, staff+"/status", finance, map[string]any{"status": "approved"}), 200, "lift hold")
	expectCode(t, post(t, staff+"/status", finance, map[string]any{"status": "closed", "reason": "Customer asked"}), 409, "credit_in_use", "close with balance")
	expect(t, acceptQuote(t, approver, biz, small, addr, "credit"), 201, "on account after hold lifted")
}

// messageTo reports whether the dev outbox holds a message to addr containing text.
func messageTo(t *testing.T, addr, text string) bool {
	t.Helper()
	for _, m := range get(t, "/dev/messages?to="+urlEncode(addr), "").List {
		payload, _ := m.(map[string]any)["payload"].(map[string]any)
		if body, _ := payload["body"].(string); strings.Contains(body, text) {
			return true
		}
	}
	return false
}

// TestInvoicesAndDunning runs after TestCreditTerms, which left two on-account orders.
func TestInvoicesAndDunning(t *testing.T) {
	listing, biz := seed.Extra["tierListingId"], seed.Extra["businessId"]
	if listing == "" || biz == "" {
		t.Skip("seed has no business or tier listing")
	}
	buyer, approver := businessLogin(t, "business_buyer"), businessLogin(t, "business_approver")
	mgr := staffLogin(t, "b2b_manager")
	base := "/api/v1/business/" + biz + "/invoices"

	var list resp
	waitFor(t, "invoices for on-account orders", 20*time.Second, func() bool {
		list = get(t, base+"?status=open", buyer)
		return len(list.List) >= 2
	})
	first := list.List[len(list.List)-1].(map[string]any) // oldest: the ₦600,000 order
	number := first["number"].(string)
	if first["status"] != "issued" || first["balanceKobo"].(float64) != 60_000_000 || first["daysOverdue"].(float64) != 0 {
		t.Fatalf("on-account invoice: %v", first)
	}
	inv := get(t, base+"/"+number, buyer)
	expect(t, inv, 200, "invoice")
	if inv.str("billTo", "legalName") != "Dev Office Supplies Ltd" || inv.str("billTo", "tin") == "" || len(inv.get("lines").([]any)) == 0 {
		t.Fatalf("invoice detail: %s", inv.Raw)
	}
	if v, s := inv.num("vatKobo"), inv.num("subtotalKobo"); v <= 0 || v+s != inv.num("totalKobo") {
		t.Fatalf("subtotal + VAT should equal total: %s", inv.Raw)
	}
	p := get(t, base+"/"+number+"/pdf", buyer)
	expect(t, p, 200, "invoice pdf")
	if !strings.HasPrefix(string(p.Raw), "%PDF") || p.Header.Get("Content-Type") != "application/pdf" {
		t.Fatalf("not a PDF: %q %s", p.Header.Get("Content-Type"), truncate(string(p.Raw)))
	}
	stranger, _ := wholesaleSignupPhone(t, "Nosy", "Neighbour")
	expect(t, get(t, base+"/"+number, stranger), 404, "another business's invoice")
	if s := get(t, "/api/v1/staff/b2b/invoices?status=open&businessId="+biz, mgr); !strings.Contains(string(s.Raw), number) {
		t.Fatalf("staff receivables missing %s: %s", number, truncate(string(s.Raw)))
	}

	// Proforma for an order waiting for approval.
	q := sentQuote(t, buyer, mgr, biz, listing, 2, 30_000_000)
	placed := acceptQuote(t, buyer, biz, q, lagosAddress(t, buyer), "paystack")
	expect(t, placed, 201, "order for proforma")
	pf := get(t, "/api/v1/business/"+biz+"/orders/"+placed.str("orderNumber")+"/proforma", approver)
	expect(t, pf, 200, "proforma")
	if !strings.HasPrefix(string(pf.Raw), "%PDF") {
		t.Fatal("proforma is not a PDF")
	}

	// Dunning: 7 days overdue sends a reminder; 30+ days overdue holds credit.
	expect(t, post(t, "/dev/invoices/"+number+"/age/37", "", nil), 200, "age invoice")
	if v := get(t, base+"/"+number, buyer); v.str("status") != "overdue" || v.num("daysOverdue") != 7 {
		t.Fatalf("overdue invoice: %s", v.Raw)
	}
	waitFor(t, "overdue reminder", 20*time.Second, func() bool { return messageTo(t, "accounts@devoffice.ng", number+" is 7 days overdue") })
	expect(t, post(t, "/dev/invoices/"+number+"/age/24", "", nil), 200, "age past 30 days")
	if c := get(t, "/api/v1/business/"+biz+"/credit", buyer); c.str("status") != "on_hold" || c.num("availableKobo") != 0 {
		t.Fatalf("credit should be on hold: %s", c.Raw)
	}
	small := sentQuote(t, buyer, mgr, biz, listing, 1, 10_000_000)
	expectCode(t, acceptQuote(t, approver, biz, small, lagosAddress(t, approver), "credit"), 409, "credit_on_hold", "auto hold")
	if a := get(t, "/api/v1/staff/b2b/receivables/ageing", mgr); !strings.Contains(string(a.Raw), "Dev Office Supplies Ltd") {
		t.Fatalf("ageing: %s", truncate(string(a.Raw)))
	}
}

// TestInvoicePayments runs after dunning: the oldest invoice is 61 days overdue and credit is
// on hold. Part-pay by card, then a reserved-account deposit settles everything, lifts the hold
// and leaves the rest on account.
func TestInvoicePayments(t *testing.T) {
	biz := seed.Extra["businessId"]
	if biz == "" {
		t.Skip("seed has no business")
	}
	admin, buyer := businessLogin(t, "business_admin"), businessLogin(t, "business_buyer")
	mgr := staffLogin(t, "b2b_manager")
	base := "/api/v1/business/" + biz
	open := get(t, base+"/invoices?status=open", buyer)
	expect(t, open, 200, "open invoices")
	oldest := open.List[len(open.List)-1].(map[string]any)
	number, balance := oldest["number"].(string), int64(oldest["balanceKobo"].(float64))
	if oldest["status"] != "overdue" {
		t.Fatalf("expected the dunning test's overdue invoice: %v", oldest)
	}
	if c := get(t, base+"/credit", buyer); c.str("status") != "on_hold" {
		t.Fatalf("credit should start on hold: %s", c.Raw)
	}

	// Card, part payment; the same key replays the same payment.
	pay := func(key string, body map[string]any) resp {
		return call(t, req{method: "POST", path: base + "/invoices/" + number + "/payments", token: buyer, headers: map[string]string{"Idempotency-Key": key}, body: body})
	}
	expectCode(t, pay(newKey(), map[string]any{"provider": "paystack", "amountKobo": balance + 1}), 422, "invalid_amount", "more than the balance")
	key := newKey()
	card := pay(key, map[string]any{"provider": "paystack", "amountKobo": 10_000_000})
	expect(t, card, 201, "pay by card")
	if card.str("checkoutUrl") == "" || card.str("reference") == "" {
		t.Fatalf("card payment action: %s", card.Raw)
	}
	if again := pay(key, map[string]any{"provider": "paystack", "amountKobo": 10_000_000}); again.str("paymentId") != card.str("paymentId") || again.Header.Get("Idempotent-Replayed") != "true" {
		t.Fatalf("replay should return the same payment: %s", again.Raw)
	}
	expect(t, post(t, "/dev/pay/paystack/"+card.str("reference")+"/success", "", nil), 200, "card webhook")
	waitFor(t, "card payment applied", 20*time.Second, func() bool {
		v := get(t, base+"/invoices/"+number, buyer)
		return v.num("paidKobo") == 10_000_000 && v.num("balanceKobo") == float64(balance-10_000_000) && v.str("status") == "overdue"
	})

	// Reserved account: admins only, needs a BVN or NIN, one per business.
	acct := base + "/transfer-account"
	if r := get(t, acct, buyer); r.Status != 200 || strings.TrimSpace(string(r.Raw)) != "null" {
		t.Fatalf("no transfer account yet: %d %s", r.Status, r.Raw)
	}
	expect(t, post(t, acct, buyer, map[string]any{"bvn": "22222222222"}), 403, "buyer opens account")
	expectCode(t, post(t, acct, admin, map[string]any{}), 422, "bvn_or_nin_required", "no BVN or NIN")
	opened := post(t, acct, admin, map[string]any{"bvn": "22222222222"})
	expect(t, opened, 201, "open transfer account")
	accountNumber := opened.str("accountNumber")
	if len(accountNumber) != 10 || opened.str("hint") == "" {
		t.Fatalf("transfer account: %s", opened.Raw)
	}
	expectCode(t, post(t, acct, admin, map[string]any{"nin": "33333333333"}), 409, "account_exists", "second account")
	if strings.Contains(string(get(t, acct, buyer).Raw), "22222222222") {
		t.Fatal("the BVN must never be returned")
	}

	// A deposit naming the invoice pays it first, then the rest oldest first; the remainder
	// stays on account. The 30-day hold lifts.
	open = get(t, base+"/invoices?status=open", buyer)
	var owed int64
	for _, x := range open.List {
		owed += int64(x.(map[string]any)["balanceKobo"].(float64))
	}
	dep := post(t, "/dev/reserved/"+accountNumber+"/deposit?amount="+fmt.Sprint(owed+1_000_000)+"&narration="+url.QueryEscape("Payment for "+number), "", nil)
	expect(t, dep, 200, "deposit")
	waitFor(t, "deposit applied", 20*time.Second, func() bool {
		return len(get(t, base+"/invoices?status=open", buyer).List) == 0
	})
	if v := get(t, base+"/invoices/"+number, buyer); v.str("status") != "paid" || v.num("balanceKobo") != 0 {
		t.Fatalf("named invoice should be paid: %s", v.Raw)
	}
	rc := get(t, base+"/receipts", buyer)
	expect(t, rc, 200, "receipts")
	if len(rc.List) < 2 {
		t.Fatalf("expected card and deposit receipts: %s", rc.Raw)
	}
	latest := rc.List[0].(map[string]any)
	if latest["source"] != "reserved_account" || latest["onAccountKobo"].(float64) != 1_000_000 || !strings.HasPrefix(latest["invoices"].(string), number) {
		t.Fatalf("deposit receipt: %v", latest)
	}
	if c := get(t, base+"/credit", buyer); c.str("status") != "approved" || c.num("usedKobo") != 0 {
		t.Fatalf("hold should lift once paid: %s", c.Raw)
	}
	waitFor(t, "payment receipt email", 20*time.Second, func() bool { return messageTo(t, "accounts@devoffice.ng", "We've received") })
	if s := get(t, "/api/v1/staff/b2b/businesses/"+biz+"/receipts", mgr); len(s.List) != len(rc.List) {
		t.Fatalf("staff receipts: %s", truncate(string(s.Raw)))
	}

	// The same webhook delivered twice is applied once.
	expect(t, post(t, "/dev/pay/paystack/"+card.str("reference")+"/success", "", nil), 200, "card webhook again")
	time.Sleep(2 * time.Second)
	if n := len(get(t, base+"/receipts", buyer).List); n != len(rc.List) {
		t.Fatalf("a repeated webhook made a new receipt (%d → %d)", len(rc.List), n)
	}
}

// invoiceForOrder waits for the invoice of a business order and returns it.
func invoiceForOrder(t *testing.T, tok, biz, order string) map[string]any {
	t.Helper()
	var found map[string]any
	waitFor(t, "invoice for "+order, 20*time.Second, func() bool {
		for _, x := range get(t, "/api/v1/business/"+biz+"/invoices", tok).List {
			if m := x.(map[string]any); m["orderNumber"] == order {
				found = m
				return true
			}
		}
		return false
	})
	return found
}

// refundRequestFor waits for the requested refund of an order and returns its ID.
func refundRequestFor(t *testing.T, tok, order string) string {
	t.Helper()
	var id string
	waitFor(t, "refund request for "+order, 20*time.Second, func() bool {
		for _, r := range get(t, "/api/v1/staff/finance/refunds?status=requested", tok).List {
			if m := r.(map[string]any); m["orderNumber"] == order {
				id = m["id"].(string)
				return true
			}
		}
		return false
	})
	return id
}

// TestCreditNotesAndOfflinePayments runs after TestInvoicePayments (₦10,000 held on account,
// nothing owed): money on account pays a new invoice at once, a refund on an on-account order
// becomes a credit note, finance records a cheque, and a cancelled on-account order is voided.
func TestCreditNotesAndOfflinePayments(t *testing.T) {
	listing, biz := seed.Extra["tierListingId"], seed.Extra["businessId"]
	if listing == "" || biz == "" {
		t.Skip("seed has no business or tier listing")
	}
	buyer, approver := businessLogin(t, "business_buyer"), businessLogin(t, "business_approver")
	mgr, officer, manager := staffLogin(t, "b2b_manager"), staffLoginFresh(t, "finance_officer"), staffLoginFresh(t, "finance_manager")
	base := "/api/v1/business/" + biz
	addr := lagosAddress(t, approver)

	// ₦200,000 on account; the ₦10,000 held pays part of it straight away.
	placed := acceptQuote(t, approver, biz, sentQuote(t, buyer, mgr, biz, listing, 1, 20_000_000), addr, "credit")
	expect(t, placed, 201, "order on account")
	order := placed.str("orderNumber")
	inv := invoiceForOrder(t, buyer, biz, order)
	number := inv["number"].(string)
	if inv["paidKobo"].(float64) != 1_000_000 || inv["status"] != "partially_paid" {
		t.Fatalf("held money should pay the new invoice: %v", inv)
	}

	// Goodwill refund of ₦20,000: a credit note against the invoice, nothing sent anywhere.
	r := call(t, req{method: "POST", path: "/api/v1/staff/finance/refunds", token: officer, headers: map[string]string{"Idempotency-Key": newKey()},
		body: map[string]any{"orderNumber": order, "amountKobo": 2_000_000, "reason": "goodwill: late delivery"}})
	expect(t, r, 201, "request refund on an on-account order")
	expect(t, post(t, "/api/v1/staff/finance/refunds/"+r.str("id")+"/approve", manager, nil), 200, "approve refund")
	waitFor(t, "credit note applied", 20*time.Second, func() bool {
		return get(t, base+"/invoices/"+number, buyer).num("balanceKobo") == 17_000_000
	})
	if rc := get(t, base+"/receipts", buyer).List[0].(map[string]any); rc["source"] != "credit_note" || rc["amountKobo"].(float64) != 2_000_000 {
		t.Fatalf("credit note receipt: %v", rc)
	}

	// Finance records a cleared cheque against the invoice.
	rec := "/api/v1/staff/b2b/businesses/" + biz + "/receipts"
	today := time.Now().In(lagosTZ).Format(time.DateOnly)
	cheque := map[string]any{"method": "cheque", "reference": "chq 004512", "amountKobo": 7_000_000, "receivedOn": today, "invoiceNumber": number, "note": "Zenith cheque"}
	expect(t, post(t, rec, mgr, cheque), 403, "account manager records a payment")
	future := map[string]any{"method": "cheque", "reference": "CHQ-9", "amountKobo": 100_000, "receivedOn": time.Now().AddDate(0, 0, 3).Format(time.DateOnly)}
	expectCode(t, post(t, rec, officer, future), 422, "invalid_date", "dated in the future")
	got := post(t, rec, officer, cheque)
	expect(t, got, 201, "record cheque")
	if got.str("source") != "manual" || got.str("providerReference") != "CHQ 004512" || got.num("onAccountKobo") != 0 {
		t.Fatalf("manual receipt: %s", got.Raw)
	}
	expectCode(t, post(t, rec, manager, cheque), 409, "duplicate_reference", "same cheque twice")
	if v := get(t, base+"/invoices/"+number, buyer); v.num("balanceKobo") != 10_000_000 || v.str("status") != "partially_paid" {
		t.Fatalf("after the cheque: %s", v.Raw)
	}

	// A cancelled on-account order: the unpaid invoice is voided and its refund needs no credit.
	small := acceptQuote(t, approver, biz, sentQuote(t, buyer, mgr, biz, listing, 1, 5_000_000), addr, "credit")
	expect(t, small, 201, "second order on account")
	smallInv := invoiceForOrder(t, buyer, biz, small.str("orderNumber"))
	expect(t, post(t, "/api/v1/staff/orders/"+small.str("orderNumber")+"/cancel", staffLogin(t, "ops_manager"), map[string]any{"reason": "customer changed the spec"}), 200, "cancel")
	expect(t, post(t, "/api/v1/staff/finance/refunds/"+refundRequestFor(t, officer, small.str("orderNumber"))+"/approve", manager, nil), 200, "approve cancellation refund")
	waitFor(t, "invoice voided and credit settled", 20*time.Second, func() bool {
		return get(t, base+"/invoices/"+smallInv["number"].(string), buyer).str("status") == "void" &&
			get(t, base+"/credit", buyer).num("usedKobo") == 10_000_000
	})
	if n := len(get(t, base+"/receipts", buyer).List); n != len(get(t, rec, mgr).List) {
		t.Fatalf("business and staff see different receipts")
	}
	for _, x := range get(t, base+"/receipts", buyer).List {
		if m := x.(map[string]any); m["source"] == "credit_note" && m["amountKobo"].(float64) == 5_000_000 {
			t.Fatal("a voided invoice must not leave a credit on account")
		}
	}
}

// lagosTZ is West Africa Time (no daylight saving).
var lagosTZ = time.FixedZone("WAT", 3600)
