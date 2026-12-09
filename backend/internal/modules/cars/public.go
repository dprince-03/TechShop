package cars

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/dprince-03/techshop/backend/internal/modules/notify"
	"github.com/dprince-03/techshop/backend/internal/platform/httpx"
	"github.com/dprince-03/techshop/backend/internal/platform/ratelimit"
	"github.com/dprince-03/techshop/backend/internal/platform/uow"
	"github.com/dprince-03/techshop/backend/internal/store"
	"github.com/dprince-03/techshop/backend/pkg/validate"
)

var (
	formsPerIP   = ratelimit.Rule{Name: "car_form_ip", Max: 10, Window: time.Hour}
	formsPerUser = ratelimit.Rule{Name: "car_form_phone", Max: 5, Window: 24 * time.Hour}
)

// lagos is where dates are judged ("today" is a Lagos day).
var lagos = time.FixedZone("WAT", 3600)

// maxViewingDays is how far ahead a viewing can be asked for.
const maxViewingDays = 30

// ---- Public: browse

// PublicCarCard is a car in the public list.
type PublicCarCard struct {
	Slug         string `json:"slug"`
	Title        string `json:"title"`
	Make         string `json:"make"`
	Model        string `json:"model"`
	Year         int16  `json:"year"`
	BodyType     string `json:"bodyType,omitempty"`
	Transmission string `json:"transmission"`
	FuelType     string `json:"fuelType,omitempty"`
	MileageKm    int32  `json:"mileageKm"`
	Condition    string `json:"condition"`
	Location     string `json:"location"`
	StateCode    string `json:"stateCode"`
	PriceKobo    int64  `json:"priceKobo"`
	Status       string `json:"status" doc:"active, or reserved (a buyer is finishing the purchase)"`
	SellerName   string `json:"sellerName"`
	SellerType   string `json:"sellerType"`
	CoverURL     string `json:"coverUrl,omitempty"`
	Inspected    bool   `json:"inspected"`
}

// CarFilter narrows the public list.
type CarFilter struct {
	Make         string `query:"make" maxLength:"40"`
	Condition    string `query:"condition" enum:"brand_new,foreign_used,nigerian_used,"`
	StateCode    string `query:"state" maxLength:"2"`
	BodyType     string `query:"bodyType" enum:"sedan,suv,hatchback,pickup,van,coupe,wagon,bus,"`
	Transmission string `query:"transmission" enum:"automatic,manual,"`
	MinPriceKobo int64  `query:"minPrice" minimum:"0"`
	MaxPriceKobo int64  `query:"maxPrice" minimum:"0"`
	Sort         string `query:"sort" enum:"newest,price_asc,price_desc,year_desc,mileage_asc,"`
	Page         int32  `query:"page" minimum:"0" maximum:"500"`
}

// CarPage is one page of public cars.
type CarPage struct {
	Items    []PublicCarCard `json:"items"`
	Total    int32           `json:"total"`
	Page     int32           `json:"page"`
	PageSize int32           `json:"pageSize"`
	Makes    []MakeCount     `json:"makes"`
}

// MakeCount is a make with how many cars are listed.
type MakeCount struct {
	Make string `json:"make"`
	Cars int32  `json:"cars"`
}

const pageSize = 24

// Browse lists the cars for sale.
func (s *Service) Browse(ctx context.Context, f CarFilter) (CarPage, error) {
	page := max(f.Page, 1)
	p := store.CarsPublicListParams{Make: opt(strings.TrimSpace(f.Make)), Condition: opt(f.Condition), StateCode: opt(strings.ToUpper(f.StateCode)),
		BodyType: opt(f.BodyType), Transmission: opt(f.Transmission), Sort: f.Sort, Lim: pageSize, Off: (page - 1) * pageSize}
	if f.MinPriceKobo > 0 {
		p.MinPrice = &f.MinPriceKobo
	}
	if f.MaxPriceKobo > 0 {
		p.MaxPrice = &f.MaxPriceKobo
	}
	rows, err := s.d.Q.CarsPublicList(ctx, p)
	if err != nil {
		return CarPage{}, err
	}
	out := CarPage{Items: make([]PublicCarCard, len(rows)), Page: page, PageSize: pageSize}
	for i, r := range rows {
		out.Total = r.Total
		out.Items[i] = PublicCarCard{Slug: r.Slug, Title: title(r.Year, r.Make, r.Model), Make: r.Make, Model: r.Model, Year: r.Year,
			BodyType: deref(r.BodyType), Transmission: r.Transmission, FuelType: deref(r.FuelType), MileageKm: r.MileageKm, Condition: r.Condition,
			Location: r.City + ", " + stateName(r.StateCode), StateCode: r.StateCode, PriceKobo: r.PriceKobo, Status: r.Status, SellerName: r.SellerName,
			SellerType: r.SellerType, CoverURL: s.coverURL(r.CoverKey), Inspected: r.Inspected}
	}
	makes, err := s.d.Q.CarsPublicMakes(ctx)
	out.Makes = make([]MakeCount, len(makes))
	for i, m := range makes {
		out.Makes[i] = MakeCount{Make: m.Make, Cars: m.Cars}
	}
	return out, err
}

// PublicCar is a car's page.
type PublicCar struct {
	PublicCarCard
	Reference         string          `json:"reference"`
	Trim              string          `json:"trim,omitempty"`
	VIN               string          `json:"vin,omitempty"`
	Colour            string          `json:"colour,omitempty"`
	Description       string          `json:"description,omitempty"`
	Photos            []PublicPhoto   `json:"photos"`
	VerifiedDocuments []string        `json:"verifiedDocuments" doc:"Kinds of paper TechShop has checked (the files stay private)"`
	Inspection        *CarInspection  `json:"inspection,omitempty"`
	Similar           []PublicCarCard `json:"similar"`
}

// PublicPhoto is a photo on the public page.
type PublicPhoto struct {
	Alt string `json:"alt"`
	URL string `json:"url"`
}

// Car is one public car page (sold cars stay visible, marked sold).
func (s *Service) Car(ctx context.Context, slug string) (PublicCar, error) {
	c, err := s.d.Q.CarsPublicBySlug(ctx, slug)
	if err != nil {
		return PublicCar{}, httpx.NotFound("Car")
	}
	out := PublicCar{Reference: c.Reference, Trim: deref(c.Trim), VIN: deref(c.Vin), Colour: deref(c.Colour), Description: deref(c.Description),
		PublicCarCard: PublicCarCard{Slug: c.Slug, Title: title(c.Year, c.Make, c.Model), Make: c.Make, Model: c.Model, Year: c.Year,
			BodyType: deref(c.BodyType), Transmission: c.Transmission, FuelType: deref(c.FuelType), MileageKm: c.MileageKm, Condition: c.Condition,
			Location: c.City + ", " + stateName(c.StateCode), StateCode: c.StateCode, PriceKobo: c.PriceKobo, Status: c.Status,
			SellerName: c.SellerName, SellerType: c.SellerType}}
	photos, err := s.photos(ctx, c.ID)
	if err != nil {
		return out, err
	}
	out.Photos = []PublicPhoto{}
	for _, p := range photos {
		if p.Ready {
			out.Photos = append(out.Photos, PublicPhoto{Alt: p.Alt, URL: p.URL})
		}
	}
	if len(out.Photos) > 0 {
		out.CoverURL = out.Photos[0].URL
	}
	if out.VerifiedDocuments, err = s.d.Q.CarsVerifiedDocumentKinds(ctx, c.ID); err != nil {
		return out, err
	}
	if out.Inspection, err = s.inspection(ctx, c.ID); err != nil {
		return out, err
	}
	if out.Inspection != nil {
		out.Inspection.InspectorName = "" // staff names stay internal
		out.Inspected = out.Inspection.Status != "failed"
	}
	sim, err := s.d.Q.CarsSimilar(ctx, store.CarsSimilarParams{ID: c.ID, BodyType: c.BodyType, Make: c.Make, Column4: int32(c.Year), Column5: c.PriceKobo})
	out.Similar = make([]PublicCarCard, len(sim))
	for i, r := range sim {
		out.Similar[i] = PublicCarCard{Slug: r.Slug, Title: title(r.Year, r.Make, r.Model), Make: r.Make, Model: r.Model, Year: r.Year,
			Transmission: r.Transmission, MileageKm: r.MileageKm, Condition: r.Condition, Location: r.City + ", " + stateName(r.StateCode),
			StateCode: r.StateCode, PriceKobo: r.PriceKobo, Status: r.Status, CoverURL: s.coverURL(r.CoverKey)}
	}
	return out, err
}

func (s *Service) coverURL(key string) string {
	if key == "" {
		return ""
	}
	return s.d.Storage.PublicURL(key)
}

// ---- Public: viewings and financing

// ViewingRequest asks to see a car.
type ViewingRequest struct {
	Name    string `json:"name" minLength:"1" maxLength:"80"`
	Phone   string `json:"phone" maxLength:"20"`
	Date    string `json:"date" doc:"YYYY-MM-DD, today to 30 days ahead (Lagos time)"`
	Slot    string `json:"slot" enum:"morning,afternoon,late_afternoon"`
	Notes   string `json:"notes,omitempty" maxLength:"500"`
	Website string `json:"website,omitempty" maxLength:"200" doc:"Leave empty (spam trap)"`
}

// ViewingReceipt confirms a viewing request.
type ViewingReceipt struct {
	Reference string `json:"reference,omitempty"`
	Date      string `json:"date"`
	Slot      string `json:"slot"`
}

// RequestViewing books a viewing request for a car on sale and texts the customer.
func (s *Service) RequestViewing(ctx context.Context, slug string, in ViewingRequest) (ViewingReceipt, error) {
	if strings.TrimSpace(in.Website) != "" {
		s.d.Logger.Info("car viewing honeypot tripped")
		return ViewingReceipt{Date: in.Date, Slot: in.Slot}, nil
	}
	name := strings.TrimSpace(in.Name)
	phone := validate.NormalisePhone(in.Phone)
	if name == "" {
		return ViewingReceipt{}, httpx.Invalid("name_required", "Enter your name so we know who to expect.")
	}
	if phone == "" {
		return ViewingReceipt{}, httpx.Invalid("invalid_phone", "Enter a Nigerian mobile number, for example 0803 123 4567.")
	}
	// Compare calendar days: the date is a Lagos day, stored as a plain date.
	day, err := time.Parse(time.DateOnly, in.Date)
	now := time.Now().In(lagos)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	if err != nil || day.Before(today) || day.After(today.AddDate(0, 0, maxViewingDays)) {
		return ViewingReceipt{}, httpx.Invalid("invalid_date", "Choose a day from today to 30 days ahead.")
	}
	if err := s.limit(ctx, phone); err != nil {
		return ViewingReceipt{}, err
	}
	var out ViewingReceipt
	err = s.d.Runner.Run(ctx, func(tx *uow.Tx) error {
		c, err := tx.Q.CarsPublicBySlug(ctx, slug)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound("Car")
		}
		if err != nil {
			return err
		}
		if c.Status != "active" {
			return httpx.Conflict("car_unavailable", "This car isn't taking viewings right now.")
		}
		if n, err := tx.Q.CarsOpenViewingsForPhone(ctx, store.CarsOpenViewingsForPhoneParams{CarListingID: c.ID, Phone: phone}); err != nil {
			return err
		} else if n > 0 {
			return httpx.Conflict("viewing_exists", "You already asked to see this car. We'll call you to confirm.")
		}
		b, err := tx.Q.CarsCreateViewing(ctx, store.CarsCreateViewingParams{CarListingID: c.ID, CustomerUserID: userID(ctx), Name: name, Phone: phone,
			PreferredDate: day, Slot: in.Slot, Notes: opt(strings.TrimSpace(in.Notes))})
		if err != nil {
			return err
		}
		out = ViewingReceipt{Reference: b.Reference, Date: in.Date, Slot: in.Slot}
		return s.notify.Send(ctx, tx, notify.Msg{To: phone, UserID: userID(ctx), Channel: "sms", Category: notify.CatOrders, Template: "car_viewing_requested",
			Data: map[string]any{"ref": b.Reference, "car": title(c.Year, c.Make, c.Model), "date": day.Format("Mon 2 Jan"), "slot": slotLabel[in.Slot]},
			Key:  "viewing:" + b.Reference + ":requested:sms"})
	})
	return out, err
}

// FinancingRequest asks about paying for a car over time.
type FinancingRequest struct {
	Name            string `json:"name" minLength:"1" maxLength:"80"`
	Phone           string `json:"phone" maxLength:"20"`
	Email           string `json:"email,omitempty" maxLength:"200" format:"email"`
	IncomeBand      string `json:"incomeBand,omitempty" enum:"under_250k,250k_500k,500k_1m,1m_3m,over_3m,"`
	DownPaymentKobo int64  `json:"downPaymentKobo,omitempty" minimum:"0"`
	ShareConsent    bool   `json:"shareConsent,omitempty" doc:"The customer agrees TechShop may pass these details to a finance partner"`
	Website         string `json:"website,omitempty" maxLength:"200" doc:"Leave empty (spam trap)"`
}

// FinancingReceipt confirms a financing enquiry.
type FinancingReceipt struct {
	Received bool `json:"received"`
}

// AskFinancing records a financing enquiry and texts the customer.
func (s *Service) AskFinancing(ctx context.Context, slug string, in FinancingRequest) (FinancingReceipt, error) {
	if strings.TrimSpace(in.Website) != "" {
		s.d.Logger.Info("car financing honeypot tripped")
		return FinancingReceipt{Received: true}, nil
	}
	name := strings.TrimSpace(in.Name)
	phone := validate.NormalisePhone(in.Phone)
	if name == "" || phone == "" {
		return FinancingReceipt{}, httpx.Invalid("invalid_contact", "Enter your name and a Nigerian mobile number.")
	}
	if err := s.limit(ctx, phone); err != nil {
		return FinancingReceipt{}, err
	}
	err := s.d.Runner.Run(ctx, func(tx *uow.Tx) error {
		c, err := tx.Q.CarsPublicBySlug(ctx, slug)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound("Car")
		}
		if err != nil {
			return err
		}
		if c.Status != "active" {
			return httpx.Conflict("car_unavailable", "This car isn't on sale right now.")
		}
		if in.DownPaymentKobo > c.PriceKobo {
			return httpx.Invalid("invalid_down_payment", "The down payment can't be more than the price.")
		}
		var down *int64
		if in.DownPaymentKobo > 0 {
			down = &in.DownPaymentKobo
		}
		e, err := tx.Q.CarsCreateFinancing(ctx, store.CarsCreateFinancingParams{CarListingID: c.ID, CustomerUserID: userID(ctx), Name: name, Phone: phone,
			Email: opt(strings.ToLower(strings.TrimSpace(in.Email))), MonthlyIncomeBand: opt(in.IncomeBand), DownPaymentKobo: down, ShareConsent: in.ShareConsent})
		if err != nil {
			return err
		}
		return s.notify.Send(ctx, tx, notify.Msg{To: phone, UserID: userID(ctx), Channel: "sms", Category: notify.CatOrders, Template: "car_financing_received",
			Data: map[string]any{"car": title(c.Year, c.Make, c.Model)}, Key: "financing:" + e.ID.String() + ":received:sms"})
	})
	return FinancingReceipt{Received: err == nil}, err
}

// limit caps the public forms per network address and per phone (SMS pumping and spam).
func (s *Service) limit(ctx context.Context, phone string) error {
	if ok, err := s.d.Limiter.Allow(ctx, formsPerIP, httpx.MetaFrom(ctx).IP); err == nil && !ok {
		return httpx.E(429, "rate_limited", "Too many requests from here. Try again in an hour.")
	}
	if ok, err := s.d.Limiter.Allow(ctx, formsPerUser, phone); err == nil && !ok {
		return httpx.E(429, "rate_limited", "We already have several requests from this number today. We'll call you soon.")
	}
	return nil
}

// ---- Staff: queues

// Viewing is a viewing request in the staff queue.
type Viewing struct {
	ID           uuid.UUID `json:"id"`
	Reference    string    `json:"reference"`
	Name         string    `json:"name"`
	Phone        string    `json:"phone"`
	Date         string    `json:"date"`
	Slot         string    `json:"slot"`
	Notes        string    `json:"notes,omitempty"`
	Status       string    `json:"status"`
	StaffNote    string    `json:"staffNote,omitempty"`
	CreatedAt    string    `json:"createdAt"`
	CarID        uuid.UUID `json:"carId"`
	CarReference string    `json:"carReference"`
	CarTitle     string    `json:"carTitle"`
	CarCity      string    `json:"carCity"`
}

// Viewings is the viewing queue (soonest day first).
func (s *Service) Viewings(ctx context.Context, status string, carID *uuid.UUID) ([]Viewing, error) {
	rows, err := s.d.Q.CarsViewings(ctx, store.CarsViewingsParams{Status: opt(status), CarID: carID})
	out := make([]Viewing, len(rows))
	for i, r := range rows {
		out[i] = Viewing{ID: r.ID, Reference: r.Reference, Name: r.Name, Phone: r.Phone, Date: r.PreferredDate.Format(time.DateOnly), Slot: r.Slot,
			Notes: deref(r.Notes), Status: r.Status, StaffNote: deref(r.StaffNote), CreatedAt: r.CreatedAt.Format(timeFmt), CarID: r.CarID,
			CarReference: r.CarReference, CarTitle: title(r.Year, r.Make, r.Model), CarCity: r.City}
	}
	return out, err
}

var viewingMoves = map[string][]string{
	"confirmed": {"requested"},
	"completed": {"confirmed"},
	"no_show":   {"confirmed"},
	"cancelled": {"requested", "confirmed"},
}

// UpdateViewing confirms, completes, marks a no-show or cancels a viewing. The customer gets a
// text when it is confirmed or cancelled.
func (s *Service) UpdateViewing(ctx context.Context, id uuid.UUID, status, note string) (Viewing, error) {
	from, ok := viewingMoves[status]
	if !ok {
		return Viewing{}, httpx.Invalid("invalid_status", "Unknown status.")
	}
	p := httpx.MustPrincipal(ctx)
	var carID uuid.UUID
	err := s.d.Runner.Run(ctx, func(tx *uow.Tx) error {
		b, err := tx.Q.CarsViewingForUpdate(ctx, id)
		if err != nil {
			return httpx.NotFound("Viewing")
		}
		if !contains(from, b.Status) {
			return httpx.Conflict("invalid_status", "A "+strings.ReplaceAll(b.Status, "_", " ")+" viewing can't be changed that way.")
		}
		carID = b.CarListingID
		if _, err := tx.Q.CarsSetViewing(ctx, store.CarsSetViewingParams{ID: id, Status: status, HandledBy: &p.UserID, StaffNote: opt(strings.TrimSpace(note))}); err != nil {
			return err
		}
		car := title(b.Year, b.Make, b.Model)
		switch status {
		case "confirmed":
			return s.notify.Send(ctx, tx, notify.Msg{To: b.Phone, Channel: "sms", Category: notify.CatOrders, Template: "car_viewing_confirmed",
				Data: map[string]any{"ref": b.Reference, "car": car, "date": b.PreferredDate.Format("Mon 2 Jan"), "slot": slotLabel[b.Slot]},
				Key:  "viewing:" + b.Reference + ":confirmed:sms"})
		case "cancelled":
			return s.notify.Send(ctx, tx, notify.Msg{To: b.Phone, Channel: "sms", Category: notify.CatOrders, Template: "car_viewing_cancelled",
				Data: map[string]any{"ref": b.Reference, "car": car}, Key: "viewing:" + b.Reference + ":cancelled:sms"})
		}
		return nil
	})
	if err != nil {
		return Viewing{}, err
	}
	rows, err := s.Viewings(ctx, "", &carID)
	for _, v := range rows {
		if v.ID == id {
			return v, err
		}
	}
	return Viewing{}, err
}

// Financing is a financing enquiry in the staff queue.
type Financing struct {
	ID              uuid.UUID `json:"id"`
	Name            string    `json:"name"`
	Phone           string    `json:"phone"`
	Email           string    `json:"email,omitempty"`
	IncomeBand      string    `json:"incomeBand,omitempty"`
	DownPaymentKobo *int64    `json:"downPaymentKobo,omitempty"`
	ShareConsent    bool      `json:"shareConsent"`
	Status          string    `json:"status"`
	StaffNote       string    `json:"staffNote,omitempty"`
	CreatedAt       string    `json:"createdAt"`
	CarID           uuid.UUID `json:"carId"`
	CarReference    string    `json:"carReference"`
	CarTitle        string    `json:"carTitle"`
	CarPriceKobo    int64     `json:"carPriceKobo"`
}

// FinancingQueue is the financing queue (oldest first).
func (s *Service) FinancingQueue(ctx context.Context, status string) ([]Financing, error) {
	rows, err := s.d.Q.CarsFinancing(ctx, opt(status))
	out := make([]Financing, len(rows))
	for i, r := range rows {
		out[i] = Financing{ID: r.ID, Name: r.Name, Phone: r.Phone, Email: deref(r.Email), IncomeBand: deref(r.MonthlyIncomeBand),
			DownPaymentKobo: r.DownPaymentKobo, ShareConsent: r.ShareConsent, Status: r.Status, StaffNote: deref(r.StaffNote),
			CreatedAt: r.CreatedAt.Format(timeFmt), CarID: r.CarID, CarReference: r.CarReference, CarTitle: title(r.Year, r.Make, r.Model), CarPriceKobo: r.PriceKobo}
	}
	return out, err
}

var financingMoves = map[string][]string{
	"contacted": {"new"},
	"referred":  {"contacted"},
	"closed":    {"new", "contacted", "referred"},
}

// UpdateFinancing moves an enquiry on. Referring it to a finance partner needs the customer's
// consent to share their details (NDPA).
func (s *Service) UpdateFinancing(ctx context.Context, id uuid.UUID, status, note string) (Financing, error) {
	from, ok := financingMoves[status]
	if !ok {
		return Financing{}, httpx.Invalid("invalid_status", "Unknown status.")
	}
	p := httpx.MustPrincipal(ctx)
	err := s.d.Runner.Run(ctx, func(tx *uow.Tx) error {
		e, err := tx.Q.CarsFinancingForUpdate(ctx, id)
		if err != nil {
			return httpx.NotFound("Enquiry")
		}
		if !contains(from, e.Status) {
			return httpx.Conflict("invalid_status", "A "+e.Status+" enquiry can't be changed that way.")
		}
		if status == "referred" && !e.ShareConsent {
			return httpx.Conflict("no_consent", "The customer didn't agree to their details going to a finance partner. Ask them on the call first, then record a new enquiry with their consent.")
		}
		if _, err := tx.Q.CarsSetFinancing(ctx, store.CarsSetFinancingParams{ID: id, Status: status, HandledBy: &p.UserID, StaffNote: opt(strings.TrimSpace(note))}); err != nil {
			return err
		}
		return tx.Audit("car.financing_"+status, "financing_enquiry", id.String(), nil)
	})
	if err != nil {
		return Financing{}, err
	}
	rows, err := s.FinancingQueue(ctx, status)
	for _, f := range rows {
		if f.ID == id {
			return f, err
		}
	}
	return Financing{}, err
}

var slotLabel = map[string]string{"morning": "9am to 12pm", "afternoon": "12pm to 3pm", "late_afternoon": "3pm to 6pm"}

func userID(ctx context.Context) *uuid.UUID {
	if p := httpx.PrincipalFrom(ctx); p != nil {
		return &p.UserID
	}
	return nil
}

var stateNames = map[string]string{"AB": "Abia", "AD": "Adamawa", "AK": "Akwa Ibom", "AN": "Anambra", "BA": "Bauchi", "BY": "Bayelsa",
	"BE": "Benue", "BO": "Borno", "CR": "Cross River", "DE": "Delta", "EB": "Ebonyi", "ED": "Edo", "EK": "Ekiti", "EN": "Enugu",
	"FC": "Abuja", "GO": "Gombe", "IM": "Imo", "JI": "Jigawa", "KD": "Kaduna", "KN": "Kano", "KT": "Katsina", "KE": "Kebbi", "KO": "Kogi",
	"KW": "Kwara", "LA": "Lagos", "NA": "Nasarawa", "NI": "Niger", "OG": "Ogun", "ON": "Ondo", "OS": "Osun", "OY": "Oyo", "PL": "Plateau",
	"RI": "Rivers", "SO": "Sokoto", "TA": "Taraba", "YO": "Yobe", "ZA": "Zamfara"}

func stateName(code string) string {
	if n, ok := stateNames[code]; ok {
		return n
	}
	return code
}
