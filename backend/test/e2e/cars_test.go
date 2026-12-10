//go:build e2e

package e2e

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// upload makes a finished upload of the given purpose and returns its file id.
func upload(t *testing.T, tok, purpose, contentType string) string {
	t.Helper()
	up := post(t, "/api/v1/files/uploads", tok, map[string]any{"purpose": purpose, "contentType": contentType, "sizeBytes": 2048, "name": "test file"})
	expect(t, up, 201, "upload "+purpose)
	expect(t, post(t, "/api/v1/files/"+up.str("fileId")+"/complete", tok, map[string]any{}), 200, "complete upload")
	return up.str("fileId")
}

func carItems(result string) []any {
	areas := []string{"engine", "gearbox", "brakes", "suspension", "steering", "body", "electricals", "air_conditioning", "interior", "tyres", "documents_vin"}
	out := make([]any, len(areas))
	for i, a := range areas {
		out[i] = map[string]any{"area": a, "result": "ok"}
	}
	if result != "ok" {
		out[2] = map[string]any{"area": "brakes", "result": result, "note": "Front pads worn"}
	}
	return out
}

// TestCars: staff list a car, add a photo and the papers (verified by a second person), inspect
// and publish it; the public finds it, books a viewing and asks about financing; staff work the
// queues; selling the car cancels the open viewings.
func TestCars(t *testing.T) {
	if seed.Extra["carSlug"] == "" {
		t.Skip("seed has no cars")
	}
	sales, admin := staffLogin(t, "car_sales"), staffLogin(t, "admin")
	expect(t, get(t, "/api/v1/staff/cars", staffLogin(t, "cashier")), 403, "cashier can't see cars")

	// Seeded cars are public; the draft is not.
	list := get(t, "/api/v1/cars?sort=price_asc", "")
	expect(t, list, 200, "public list")
	if list.num("total") < 3 || len(list.get("makes").([]any)) == 0 {
		t.Fatalf("public list: %s", list.Raw)
	}
	page := get(t, "/api/v1/cars/"+seed.Extra["carSlug"], "")
	expect(t, page, 200, "public car")
	if page.get("inspection", "status") != "passed" || len(page.get("verifiedDocuments").([]any)) < 2 || len(page.get("photos").([]any)) != 1 {
		t.Fatalf("public car: %s", page.Raw)
	}
	if strings.Contains(string(page.Raw), "inspectorName") || strings.Contains(string(page.Raw), "fileId") {
		t.Fatalf("public car leaks staff fields: %s", page.Raw)
	}
	draft := get(t, "/api/v1/staff/cars/"+seed.Extra["carDraftId"], sales)
	expect(t, get(t, "/api/v1/cars/"+draft.str("slug"), ""), 404, "draft isn't public")
	expectCode(t, post(t, "/api/v1/staff/cars/"+draft.str("id")+"/status", sales, map[string]any{"action": "publish"}), 409, "not_ready", "publish unfinished draft")

	// List a Nigerian-used car: it needs ownership, licence and roadworthiness papers.
	sellers := get(t, "/api/v1/staff/cars/sellers", sales)
	vin := fmt.Sprintf("JTDBR32E%09d", time.Now().UnixNano()%1_000_000_000)
	in := map[string]any{"sellerId": sellers.str("0", "id"), "make": "Corvan", "model": "E200", "year": 2018, "bodyType": "sedan",
		"transmission": "automatic", "fuelType": "petrol", "mileageKm": 72000, "condition": "nigerian_used", "vin": vin,
		"stateCode": "LA", "city": "Ikeja", "priceKobo": 1_250_000_000}
	expectCode(t, post(t, "/api/v1/staff/cars", sales, map[string]any{"sellerId": in["sellerId"], "make": "X", "model": "Y", "year": 2024,
		"transmission": "manual", "mileageKm": 900, "condition": "brand_new", "stateCode": "LA", "city": "Ikeja", "priceKobo": 100}), 422, "invalid_mileage", "brand new with mileage")
	cr := post(t, "/api/v1/staff/cars", sales, in)
	expect(t, cr, 201, "list car")
	id := cr.str("id")
	if cr.str("status") != "draft" || len(cr.get("blockers").([]any)) != 5 {
		t.Fatalf("new car: %s", cr.Raw)
	}
	expectCode(t, post(t, "/api/v1/staff/cars", sales, in), 409, "vin_exists", "same VIN twice")
	base := "/api/v1/staff/cars/" + id

	expect(t, post(t, base+"/photos", sales, map[string]any{"fileId": upload(t, sales, "car_image", "image/jpeg")}), 200, "add photo")
	expectCode(t, post(t, base+"/photos", sales, map[string]any{"fileId": upload(t, sales, "car_document", "application/pdf")}), 422, "invalid_file", "document as photo")
	var c resp
	for _, kind := range []string{"proof_of_ownership", "vehicle_licence", "roadworthiness"} {
		c = post(t, base+"/documents", sales, map[string]any{"kind": kind, "fileId": upload(t, sales, "car_document", "application/pdf")})
		expect(t, c, 200, "add "+kind)
	}
	docs := c.get("documents").([]any)
	doc0 := docs[0].(map[string]any)["id"].(string)
	expectCode(t, post(t, base+"/documents/"+doc0+"/verify", sales, nil), 403, "separation_of_duties", "uploader verifies own paper")
	for _, d := range docs {
		expect(t, post(t, base+"/documents/"+d.(map[string]any)["id"].(string)+"/verify", admin, nil), 200, "verify paper")
	}
	expectCode(t, call(t, req{method: "DELETE", path: base + "/documents/" + doc0, token: sales}), 409, "cannot_remove", "remove verified paper")
	// The private paper downloads for car staff only.
	fileID := docs[0].(map[string]any)["fileId"].(string)
	expect(t, get(t, "/api/v1/files/"+fileID+"/url", admin), 200, "admin downloads paper")
	expect(t, get(t, "/api/v1/files/"+fileID+"/url", staffLogin(t, "cashier")), 404, "cashier can't download paper")

	expectCode(t, post(t, base+"/inspections", sales, map[string]any{"items": carItems("ok")[:3]}), 422, "area_missing", "partial inspection")
	ins := post(t, base+"/inspections", sales, map[string]any{"items": carItems("attention")})
	expect(t, ins, 200, "inspect")
	if ins.str("inspection", "status") != "passed_with_notes" || len(ins.get("blockers").([]any)) != 0 {
		t.Fatalf("inspection: %s", ins.Raw)
	}
	pub := post(t, base+"/status", sales, map[string]any{"action": "publish"})
	expect(t, pub, 200, "publish")
	slug := pub.str("slug")
	if pub.str("status") != "active" || pub.str("publishedAt") == "" {
		t.Fatalf("publish: %s", pub.Raw)
	}
	expect(t, call(t, req{method: "DELETE", path: base + "/photos/" + pub.str("photos", "0", "id"), token: sales}), 409, "last photo of a live car")
	f := get(t, "/api/v1/cars?make=corvan&condition=nigerian_used&state=LA", "")
	if f.num("total") < 1 || !strings.Contains(string(f.Raw), `"slug":"`+slug+`"`) || strings.Contains(string(f.Raw), `"condition":"foreign_used"`) {
		t.Fatalf("filtered list: %s", f.Raw)
	}

	// The public books a viewing (texted) and asks about financing.
	phone := randomPhone()
	day := time.Now().Add(48 * time.Hour).Format(time.DateOnly)
	vw := post(t, "/api/v1/cars/"+slug+"/viewings", "", map[string]any{"name": "Tunde Bakare", "phone": phone, "date": day, "slot": "morning"})
	expect(t, vw, 201, "request viewing")
	ref := vw.str("reference")
	waitForText(t, phone, ref)
	expectCode(t, post(t, "/api/v1/cars/"+slug+"/viewings", "", map[string]any{"name": "Tunde Bakare", "phone": phone, "date": day, "slot": "afternoon"}),
		409, "viewing_exists", "second request for the same car")
	expectCode(t, post(t, "/api/v1/cars/"+slug+"/viewings", "", map[string]any{"name": "A", "phone": randomPhone(), "date": "2020-01-01", "slot": "morning"}),
		422, "invalid_date", "past date")
	expectCode(t, post(t, "/api/v1/cars/"+draft.str("slug")+"/viewings", "", map[string]any{"name": "A", "phone": randomPhone(), "date": day, "slot": "morning"}),
		404, "not_found", "viewing a draft")
	expect(t, post(t, "/api/v1/cars/"+slug+"/financing", "", map[string]any{"name": "Tunde Bakare", "phone": phone, "incomeBand": "500k_1m",
		"downPaymentKobo": 400_000_000, "shareConsent": false}), 201, "financing enquiry")
	expectCode(t, post(t, "/api/v1/cars/"+slug+"/financing", "", map[string]any{"name": "T", "phone": randomPhone(), "downPaymentKobo": 9_000_000_000}),
		422, "invalid_down_payment", "down payment above price")

	// Staff confirm the viewing; the enquiry can't be referred without consent.
	vs := get(t, "/api/v1/staff/cars/viewings?carId="+id, sales)
	if len(vs.List) != 1 {
		t.Fatalf("viewings: %s", vs.Raw)
	}
	vid := vs.List[0].(map[string]any)["id"].(string)
	expectCode(t, post(t, "/api/v1/staff/cars/viewings/"+vid, sales, map[string]any{"status": "completed"}), 409, "invalid_status", "complete before confirm")
	expect(t, post(t, "/api/v1/staff/cars/viewings/"+vid, sales, map[string]any{"status": "confirmed", "note": "Called, coming at 10"}), 200, "confirm viewing")
	waitForText(t, phone, "is confirmed")
	var fin string
	for _, e := range get(t, "/api/v1/staff/cars/financing?status=new", sales).List {
		if m := e.(map[string]any); m["carId"] == id {
			fin = m["id"].(string)
		}
	}
	if fin == "" {
		t.Fatal("financing enquiry not in the queue")
	}
	expect(t, post(t, "/api/v1/staff/cars/financing/"+fin, sales, map[string]any{"status": "contacted"}), 200, "contacted")
	expectCode(t, post(t, "/api/v1/staff/cars/financing/"+fin, sales, map[string]any{"status": "referred"}), 409, "no_consent", "refer without consent")

	// Reserve, then sell: the confirmed viewing is cancelled and the customer told.
	expect(t, post(t, base+"/status", sales, map[string]any{"action": "reserve"}), 200, "reserve")
	if get(t, "/api/v1/cars/"+slug, "").str("status") != "reserved" {
		t.Fatal("public page should show reserved")
	}
	expectCode(t, post(t, "/api/v1/cars/"+slug+"/viewings", "", map[string]any{"name": "B", "phone": randomPhone(), "date": day, "slot": "morning"}),
		409, "car_unavailable", "viewing a reserved car")
	sold := post(t, base+"/status", sales, map[string]any{"action": "sell"})
	expect(t, sold, 200, "sell")
	waitForText(t, phone, "is cancelled")
	expectCode(t, post(t, base+"/status", sales, map[string]any{"action": "publish"}), 409, "invalid_status", "publish a sold car")
	expectCode(t, call(t, req{method: "PUT", path: base, token: sales, body: in}), 409, "car_sold", "edit a sold car")
	if get(t, "/api/v1/cars/"+slug, "").str("status") != "sold" {
		t.Fatal("sold page should stay, marked sold")
	}
}
