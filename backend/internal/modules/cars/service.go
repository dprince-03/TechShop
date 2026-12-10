// Package cars sells cars as listings, never through the cart: staff list a car with photos,
// ownership papers (verified by a second person) and an inspection; the public sees it, books a
// viewing or asks about financing; staff work the viewing and financing queues and mark the car
// reserved or sold. Money changes hands at the dealer in v1.
// Plan: docs/plan.md 2026-12-09 "M7 slice 2: cars decisions".
package cars

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/dprince-03/techshop/backend/internal/modules/notify"
	"github.com/dprince-03/techshop/backend/internal/platform/httpx"
	"github.com/dprince-03/techshop/backend/internal/platform/jobs"
	"github.com/dprince-03/techshop/backend/internal/platform/kit"
	"github.com/dprince-03/techshop/backend/internal/platform/outbox"
	"github.com/dprince-03/techshop/backend/internal/platform/uow"
	"github.com/dprince-03/techshop/backend/internal/store"
	"github.com/dprince-03/techshop/backend/pkg/validate"
)

// maxPhotos caps the photos on one listing.
const maxPhotos = 20

// Service is the cars module.
type Service struct {
	d      *kit.Deps
	notify *notify.Service
}

// New builds the module.
func New(d *kit.Deps, n *notify.Service) *Service { return &Service{d: d, notify: n} }

// Name implements kit.Module.
func (s *Service) Name() string { return "cars" }

// Jobs implements kit.Module.
func (s *Service) Jobs(*jobs.Registry) {}

// Events implements kit.Module.
func (s *Service) Events(*outbox.Relay) {}

// RequiredDocuments are the papers a car needs, verified, before it can be published:
// proof of ownership always; customs papers for imported cars (brand new and foreign used),
// so the duty is known to be paid; the vehicle licence and roadworthiness certificate for
// Nigerian-used cars, which are already registered here.
func RequiredDocuments(condition string) []string {
	switch condition {
	case "nigerian_used":
		return []string{"proof_of_ownership", "roadworthiness", "vehicle_licence"}
	default:
		return []string{"customs_papers", "proof_of_ownership"}
	}
}

// InspectionAreas are the parts of the car every inspection covers, in report order.
var InspectionAreas = []string{"engine", "gearbox", "brakes", "suspension", "steering", "body", "electricals",
	"air_conditioning", "interior", "tyres", "documents_vin"}

// ---- Staff: listings

// CarInput is a car's facts and price as staff enter them.
type CarInput struct {
	SellerID     uuid.UUID `json:"sellerId,omitempty" doc:"Who is selling (create only; TechShop or a marketplace seller)"`
	Make         string    `json:"make" minLength:"1" maxLength:"40"`
	Model        string    `json:"model" minLength:"1" maxLength:"60"`
	Year         int16     `json:"year" minimum:"1950" maximum:"2100"`
	Trim         string    `json:"trim,omitempty" maxLength:"60"`
	BodyType     string    `json:"bodyType,omitempty" enum:"sedan,suv,hatchback,pickup,van,coupe,wagon,bus,"`
	Transmission string    `json:"transmission" enum:"automatic,manual"`
	FuelType     string    `json:"fuelType,omitempty" enum:"petrol,diesel,hybrid,electric,cng,"`
	MileageKm    int32     `json:"mileageKm" minimum:"0" maximum:"2000000"`
	Condition    string    `json:"condition" enum:"brand_new,foreign_used,nigerian_used"`
	VIN          string    `json:"vin,omitempty" maxLength:"17"`
	Colour       string    `json:"colour,omitempty" maxLength:"30"`
	StateCode    string    `json:"stateCode" minLength:"2" maxLength:"2"`
	City         string    `json:"city" minLength:"1" maxLength:"60"`
	PriceKobo    int64     `json:"priceKobo" minimum:"1"`
	Description  string    `json:"description,omitempty" maxLength:"4000"`
}

// CarRow is a car in the staff list.
type CarRow struct {
	ID           uuid.UUID `json:"id"`
	Reference    string    `json:"reference"`
	Slug         string    `json:"slug"`
	Title        string    `json:"title"`
	Condition    string    `json:"condition"`
	PriceKobo    int64     `json:"priceKobo"`
	Status       string    `json:"status"`
	Location     string    `json:"location"`
	SellerName   string    `json:"sellerName"`
	Photos       int32     `json:"photos"`
	OpenViewings int32     `json:"openViewings"`
	CreatedAt    string    `json:"createdAt"`
}

// CarPhoto is one photo of a car.
type CarPhoto struct {
	ID     uuid.UUID `json:"id"`
	FileID uuid.UUID `json:"fileId"`
	Alt    string    `json:"alt"`
	URL    string    `json:"url"`
	Ready  bool      `json:"ready"`
}

// CarDocument is one ownership or import paper (staff only; the file is private).
type CarDocument struct {
	ID             uuid.UUID `json:"id"`
	Kind           string    `json:"kind"`
	FileID         uuid.UUID `json:"fileId"`
	Name           string    `json:"name,omitempty"`
	Verified       bool      `json:"verified"`
	VerifiedByName string    `json:"verifiedByName,omitempty"`
	UploadedAt     string    `json:"uploadedAt"`
}

// InspectionItem is the result for one area of the car.
type InspectionItem struct {
	Area   string `json:"area" enum:"engine,gearbox,brakes,suspension,steering,body,electricals,air_conditioning,interior,tyres,documents_vin"`
	Result string `json:"result" enum:"ok,attention,fail"`
	Note   string `json:"note,omitempty" maxLength:"300"`
}

// CarInspection is the latest inspection report.
type CarInspection struct {
	Status        string           `json:"status" doc:"passed, passed_with_notes or failed (from the items)"`
	Items         []InspectionItem `json:"items"`
	InspectedAt   string           `json:"inspectedAt"`
	InspectorName string           `json:"inspectorName,omitempty"`
}

// StaffCar is a car with everything staff need to finish and publish it.
type StaffCar struct {
	CarInput
	ID                uuid.UUID      `json:"id"`
	Reference         string         `json:"reference"`
	Slug              string         `json:"slug"`
	Status            string         `json:"status"`
	SellerName        string         `json:"sellerName"`
	ListedByName      string         `json:"listedByName,omitempty"`
	PublishedAt       string         `json:"publishedAt,omitempty"`
	SoldAt            string         `json:"soldAt,omitempty"`
	Photos            []CarPhoto     `json:"photos"`
	Documents         []CarDocument  `json:"documents"`
	RequiredDocuments []string       `json:"requiredDocuments"`
	Inspection        *CarInspection `json:"inspection,omitempty"`
	Blockers          []string       `json:"blockers" doc:"What stops publishing; empty when it can go live"`
}

// CarSeller is someone a car can be listed for.
type CarSeller struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
	Type string    `json:"type"`
}

// Sellers lists who a car can be listed for.
func (s *Service) Sellers(ctx context.Context) ([]CarSeller, error) {
	rows, err := s.d.Q.CarsSellers(ctx)
	out := make([]CarSeller, len(rows))
	for i, r := range rows {
		out[i] = CarSeller{ID: r.ID, Name: r.DisplayName, Type: r.Type}
	}
	return out, err
}

// List is the staff list of cars.
func (s *Service) List(ctx context.Context, status, q string) ([]CarRow, error) {
	rows, err := s.d.Q.CarsStaffList(ctx, store.CarsStaffListParams{Status: opt(status), Q: opt(strings.TrimSpace(q))})
	out := make([]CarRow, len(rows))
	for i, r := range rows {
		out[i] = CarRow{ID: r.ID, Reference: r.Reference, Slug: r.Slug, Title: title(r.Year, r.Make, r.Model), Condition: r.Condition,
			PriceKobo: r.PriceKobo, Status: r.Status, Location: r.City + ", " + r.StateCode, SellerName: r.SellerName,
			Photos: r.Photos, OpenViewings: r.OpenViewings, CreatedAt: r.CreatedAt.Format(timeFmt)}
	}
	return out, err
}

// Create lists a new car as a draft.
func (s *Service) Create(ctx context.Context, in CarInput) (StaffCar, error) {
	if err := checkInput(&in); err != nil {
		return StaffCar{}, err
	}
	if ok, err := s.d.Q.CarsSellerActive(ctx, in.SellerID); err != nil || !ok {
		return StaffCar{}, httpx.Invalid("invalid_seller", "Choose TechShop or an active seller.")
	}
	p := httpx.MustPrincipal(ctx)
	var id uuid.UUID
	err := s.d.Runner.Run(ctx, func(tx *uow.Tx) error {
		slug, err := s.newSlug(ctx, tx, in)
		if err != nil {
			return err
		}
		c, err := tx.Q.CarsCreate(ctx, store.CarsCreateParams{Slug: slug, SellerID: in.SellerID, Make: in.Make, Model: in.Model,
			Year: in.Year, Trim: opt(in.Trim), BodyType: opt(in.BodyType), Transmission: in.Transmission, FuelType: opt(in.FuelType),
			MileageKm: in.MileageKm, Condition: in.Condition, Vin: opt(in.VIN), Colour: opt(in.Colour), StateCode: in.StateCode,
			City: in.City, PriceKobo: in.PriceKobo, Description: opt(in.Description), ListedBy: &p.UserID})
		if err != nil {
			return vinTaken(err)
		}
		id = c.ID
		return tx.Audit("car.listed", "car_listing", c.ID.String(), map[string]any{"reference": c.Reference, "priceKobo": c.PriceKobo})
	})
	if err != nil {
		return StaffCar{}, err
	}
	return s.Get(ctx, id)
}

// Update changes a car's facts and price (not once sold). A price change is audited.
func (s *Service) Update(ctx context.Context, id uuid.UUID, in CarInput) (StaffCar, error) {
	if err := checkInput(&in); err != nil {
		return StaffCar{}, err
	}
	err := s.d.Runner.Run(ctx, func(tx *uow.Tx) error {
		old, err := tx.Q.CarsForUpdate(ctx, id)
		if err != nil {
			return httpx.NotFound("Car")
		}
		if old.Status == "sold" {
			return httpx.Conflict("car_sold", "A sold car can't be changed.")
		}
		if in.Condition != old.Condition && (old.Status == "active" || old.Status == "reserved") {
			return httpx.Conflict("condition_locked", "Withdraw the car before changing its condition: it changes the papers it needs.")
		}
		if _, err := tx.Q.CarsUpdate(ctx, store.CarsUpdateParams{ID: id, Make: in.Make, Model: in.Model, Year: in.Year, Trim: opt(in.Trim),
			BodyType: opt(in.BodyType), Transmission: in.Transmission, FuelType: opt(in.FuelType), MileageKm: in.MileageKm,
			Condition: in.Condition, Vin: opt(in.VIN), Colour: opt(in.Colour), StateCode: in.StateCode, City: in.City,
			PriceKobo: in.PriceKobo, Description: opt(in.Description)}); err != nil {
			return vinTaken(err)
		}
		changes := map[string]any{}
		if old.PriceKobo != in.PriceKobo {
			changes["priceKobo"] = map[string]int64{"from": old.PriceKobo, "to": in.PriceKobo}
		}
		return tx.Audit("car.updated", "car_listing", id.String(), changes)
	})
	if err != nil {
		return StaffCar{}, err
	}
	return s.Get(ctx, id)
}

// Get is one car with photos, papers, inspection and what still blocks publishing.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (StaffCar, error) {
	c, err := s.d.Q.CarsStaffGet(ctx, id)
	if err != nil {
		return StaffCar{}, httpx.NotFound("Car")
	}
	out := StaffCar{ID: c.ID, Reference: c.Reference, Slug: c.Slug, Status: c.Status, SellerName: c.SellerName, ListedByName: c.ListedByName,
		CarInput: CarInput{SellerID: c.SellerID, Make: c.Make, Model: c.Model, Year: c.Year, Trim: deref(c.Trim), BodyType: deref(c.BodyType),
			Transmission: c.Transmission, FuelType: deref(c.FuelType), MileageKm: c.MileageKm, Condition: c.Condition, VIN: deref(c.Vin),
			Colour: deref(c.Colour), StateCode: c.StateCode, City: c.City, PriceKobo: c.PriceKobo, Description: deref(c.Description)},
		RequiredDocuments: RequiredDocuments(c.Condition)}
	if c.PublishedAt != nil {
		out.PublishedAt = c.PublishedAt.Format(timeFmt)
	}
	if c.SoldAt != nil {
		out.SoldAt = c.SoldAt.Format(timeFmt)
	}
	if out.Photos, err = s.photos(ctx, id); err != nil {
		return out, err
	}
	docs, err := s.d.Q.CarsDocuments(ctx, id)
	if err != nil {
		return out, err
	}
	out.Documents = make([]CarDocument, len(docs))
	for i, d := range docs {
		out.Documents[i] = CarDocument{ID: d.ID, Kind: d.Kind, FileID: d.FileID, Name: deref(d.OriginalName), Verified: d.VerifiedAt != nil,
			VerifiedByName: d.VerifiedByName, UploadedAt: d.CreatedAt.Format(timeFmt)}
	}
	if out.Inspection, err = s.inspection(ctx, id); err != nil {
		return out, err
	}
	out.Blockers = blockers(out)
	return out, nil
}

// blockers says what stops a car from being published.
func blockers(c StaffCar) []string {
	out := []string{}
	ready := 0
	for _, p := range c.Photos {
		if p.Ready {
			ready++
		}
	}
	if ready == 0 {
		out = append(out, "Add at least one photo.")
	}
	verified := map[string]bool{}
	for _, d := range c.Documents {
		if d.Verified {
			verified[d.Kind] = true
		}
	}
	for _, k := range c.RequiredDocuments {
		if !verified[k] {
			out = append(out, "Upload and verify the "+docLabel[k]+".")
		}
	}
	switch {
	case c.Inspection == nil:
		out = append(out, "Record an inspection.")
	case c.Inspection.Status == "failed":
		out = append(out, "The last inspection failed. Record a new one after the repairs.")
	}
	return out
}

var docLabel = map[string]string{"customs_papers": "customs papers", "proof_of_ownership": "proof of ownership",
	"vehicle_licence": "vehicle licence", "roadworthiness": "roadworthiness certificate", "insurance": "insurance certificate"}

// statusMoves are the allowed status changes: action -> from statuses, to status.
var statusMoves = map[string]struct {
	from []string
	to   string
}{
	"publish":  {[]string{"draft", "in_review", "withdrawn"}, "active"},
	"reserve":  {[]string{"active"}, "reserved"},
	"release":  {[]string{"reserved"}, "active"},
	"sell":     {[]string{"active", "reserved"}, "sold"},
	"withdraw": {[]string{"draft", "in_review", "active", "reserved"}, "withdrawn"},
}

// SetStatus publishes, reserves, releases, sells or withdraws a car. Publishing needs a photo,
// the verified papers and a passed inspection. Selling or withdrawing cancels open viewings and
// texts the customers.
func (s *Service) SetStatus(ctx context.Context, id uuid.UUID, action, note string) (StaffCar, error) {
	mv, ok := statusMoves[action]
	if !ok {
		return StaffCar{}, httpx.Invalid("invalid_action", "Unknown action.")
	}
	if action == "publish" {
		c, err := s.Get(ctx, id)
		if err != nil {
			return c, err
		}
		if len(c.Blockers) > 0 {
			return c, httpx.Conflict("not_ready", "Not ready to publish: "+strings.Join(c.Blockers, " "))
		}
	}
	p := httpx.MustPrincipal(ctx)
	err := s.d.Runner.Run(ctx, func(tx *uow.Tx) error {
		c, err := tx.Q.CarsForUpdate(ctx, id)
		if err != nil {
			return httpx.NotFound("Car")
		}
		if !contains(mv.from, c.Status) {
			return httpx.Conflict("invalid_status", fmt.Sprintf("A %s car can't be changed that way.", strings.ReplaceAll(c.Status, "_", " ")))
		}
		if _, err := tx.Q.CarsSetStatus(ctx, store.CarsSetStatusParams{ID: id, Status: mv.to}); err != nil {
			return err
		}
		if mv.to == "sold" || mv.to == "withdrawn" {
			if err := s.cancelViewings(ctx, tx, id, p.UserID, title(c.Year, c.Make, c.Model)); err != nil {
				return err
			}
		}
		return tx.Audit("car."+action, "car_listing", id.String(), map[string]any{"from": c.Status, "to": mv.to, "note": note})
	})
	if err != nil {
		return StaffCar{}, err
	}
	return s.Get(ctx, id)
}

// cancelViewings cancels the car's open viewings and tells each customer.
func (s *Service) cancelViewings(ctx context.Context, tx *uow.Tx, carID, by uuid.UUID, car string) error {
	for _, st := range []string{"requested", "confirmed"} {
		rows, err := tx.Q.CarsViewings(ctx, store.CarsViewingsParams{Status: &st, CarID: &carID})
		if err != nil {
			return err
		}
		for _, b := range rows {
			note := "The car is no longer available."
			if _, err := tx.Q.CarsSetViewing(ctx, store.CarsSetViewingParams{ID: b.ID, Status: "cancelled", HandledBy: &by, StaffNote: &note}); err != nil {
				return err
			}
			if err := s.notify.Send(ctx, tx, notify.Msg{To: b.Phone, Channel: "sms", Category: notify.CatOrders, Template: "car_viewing_cancelled",
				Data: map[string]any{"ref": b.Reference, "car": car}, Key: "viewing:" + b.Reference + ":cancelled:sms"}); err != nil {
				return err
			}
		}
	}
	return nil
}

// ---- Staff: photos, papers, inspections

// AddPhoto attaches an uploaded car_image file.
func (s *Service) AddPhoto(ctx context.Context, id, fileID uuid.UUID, alt string) (StaffCar, error) {
	alt = strings.TrimSpace(alt)
	err := s.d.Runner.Run(ctx, func(tx *uow.Tx) error {
		c, err := tx.Q.CarsForUpdate(ctx, id)
		if err != nil {
			return httpx.NotFound("Car")
		}
		if c.Status == "sold" {
			return httpx.Conflict("car_sold", "A sold car can't be changed.")
		}
		if err := s.readyFile(ctx, fileID, "car_image"); err != nil {
			return err
		}
		imgs, err := tx.Q.CarsImages(ctx, id)
		if err != nil {
			return err
		}
		if len(imgs) >= maxPhotos {
			return httpx.Conflict("too_many_photos", fmt.Sprintf("A car can have at most %d photos.", maxPhotos))
		}
		if alt == "" {
			alt = title(c.Year, c.Make, c.Model)
		}
		if _, err := tx.Q.CarsAddImage(ctx, store.CarsAddImageParams{CarListingID: id, FileID: fileID, Alt: alt}); err != nil {
			if httpx.IsUnique(err, "car_images_one_file") {
				return httpx.Conflict("photo_exists", "That photo is already on the car.")
			}
			return err
		}
		return nil
	})
	if err != nil {
		return StaffCar{}, err
	}
	return s.Get(ctx, id)
}

// RemovePhoto takes a photo off; a live car keeps at least one.
func (s *Service) RemovePhoto(ctx context.Context, id, photoID uuid.UUID) (StaffCar, error) {
	err := s.d.Runner.Run(ctx, func(tx *uow.Tx) error {
		c, err := tx.Q.CarsForUpdate(ctx, id)
		if err != nil {
			return httpx.NotFound("Car")
		}
		imgs, err := tx.Q.CarsImages(ctx, id)
		if err != nil {
			return err
		}
		if (c.Status == "active" || c.Status == "reserved") && len(imgs) <= 1 {
			return httpx.Conflict("last_photo", "A live car needs at least one photo. Add another first.")
		}
		n, err := tx.Q.CarsRemoveImage(ctx, store.CarsRemoveImageParams{ID: photoID, CarListingID: id})
		if err == nil && n == 0 {
			return httpx.NotFound("Photo")
		}
		return err
	})
	if err != nil {
		return StaffCar{}, err
	}
	return s.Get(ctx, id)
}

// AddDocument attaches an uploaded car_document file as one kind of paper.
func (s *Service) AddDocument(ctx context.Context, id uuid.UUID, kind string, fileID uuid.UUID) (StaffCar, error) {
	if _, ok := docLabel[kind]; !ok {
		return StaffCar{}, httpx.Invalid("invalid_kind", "Choose the kind of document.")
	}
	p := httpx.MustPrincipal(ctx)
	err := s.d.Runner.Run(ctx, func(tx *uow.Tx) error {
		c, err := tx.Q.CarsForUpdate(ctx, id)
		if err != nil {
			return httpx.NotFound("Car")
		}
		if c.Status == "sold" {
			return httpx.Conflict("car_sold", "A sold car can't be changed.")
		}
		if err := s.readyFile(ctx, fileID, "car_document"); err != nil {
			return err
		}
		if _, err := tx.Q.CarsAddDocument(ctx, store.CarsAddDocumentParams{CarListingID: id, Kind: kind, FileID: fileID, UploadedBy: &p.UserID}); err != nil {
			if httpx.IsUnique(err, "car_documents_one_per_kind") {
				return httpx.Conflict("document_exists", "The car already has the "+docLabel[kind]+". Remove it first if it isn't verified yet.")
			}
			return err
		}
		return tx.Audit("car.document_added", "car_listing", id.String(), map[string]any{"kind": kind})
	})
	if err != nil {
		return StaffCar{}, err
	}
	return s.Get(ctx, id)
}

// VerifyDocument records that someone other than the uploader checked the paper against the
// car and the official records (FRSC ownership check, customs VIN check).
func (s *Service) VerifyDocument(ctx context.Context, id, docID uuid.UUID) (StaffCar, error) {
	p := httpx.MustPrincipal(ctx)
	err := s.d.Runner.Run(ctx, func(tx *uow.Tx) error {
		d, err := tx.Q.CarsDocumentForUpdate(ctx, store.CarsDocumentForUpdateParams{ID: docID, CarListingID: id})
		if err != nil {
			return httpx.NotFound("Document")
		}
		if d.VerifiedAt != nil {
			return httpx.Conflict("already_verified", "That document is already verified.")
		}
		if d.UploadedBy != nil && *d.UploadedBy == p.UserID {
			return httpx.E(403, "separation_of_duties", "Someone other than the person who uploaded a document must verify it.")
		}
		if _, err := tx.Q.CarsVerifyDocument(ctx, store.CarsVerifyDocumentParams{ID: docID, VerifiedBy: &p.UserID}); err != nil {
			return err
		}
		return tx.Audit("car.document_verified", "car_listing", id.String(), map[string]any{"kind": d.Kind})
	})
	if err != nil {
		return StaffCar{}, err
	}
	return s.Get(ctx, id)
}

// RemoveDocument takes off a paper that isn't verified yet (a wrong upload).
func (s *Service) RemoveDocument(ctx context.Context, id, docID uuid.UUID) (StaffCar, error) {
	err := s.d.Runner.Run(ctx, func(tx *uow.Tx) error {
		n, err := tx.Q.CarsRemoveDocument(ctx, store.CarsRemoveDocumentParams{ID: docID, CarListingID: id})
		if err == nil && n == 0 {
			return httpx.Conflict("cannot_remove", "Only a document that isn't verified yet can be removed.")
		}
		if err != nil {
			return err
		}
		return tx.Audit("car.document_removed", "car_listing", id.String(), nil)
	})
	if err != nil {
		return StaffCar{}, err
	}
	return s.Get(ctx, id)
}

// Inspect records an inspection covering every area. The result follows from the items: any
// fail fails it; any attention passes it with notes. A failed inspection takes a live car off sale.
func (s *Service) Inspect(ctx context.Context, id uuid.UUID, items []InspectionItem) (StaffCar, error) {
	seen := map[string]InspectionItem{}
	for _, it := range items {
		it.Note = strings.TrimSpace(it.Note)
		if it.Result != "ok" && it.Note == "" {
			return StaffCar{}, httpx.Invalid("note_required", "Say what needs attention for "+strings.ReplaceAll(it.Area, "_", " ")+".")
		}
		seen[it.Area] = it
	}
	ordered := make([]InspectionItem, 0, len(InspectionAreas))
	status := "passed"
	for _, a := range InspectionAreas {
		it, ok := seen[a]
		if !ok {
			return StaffCar{}, httpx.Invalid("area_missing", "Check every area. Missing: "+strings.ReplaceAll(a, "_", " ")+".")
		}
		switch {
		case it.Result == "fail":
			status = "failed"
		case it.Result == "attention" && status == "passed":
			status = "passed_with_notes"
		}
		ordered = append(ordered, it)
	}
	b, _ := json.Marshal(ordered)
	p := httpx.MustPrincipal(ctx)
	err := s.d.Runner.Run(ctx, func(tx *uow.Tx) error {
		c, err := tx.Q.CarsForUpdate(ctx, id)
		if err != nil {
			return httpx.NotFound("Car")
		}
		if c.Status == "sold" {
			return httpx.Conflict("car_sold", "A sold car can't be changed.")
		}
		if _, err := tx.Q.CarsAddInspection(ctx, store.CarsAddInspectionParams{CarListingID: id, InspectorID: &p.UserID, Status: status, Checklist: b}); err != nil {
			return err
		}
		if status == "failed" && (c.Status == "active" || c.Status == "reserved") {
			if _, err := tx.Q.CarsSetStatus(ctx, store.CarsSetStatusParams{ID: id, Status: "withdrawn"}); err != nil {
				return err
			}
			if err := s.cancelViewings(ctx, tx, id, p.UserID, title(c.Year, c.Make, c.Model)); err != nil {
				return err
			}
		}
		return tx.Audit("car.inspected", "car_listing", id.String(), map[string]any{"status": status})
	})
	if err != nil {
		return StaffCar{}, err
	}
	return s.Get(ctx, id)
}

// ---- helpers

const timeFmt = "2006-01-02T15:04:05Z07:00"

var slugBad = regexp.MustCompile(`[^a-z0-9]+`)

// newSlug builds "make-model-year-xxxx"; the suffix keeps two identical cars apart.
func (s *Service) newSlug(ctx context.Context, tx *uow.Tx, in CarInput) (string, error) {
	base := strings.Trim(slugBad.ReplaceAllString(strings.ToLower(fmt.Sprintf("%s %s %d", in.Make, in.Model, in.Year)), "-"), "-")
	for range 5 {
		b := make([]byte, 2)
		_, _ = rand.Read(b)
		slug := base + "-" + hex.EncodeToString(b)
		taken, err := tx.Q.CarsSlugTaken(ctx, slug)
		if err != nil {
			return "", err
		}
		if !taken {
			return slug, nil
		}
	}
	return "", errors.New("cars: no free slug")
}

func checkInput(in *CarInput) error {
	in.Make, in.Model, in.City = strings.TrimSpace(in.Make), strings.TrimSpace(in.Model), strings.TrimSpace(in.City)
	in.VIN = strings.ToUpper(strings.TrimSpace(in.VIN))
	in.StateCode = strings.ToUpper(in.StateCode)
	if in.Make == "" || in.Model == "" || in.City == "" {
		return httpx.Invalid("missing_fields", "Give the make, model and city.")
	}
	if in.VIN != "" && !validate.VIN(in.VIN) {
		return httpx.Invalid("invalid_vin", "A VIN has 17 letters and numbers (no I, O or Q).")
	}
	if !validate.StateCode(in.StateCode) {
		return httpx.Invalid("invalid_state", "Choose a Nigerian state.")
	}
	if in.Condition == "brand_new" && in.MileageKm >= 500 {
		return httpx.Invalid("invalid_mileage", "A brand-new car has under 500 km.")
	}
	return nil
}

func vinTaken(err error) error {
	if httpx.IsUnique(err, "car_listings_vin_key") {
		return httpx.Conflict("vin_exists", "Another listing already has that VIN.")
	}
	return err
}

// readyFile checks a finished upload of the right purpose.
func (s *Service) readyFile(ctx context.Context, id uuid.UUID, purpose string) error {
	f, err := s.d.Q.PlatformGetFile(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && f.Purpose != purpose) {
		return httpx.Invalid("invalid_file", "Upload the file again.")
	}
	if err != nil {
		return err
	}
	if f.Status != "ready" {
		return httpx.Invalid("upload_unfinished", "The upload hasn't finished. Try again.")
	}
	return nil
}

func (s *Service) photos(ctx context.Context, id uuid.UUID) ([]CarPhoto, error) {
	rows, err := s.d.Q.CarsImages(ctx, id)
	out := make([]CarPhoto, len(rows))
	for i, r := range rows {
		out[i] = CarPhoto{ID: r.ID, FileID: r.FileID, Alt: r.Alt, URL: s.d.Storage.PublicURL(r.StorageKey), Ready: r.FileStatus == "ready"}
	}
	return out, err
}

func (s *Service) inspection(ctx context.Context, id uuid.UUID) (*CarInspection, error) {
	r, err := s.d.Q.CarsLatestInspection(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := &CarInspection{Status: r.Status, InspectorName: r.InspectorName, Items: []InspectionItem{}}
	if r.InspectedAt != nil {
		out.InspectedAt = r.InspectedAt.Format(timeFmt)
	}
	_ = json.Unmarshal(r.Checklist, &out.Items)
	return out, nil
}

func title(year int16, make, model string) string { return fmt.Sprintf("%d %s %s", year, make, model) }

func opt(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func contains(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}
