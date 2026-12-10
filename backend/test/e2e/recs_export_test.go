//go:build e2e

package e2e

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// internalURL is the API's internal listener (INTERNAL_ADDR), which nginx never routes.
func internalURL() string {
	if u := os.Getenv("INTERNAL_URL"); u != "" {
		return u
	}
	return "http://127.0.0.1:8081"
}

// internalCall makes a raw request to the internal listener.
func internalCall(t *testing.T, method, path, token string, body any) (int, []byte) {
	t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	r, err := http.NewRequest(method, internalURL()+path, rd)
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Content-Type", "application/json")
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := client.Do(r)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	return res.StatusCode, raw
}

// ndjsonLines decodes an export and checks it ended with the success trailer.
func ndjsonLines(t *testing.T, raw []byte) []map[string]any {
	t.Helper()
	var out []map[string]any
	sc := bufio.NewScanner(bytes.NewReader(raw))
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for sc.Scan() {
		var m map[string]any
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
			t.Fatalf("export line is not JSON: %q", truncate(sc.Text()))
		}
		out = append(out, m)
	}
	if len(out) == 0 || out[len(out)-1]["end"] != true {
		t.Fatalf("export must end with {\"end\":true}: %s", truncate(string(raw)))
	}
	return out[:len(out)-1]
}

// TestRecommenderExportsAndForYou covers the machine client, the pseudonymised exports, personal
// candidates coming back through the pull, and consent switching the "for you" shelf.
func TestRecommenderExportsAndForYou(t *testing.T) {
	fake, _ := startFakeRecommender(t)
	clientID, secret := seed.Extra["recsClientId"], seed.Extra["recsClientSecret"]
	if secret == "" {
		t.Fatal("the seed should create the recommender's client (recsClientSecret)")
	}

	// Client credentials: wrong secret refused; the token carries only the scope asked for.
	if st, _ := internalCall(t, "POST", "/internal/auth/token", "", map[string]any{"clientId": clientID, "clientSecret": secret + "x"}); st != 401 {
		t.Fatalf("wrong secret should be 401, got %d", st)
	}
	st, raw := internalCall(t, "POST", "/internal/auth/token", "", map[string]any{"clientId": clientID, "clientSecret": secret, "scope": "recs.export"})
	if st != 200 {
		t.Fatalf("token: %d %s", st, truncate(string(raw)))
	}
	var tok struct {
		AccessToken string `json:"accessToken"`
	}
	_ = json.Unmarshal(raw, &tok)
	if st, _ := internalCall(t, "GET", "/internal/recs/export/catalogue", "", nil); st != 401 {
		t.Fatalf("export without a token should be 401, got %d", st)
	}
	if st, _ := internalCall(t, "GET", "/internal/recs/export/catalogue", customerLogin(t, "customer"), nil); st != 401 {
		t.Fatalf("a shopper's token must not open the exports, got %d", st)
	}
	expect(t, get(t, "/internal/recs/export/catalogue", tok.AccessToken), 404, "exports are not on the public listener")

	// Catalogue export: live retail products, no personal data.
	prods := inStock(t, 3)
	a, b, c := prods[0], prods[1], prods[2]
	st, raw = internalCall(t, "GET", "/internal/recs/export/catalogue", tok.AccessToken, nil)
	if st != 200 {
		t.Fatalf("catalogue export: %d %s", st, truncate(string(raw)))
	}
	cat := ndjsonLines(t, raw)
	seen := false
	for _, row := range cat {
		if row["productId"] == a["id"] {
			seen = row["title"] != "" && row["categoryId"] != nil
		}
	}
	if !seen {
		t.Fatalf("catalogue export should include %v with its category", a["id"])
	}

	// The customer consents to analytics and personalisation, then views product a.
	shopper := customerLogin(t, "customer")
	email, phone, _, _, userID := account(t, "customer")
	for _, purpose := range []string{"analytics", "personalisation"} {
		expect(t, post(t, "/api/v1/consents", shopper, map[string]any{"purpose": purpose, "granted": true, "policyVersion": "e2e", "source": "web"}), 204, "consent "+purpose)
	}
	anon := newUUID()
	ev := post(t, "/api/v1/events", shopper, map[string]any{"anonymousId": anon, "sessionId": "e2e-" + anon[:8], "app": "market",
		"events": []map[string]any{{"type": "product_view", "occurredAt": time.Now().UTC().Add(-time.Minute), "productId": a["id"]}}})
	expect(t, ev, 200, "events")
	if ev.num("accepted") != 1 {
		t.Fatalf("event should be accepted with consent: %s", truncate(string(ev.Raw)))
	}

	// Interactions export: the view appears under a subject id, never the user id or contacts.
	since := time.Now().UTC().Add(-10 * time.Minute).Format(time.RFC3339)
	st, raw = internalCall(t, "GET", "/internal/recs/export/interactions?since="+since, tok.AccessToken, nil)
	if st != 200 {
		t.Fatalf("interactions export: %d %s", st, truncate(string(raw)))
	}
	for _, secretText := range []string{userID, email, phone, anon, "e2e-" + anon[:8]} {
		if secretText != "" && strings.Contains(string(raw), secretText) {
			t.Fatalf("the export must not contain %q", secretText)
		}
	}
	subject := ""
	for _, row := range ndjsonLines(t, raw) {
		if row["productId"] == a["id"] && row["event"] == "product_view" && row["subjectId"] != nil {
			subject = row["subjectId"].(string)
		}
	}
	if len(subject) != 32 {
		t.Fatalf("the consented view should carry a 32-character subject id: %s", truncate(string(raw)))
	}
	// Impressions export: a shelf showed a and b; the shopper opened b from it. One list, labelled.
	shelfResp := get(t, "/api/v1/recommendations?surface=trending", "")
	reqID := shelfResp.str("requestId")
	if len(reqID) != 36 {
		t.Fatalf("a shelf with items should carry a request id: %s", truncate(string(shelfResp.Raw)))
	}
	now := time.Now().UTC().Add(-30 * time.Second)
	recEv := func(typ string, prod any, pos int) map[string]any {
		return map[string]any{"type": typ, "occurredAt": now, "productId": prod, "surface": "trending", "position": pos,
			"recRequestId": reqID, "strategy": shelfResp.str("strategy")}
	}
	ev = post(t, "/api/v1/events", shopper, map[string]any{"anonymousId": anon, "app": "market", "events": []map[string]any{
		recEv("rec_impression", a["id"], 0), recEv("rec_impression", b["id"], 1), recEv("rec_click", b["id"], 1)}})
	if ev.num("accepted") != 3 {
		t.Fatalf("shelf events should be accepted with consent: %s", truncate(string(ev.Raw)))
	}
	st, raw = internalCall(t, "GET", "/internal/recs/export/impressions?since="+since, tok.AccessToken, nil)
	if st != 200 {
		t.Fatalf("impressions export: %d %s", st, truncate(string(raw)))
	}
	for _, secretText := range []string{userID, anon, reqID} {
		if strings.Contains(string(raw), secretText) {
			t.Fatalf("the impressions export must not contain %q", secretText)
		}
	}
	// Earlier runs may have left lists for the same products: look for this run's shape.
	lists := map[any]map[any]any{}
	for _, row := range ndjsonLines(t, raw) {
		if row["subjectId"] == subject && (row["productId"] == a["id"] || row["productId"] == b["id"]) {
			if lists[row["listId"]] == nil {
				lists[row["listId"]] = map[any]any{}
			}
			lists[row["listId"]][row["productId"]] = row["clicked"]
		}
	}
	found := false
	for _, l := range lists {
		found = found || (len(l) == 2 && l[a["id"]] == false && l[b["id"]] == true)
	}
	if !found {
		t.Fatalf("a list with a shown and b clicked expected: %v", lists)
	}

	if st, _ := internalCall(t, "GET", "/internal/recs/export/interactions?since=2020-01-01T00:00:00Z", tok.AccessToken, nil); st != 422 {
		t.Fatalf("a window over 400 days should be refused, got %d", st)
	}

	// The recommender sends personal candidates for that subject (and one for an unknown subject,
	// which is skipped), plus vectors that keep c closest to what the customer viewed.
	version := fmt.Sprint("e2e-personal-", time.Now().UnixNano())
	fake.serve(version, []map[string]any{
		{"type": "subject_candidate", "subjectId": subject, "productId": c["id"], "score": 0.9, "rank": 1},
		{"type": "subject_candidate", "subjectId": subject, "productId": b["id"], "score": 0.8, "rank": 2},
		{"type": "subject_candidate", "subjectId": "unknownSubject00000000000000000a", "productId": b["id"], "score": 0.8, "rank": 1},
		{"type": "item_neighbour", "kind": "similar", "productId": a["id"], "neighbourProductId": c["id"], "score": 0.9, "rank": 1},
		{"type": "item_vector", "productId": a["id"], "vector": vec8(0, 0)},
		{"type": "item_vector", "productId": c["id"], "vector": vec8(0, 0.2)},
		{"type": "item_vector", "productId": b["id"], "vector": vec8(4, 0)},
	})
	admin := staffLogin(t, "admin")
	pulled := post(t, "/api/v1/staff/recommendations/pull", admin, nil)
	if pulled.str("status") != "imported" || pulled.num("rowsImported") != 6 || pulled.num("rowsDropped") != 0 {
		t.Fatalf("personal set should import 6 rows (unknown subject skipped): %s", truncate(string(pulled.Raw)))
	}

	// Signed in with consent: personal, from the model, c first, and never what they just viewed.
	fy := get(t, "/api/v1/recommendations?surface=home_for_you&limit=6", shopper)
	expect(t, fy, 200, "for you")
	items := fy.get("items").([]any)
	if fy.get("personal") != true || fy.str("strategy") != "model" || len(items) < 2 || items[0].(map[string]any)["id"] != c["id"] {
		t.Fatalf("for you should be personal from the model with c first: %s", truncate(string(fy.Raw)))
	}
	for _, it := range items {
		if it.(map[string]any)["id"] == a["id"] {
			t.Fatal("for you must not repeat the product just viewed")
		}
	}

	// Signed out: the same shelf for everyone.
	anonShelf := get(t, "/api/v1/recommendations?surface=home_for_you", "")
	if anonShelf.get("personal") != false || len(anonShelf.get("items").([]any)) == 0 {
		t.Fatalf("signed out should get a non-personal shelf: %s", truncate(string(anonShelf.Raw)))
	}

	// Withdrawing consent switches personalisation off at once.
	expect(t, post(t, "/api/v1/consents", shopper, map[string]any{"purpose": "personalisation", "granted": false, "policyVersion": "e2e", "source": "web"}), 204, "withdraw")
	off := get(t, "/api/v1/recommendations?surface=home_for_you", shopper)
	if off.get("personal") != false {
		t.Fatalf("after withdrawal for you must not be personal: %s", truncate(string(off.Raw)))
	}
	if fake.unauth != 0 {
		t.Fatalf("every pull should carry the bearer token; %d did not", fake.unauth)
	}
}
