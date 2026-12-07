package b2b

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/dprince-03/techshop/backend/internal/modules/notify"
	"github.com/dprince-03/techshop/backend/internal/modules/sales"
	"github.com/dprince-03/techshop/backend/internal/platform/httpx"
	"github.com/dprince-03/techshop/backend/internal/platform/ratelimit"
	"github.com/dprince-03/techshop/backend/internal/platform/uow"
	"github.com/dprince-03/techshop/backend/internal/store"
	"github.com/dprince-03/techshop/backend/pkg/money"
	"github.com/dprince-03/techshop/backend/pkg/validate"
)

// Quotes (orders-fulfilment.md §8; docs/plan.md 2026-12-07 slice 2). A member of a verified
// business, or anyone through the public form, asks for prices; a B2B account manager matches
// every line to a TechShop listing, prices it and sends it with a validity date; a member
// accepts it (it becomes a wholesale order at the quoted prices) or declines it.

var (
	quotesPerIP      = ratelimit.Rule{Name: "quote_ip", Max: 5, Window: time.Hour}
	quotesPerAddress = ratelimit.Rule{Name: "quote_address", Max: 5, Window: 24 * time.Hour}
)

// maxQuoteValidity bounds how long a sent price holds (naira prices move quickly).
const maxQuoteValidity = 30 * 24 * time.Hour

// QuoteRequestLine is one requested item: a catalogue listing or a free-text description.
type QuoteRequestLine struct {
	ListingID   *uuid.UUID `json:"listingId,omitempty"`
	Description string     `json:"description" minLength:"2" maxLength:"300"`
	Quantity    int32      `json:"quantity" minimum:"1" maximum:"100000"`
}

// QuoteRequest asks for a quote, as a business member (businessId) or through the public form
// (contact details required).
type QuoteRequest struct {
	BusinessID      *uuid.UUID         `json:"businessId,omitempty" doc:"Signed-in business members: the business asking"`
	ContactName     string             `json:"contactName,omitempty" maxLength:"80"`
	ContactEmail    string             `json:"contactEmail,omitempty" maxLength:"254"`
	ContactPhone    string             `json:"contactPhone,omitempty" maxLength:"20"`
	CompanyName     string             `json:"companyName,omitempty" maxLength:"120"`
	DeliveryState   string             `json:"deliveryState,omitempty" pattern:"^([A-Z]{2})?$"`
	NeededBy        string             `json:"neededBy,omitempty" format:"date"`
	NeedsVATInvoice bool               `json:"needsVatInvoice,omitempty"`
	WantsCredit     bool               `json:"wantsCredit,omitempty"`
	Notes           string             `json:"notes,omitempty" maxLength:"2000"`
	Lines           []QuoteRequestLine `json:"lines" minItems:"1" maxItems:"50"`
	Website         string             `json:"website,omitempty" maxLength:"200" doc:"Leave empty: a hidden field that only bots fill in"`
}

// QuoteReceipt confirms a request.
type QuoteReceipt struct {
	Received    bool   `json:"received"`
	QuoteNumber string `json:"quoteNumber,omitempty"`
}

// QuoteLine is a line as the buyer sees it.
type QuoteLine struct {
	ID            uuid.UUID  `json:"id"`
	ListingID     *uuid.UUID `json:"listingId,omitempty"`
	Description   string     `json:"description"`
	ProductName   *string    `json:"productName,omitempty"`
	ProductSlug   *string    `json:"productSlug,omitempty"`
	VariantName   *string    `json:"variantName,omitempty"`
	Quantity      int32      `json:"quantity"`
	UnitPriceKobo *int64     `json:"unitPriceKobo,omitempty"`
	LineTotalKobo *int64     `json:"lineTotalKobo,omitempty"`
}

// StaffQuoteLine adds what an account manager needs to price a line.
type StaffQuoteLine struct {
	QuoteLine
	SKU           *string `json:"sku,omitempty"`
	ListPriceKobo *int64  `json:"listPriceKobo,omitempty"`
	Available     int32   `json:"available"`
	Quotable      bool    `json:"quotable" doc:"An active TechShop listing"`
}

// BusinessQuote is a quote as its business sees it.
type BusinessQuote struct {
	Number          string      `json:"number"`
	Status          string      `json:"status" enum:"requested,drafting,sent,accepted,declined,expired"`
	BusinessID      *uuid.UUID  `json:"businessId,omitempty"`
	DeliveryState   *string     `json:"deliveryState,omitempty"`
	NeededBy        *time.Time  `json:"neededBy,omitempty"`
	NeedsVATInvoice bool        `json:"needsVatInvoice"`
	WantsCredit     bool        `json:"wantsCredit"`
	Notes           *string     `json:"notes,omitempty"`
	Lines           []QuoteLine `json:"lines"`
	ItemsKobo       *int64      `json:"itemsKobo,omitempty"`
	DeliveryFeeKobo *int64      `json:"deliveryFeeKobo,omitempty"`
	TotalKobo       *int64      `json:"totalKobo,omitempty"`
	VATKobo         *int64      `json:"vatKobo,omitempty" doc:"VAT included in the total"`
	ValidUntil      *time.Time  `json:"validUntil,omitempty"`
	StaffNote       *string     `json:"staffNote,omitempty"`
	DeclineReason   *string     `json:"declineReason,omitempty"`
	OrderNumber     *string     `json:"orderNumber,omitempty"`
	CreatedAt       time.Time   `json:"createdAt"`
	SentAt          *time.Time  `json:"sentAt,omitempty"`
}

// QuoteRow is a quote in a list.
type QuoteRow struct {
	Number       string     `json:"number"`
	Status       string     `json:"status"`
	Lines        int32      `json:"lines"`
	TotalKobo    *int64     `json:"totalKobo,omitempty"`
	ValidUntil   *time.Time `json:"validUntil,omitempty"`
	OrderNumber  *string    `json:"orderNumber,omitempty"`
	CreatedAt    time.Time  `json:"createdAt"`
	BusinessName string     `json:"businessName,omitempty"`
	Requester    string     `json:"requester,omitempty" doc:"Company or contact name for public requests"`
	AssignedTo   string     `json:"assignedTo,omitempty"`
}

// StaffQuote is a quote with everything staff need.
type StaffQuote struct {
	BusinessQuote
	Lines        []StaffQuoteLine `json:"lines"`
	ContactName  *string          `json:"contactName,omitempty"`
	ContactEmail *string          `json:"contactEmail,omitempty"`
	ContactPhone *string          `json:"contactPhone,omitempty"`
	CompanyName  *string          `json:"companyName,omitempty"`
	BusinessName string           `json:"businessName,omitempty"`
	AssignedTo   *uuid.UUID       `json:"assignedTo,omitempty"`
}

// ---- Asking for a quote

// RequestQuote stores a quote request from a business member or the public form.
func (s *Service) RequestQuote(ctx context.Context, in QuoteRequest) (QuoteReceipt, error) {
	if strings.TrimSpace(in.Website) != "" {
		s.d.Logger.Info("quote form honeypot tripped")
		return QuoteReceipt{Received: true}, nil // look successful so the bot moves on
	}
	var neededBy *time.Time
	if in.NeededBy != "" {
		d, err := time.Parse(time.DateOnly, in.NeededBy)
		if err != nil {
			return QuoteReceipt{}, httpx.Invalid("invalid_date", "Give the date as YYYY-MM-DD.")
		}
		neededBy = &d
	}
	if in.DeliveryState != "" && !validate.StateCode(in.DeliveryState) {
		return QuoteReceipt{}, httpx.Invalid("invalid_state", "Choose a Nigerian state.")
	}
	p := httpx.PrincipalFrom(ctx)
	params := store.B2BCreateQuoteParams{DeliveryState: optional(in.DeliveryState), NeededBy: neededBy, NeedsVatInvoice: in.NeedsVATInvoice,
		WantsCredit: in.WantsCredit, Notes: optional(in.Notes)}
	if in.BusinessID != nil {
		if p == nil {
			return QuoteReceipt{}, httpx.E(401, "unauthorized", "Sign in to ask for a quote for your business.")
		}
		params.BusinessID, params.RequestedBy = in.BusinessID, &p.UserID
	} else {
		email := strings.ToLower(strings.TrimSpace(in.ContactEmail))
		phone := ""
		if strings.TrimSpace(in.ContactPhone) != "" {
			if phone = validate.NormalisePhone(in.ContactPhone); phone == "" {
				return QuoteReceipt{}, httpx.Invalid("invalid_phone", "Enter a Nigerian mobile number, for example 0803 123 4567.")
			}
		}
		if email == "" && phone == "" {
			return QuoteReceipt{}, httpx.Invalid("contact_required", "Give us an email address or phone number for the quote.")
		}
		if strings.TrimSpace(in.ContactName) == "" || strings.TrimSpace(in.CompanyName) == "" {
			return QuoteReceipt{}, httpx.Invalid("contact_required", "Tell us your name and your organisation's name.")
		}
		address := email
		if address == "" {
			address = phone
		}
		if ok, err := s.d.Limiter.Allow(ctx, quotesPerIP, httpx.MetaFrom(ctx).IP); err == nil && !ok {
			return QuoteReceipt{}, httpx.E(429, "rate_limited", "Too many quote requests from here. Try again in an hour.")
		}
		if ok, err := s.d.Limiter.Allow(ctx, quotesPerAddress, address); err == nil && !ok {
			return QuoteReceipt{}, httpx.E(429, "rate_limited", "We already have several requests from you today. We'll reply soon.")
		}
		params.ContactName, params.ContactEmail, params.ContactPhone = optional(in.ContactName), optional(email), optional(phone)
		params.CompanyName = optional(in.CompanyName)
		if p != nil {
			params.RequestedBy = &p.UserID
		}
	}
	var out QuoteReceipt
	err := s.d.Runner.Run(ctx, func(tx *uow.Tx) error {
		if params.BusinessID != nil {
			if _, err := tx.Q.B2BMember(ctx, store.B2BMemberParams{BusinessID: *params.BusinessID, UserID: p.UserID}); err != nil {
				return httpx.NotFound("Business")
			}
			b, err := tx.Q.B2BGetBusiness(ctx, *params.BusinessID)
			if err != nil {
				return err
			}
			if err := activeOnly(b); err != nil {
				return err
			}
		}
		q, err := tx.Q.B2BCreateQuote(ctx, params)
		if err != nil {
			return httpx.DB(err, "quote")
		}
		for _, l := range in.Lines {
			if _, err := tx.Q.B2BAddQuoteLine(ctx, store.B2BAddQuoteLineParams{QuoteID: q.ID, ListingID: l.ListingID, Description: strings.TrimSpace(l.Description),
				Quantity: l.Quantity}); err != nil {
				return httpx.DB(err, "quote line")
			}
		}
		out = QuoteReceipt{Received: true, QuoteNumber: q.QuoteNumber}
		tx.Emit("quote", q.ID, "quote.requested", map[string]any{"quoteNumber": q.QuoteNumber, "businessId": q.BusinessID})
		return tx.Audit("quote.requested", "quote", q.ID.String(), map[string]any{"lines": len(in.Lines), "public": params.BusinessID == nil})
	})
	return out, err
}

// BusinessQuotes lists a business's quotes.
func (s *Service) BusinessQuotes(ctx context.Context, businessID uuid.UUID) ([]QuoteRow, error) {
	var out []QuoteRow
	err := s.inBusiness(ctx, businessID, anyRole, false, func(tx *uow.Tx, _ store.B2bBusiness, _ member) error {
		rows, err := tx.Q.B2BQuotesForBusiness(ctx, &businessID)
		out = make([]QuoteRow, len(rows))
		for i, r := range rows {
			out[i] = QuoteRow{Number: r.QuoteNumber, Status: r.Status, Lines: r.LineCount, TotalKobo: r.TotalKobo, ValidUntil: r.ValidUntil,
				OrderNumber: optional(r.OrderNumber), CreatedAt: r.CreatedAt}
		}
		return err
	})
	return out, err
}

// quoteView builds the buyer's view. Prices show only once the quote has been sent.
func (s *Service) quoteView(ctx context.Context, q *store.Queries, qt store.B2bQuote) (BusinessQuote, []store.B2BQuoteLinesRow, error) {
	rows, err := q.B2BQuoteLines(ctx, qt.ID)
	if err != nil {
		return BusinessQuote{}, nil, err
	}
	priced := qt.Status != "requested" && qt.Status != "drafting"
	out := BusinessQuote{Number: qt.QuoteNumber, Status: qt.Status, BusinessID: qt.BusinessID, DeliveryState: qt.DeliveryState, NeededBy: qt.NeededBy,
		NeedsVATInvoice: qt.NeedsVatInvoice, WantsCredit: qt.WantsCredit, Notes: qt.Notes, Lines: make([]QuoteLine, len(rows)),
		DeclineReason: qt.DeclineReason, CreatedAt: qt.CreatedAt, SentAt: qt.SentAt}
	var items int64
	for i, r := range rows {
		l := QuoteLine{ID: r.ID, ListingID: r.ListingID, Description: r.Description, ProductName: r.ProductName, ProductSlug: r.ProductSlug,
			VariantName: r.VariantName, Quantity: r.Quantity}
		if priced && r.UnitPriceKobo != nil {
			total := *r.UnitPriceKobo * int64(r.Quantity)
			l.UnitPriceKobo, l.LineTotalKobo = r.UnitPriceKobo, &total
			items += total
		}
		out.Lines[i] = l
	}
	if priced {
		_, vat := money.SplitVAT(items, s.d.Cfg.VATBps)
		out.ItemsKobo, out.DeliveryFeeKobo, out.TotalKobo, out.VATKobo = &items, qt.DeliveryFeeKobo, qt.TotalKobo, &vat
		out.ValidUntil, out.StaffNote = qt.ValidUntil, qt.StaffNote
	}
	if n, err := q.SalesOrderNumberForQuote(ctx, &qt.ID); err == nil {
		out.OrderNumber = &n
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return out, rows, err
	}
	return out, rows, nil
}

// businessQuote loads one of the business's quotes inside inBusiness.
func businessQuote(ctx context.Context, q *store.Queries, businessID uuid.UUID, number string, forUpdate bool) (store.B2bQuote, error) {
	var qt store.B2bQuote
	var err error
	if forUpdate {
		qt, err = q.B2BQuoteForUpdate(ctx, strings.ToUpper(number))
	} else {
		qt, err = q.B2BQuoteByNumber(ctx, strings.ToUpper(number))
	}
	if err != nil || qt.BusinessID == nil || *qt.BusinessID != businessID {
		return qt, httpx.NotFound("Quote")
	}
	return qt, nil
}

// BusinessQuote returns one quote with its lines.
func (s *Service) BusinessQuote(ctx context.Context, businessID uuid.UUID, number string) (BusinessQuote, error) {
	var out BusinessQuote
	err := s.inBusiness(ctx, businessID, anyRole, false, func(tx *uow.Tx, _ store.B2bBusiness, _ member) error {
		qt, err := businessQuote(ctx, tx.Q, businessID, number, false)
		if err != nil {
			return err
		}
		out, _, err = s.quoteView(ctx, tx.Q, qt)
		return err
	})
	return out, err
}

// open reports whether a sent quote can still be accepted today (Lagos time).
func open(qt store.B2bQuote) bool {
	if qt.Status != "sent" || qt.ValidUntil == nil {
		return false
	}
	today := time.Now().In(lagos).Format(time.DateOnly)
	return qt.ValidUntil.Format(time.DateOnly) >= today
}

var lagos = time.FixedZone("WAT", 3600)

// QuoteAcceptance turns a sent quote into an order.
type QuoteAcceptance struct {
	AddressID uuid.UUID `json:"addressId" doc:"One of your saved delivery addresses"`
	Provider  string    `json:"provider" enum:"paystack,moniepoint,opay,credit" doc:"credit = pay on account (approved credit only)"`
}

// AcceptQuote places a wholesale order at the quoted prices. Above the buyer's approval limit
// the order waits for an approver; on account it needs available credit.
func (s *Service) AcceptQuote(ctx context.Context, businessID uuid.UUID, number string, in QuoteAcceptance) (*sales.Placed, error) {
	var lines []sales.FixedLine
	var quoteID uuid.UUID
	var fee int64
	var m member
	err := s.inBusiness(ctx, businessID, anyRole, false, func(tx *uow.Tx, b store.B2bBusiness, mm member) error {
		if err := activeOnly(b); err != nil {
			return err
		}
		qt, err := businessQuote(ctx, tx.Q, businessID, number, false)
		if err != nil {
			return err
		}
		if !open(qt) {
			return httpx.Conflict("quote_not_open", "This quote can't be accepted (it's "+qt.Status+" or past its validity date). Ask for a new one.")
		}
		if qt.DeliveryState != nil {
			a, err := tx.Q.IdentityGetAddress(ctx, store.IdentityGetAddressParams{ID: in.AddressID, UserID: &mm.UserID})
			if err != nil {
				return httpx.Invalid("bad_address", "Choose one of your saved addresses.")
			}
			if a.StateCode != *qt.DeliveryState {
				return httpx.Invalid("wrong_state", "This quote's delivery price is for "+*qt.DeliveryState+". Choose an address there, or ask for a new quote.")
			}
		}
		rows, err := tx.Q.B2BQuoteLines(ctx, qt.ID)
		if err != nil {
			return err
		}
		for _, r := range rows {
			lines = append(lines, sales.FixedLine{ListingID: *r.ListingID, Quantity: r.Quantity, UnitPriceKobo: *r.UnitPriceKobo})
		}
		quoteID, fee, m = qt.ID, deref64(qt.DeliveryFeeKobo), mm
		return nil
	})
	if err != nil {
		return nil, err
	}
	hook := s.orderHook(businessID, m, in.Provider, func(ctx context.Context, tx *uow.Tx) error {
		qt, err := tx.Q.B2BQuoteForUpdate(ctx, strings.ToUpper(number))
		if err != nil {
			return err
		}
		if !open(qt) { // accepted twice at once, or expired in between
			return httpx.Conflict("quote_not_open", "This quote can't be accepted any more.")
		}
		if _, err := tx.Q.B2BDecideQuote(ctx, store.B2BDecideQuoteParams{ID: qt.ID, Status: "accepted"}); err != nil {
			return err
		}
		return tx.Audit("quote.accepted", "quote", qt.ID.String(), map[string]any{"by": m.UserID})
	})
	return s.sales.PlaceOrder(ctx, sales.CheckoutInput{UserID: m.UserID, Channel: "wholesale", AddressID: in.AddressID, Provider: in.Provider,
		BusinessID: &businessID, Fixed: &sales.FixedOrder{QuoteID: quoteID, Lines: lines, DeliveryFeeKobo: fee}, Within: hook,
		HoldFor: approvalWindow})
}

// DeclineQuote records that the business doesn't want a sent quote.
func (s *Service) DeclineQuote(ctx context.Context, businessID uuid.UUID, number, reason string) (BusinessQuote, error) {
	var out BusinessQuote
	err := s.inBusiness(ctx, businessID, anyRole, false, func(tx *uow.Tx, _ store.B2bBusiness, m member) error {
		qt, err := businessQuote(ctx, tx.Q, businessID, number, true)
		if err != nil {
			return err
		}
		if qt.Status != "sent" {
			return httpx.Conflict("quote_not_open", "Only a sent quote can be declined.")
		}
		if qt, err = tx.Q.B2BDecideQuote(ctx, store.B2BDecideQuoteParams{ID: qt.ID, Status: "declined", DeclineReason: optional(reason)}); err != nil {
			return err
		}
		if err := tx.Audit("quote.declined", "quote", qt.ID.String(), map[string]any{"by": m.UserID, "reason": reason}); err != nil {
			return err
		}
		out, _, err = s.quoteView(ctx, tx.Q, qt)
		return err
	})
	return out, err
}

// ---- Staff: pricing and sending

func staffQuoteView(base BusinessQuote, rows []store.B2BQuoteLinesRow, qt store.B2bQuote) StaffQuote {
	out := StaffQuote{BusinessQuote: base, Lines: make([]StaffQuoteLine, len(rows)), ContactName: qt.ContactName, ContactEmail: qt.ContactEmail,
		ContactPhone: qt.ContactPhone, CompanyName: qt.CompanyName, AssignedTo: qt.AssignedTo}
	for i, r := range rows {
		l := StaffQuoteLine{QuoteLine: QuoteLine{ID: r.ID, ListingID: r.ListingID, Description: r.Description, ProductName: r.ProductName,
			ProductSlug: r.ProductSlug, VariantName: r.VariantName, Quantity: r.Quantity, UnitPriceKobo: r.UnitPriceKobo},
			SKU: r.Sku, ListPriceKobo: r.ListPriceKobo, Available: r.Available,
			Quotable: r.ListingID != nil && deref(r.ListingStatus) == "active" && deref(r.SellerType) == "first_party"}
		if r.UnitPriceKobo != nil {
			t := *r.UnitPriceKobo * int64(r.Quantity)
			l.LineTotalKobo = &t
		}
		out.Lines[i] = l
	}
	// Staff see the working figures while drafting too.
	out.TotalKobo, out.DeliveryFeeKobo, out.ValidUntil, out.StaffNote = qt.TotalKobo, qt.DeliveryFeeKobo, qt.ValidUntil, qt.StaffNote
	return out
}

// StaffQuote returns a quote for staff.
func (s *Service) StaffQuote(ctx context.Context, number string) (StaffQuote, error) {
	return s.staffQuote(ctx, s.d.Q, number)
}

func (s *Service) staffQuote(ctx context.Context, q *store.Queries, number string) (StaffQuote, error) {
	qt, err := q.B2BQuoteByNumber(ctx, strings.ToUpper(number))
	if err != nil {
		return StaffQuote{}, httpx.NotFound("Quote")
	}
	base, rows, err := s.quoteView(ctx, q, qt)
	if err != nil {
		return StaffQuote{}, err
	}
	out := staffQuoteView(base, rows, qt)
	if qt.BusinessID != nil {
		if b, err := q.B2BGetBusiness(ctx, *qt.BusinessID); err == nil {
			out.BusinessName = b.LegalName
		}
	}
	return out, nil
}

// StaffQuotes is the quote queue.
func (s *Service) StaffQuotes(ctx context.Context, status string, mine bool, search string) ([]QuoteRow, error) {
	var assignee *uuid.UUID
	if mine {
		assignee = &httpx.MustPrincipal(ctx).UserID
	}
	rows, err := s.d.Q.B2BStaffQuotes(ctx, store.B2BStaffQuotesParams{Status: optional(status), Assignee: assignee, Q: optional(search)})
	out := make([]QuoteRow, len(rows))
	for i, r := range rows {
		out[i] = QuoteRow{Number: r.QuoteNumber, Status: r.Status, Lines: r.LineCount, TotalKobo: r.TotalKobo, ValidUntil: r.ValidUntil, OrderNumber: optional(r.OrderNumber),
			CreatedAt: r.CreatedAt, BusinessName: deref(r.BusinessName), Requester: firstOf(r.CompanyName, r.ContactName),
			AssignedTo: fullName(r.AssigneeFirstName, r.AssigneeLastName)}
	}
	return out, err
}

// withStaffQuote locks a quote for a staff change and returns the refreshed staff view.
func (s *Service) withStaffQuote(ctx context.Context, number string, fn func(tx *uow.Tx, qt store.B2bQuote) error) (StaffQuote, error) {
	var out StaffQuote
	err := s.d.Runner.Run(ctx, func(tx *uow.Tx) error {
		qt, err := tx.Q.B2BQuoteForUpdate(ctx, strings.ToUpper(number))
		if err != nil {
			return httpx.NotFound("Quote")
		}
		if err := fn(tx, qt); err != nil {
			return err
		}
		out, err = s.staffQuote(ctx, tx.Q, number)
		return err
	})
	return out, err
}

// ClaimQuote assigns a quote to the caller and starts drafting.
func (s *Service) ClaimQuote(ctx context.Context, number string) (StaffQuote, error) {
	me := httpx.MustPrincipal(ctx).UserID
	return s.withStaffQuote(ctx, number, func(tx *uow.Tx, qt store.B2bQuote) error {
		if qt.Status != "requested" && qt.Status != "drafting" {
			return httpx.Conflict("quote_closed", "This quote is already "+qt.Status+".")
		}
		if _, err := tx.Q.B2BClaimQuote(ctx, store.B2BClaimQuoteParams{ID: qt.ID, AssignedTo: &me}); err != nil {
			return err
		}
		return tx.Audit("quote.claimed", "quote", qt.ID.String(), nil)
	})
}

// PricedLine is one line as staff price it.
type PricedLine struct {
	ListingID     uuid.UUID `json:"listingId" doc:"An active TechShop listing"`
	Description   string    `json:"description" minLength:"2" maxLength:"300"`
	Quantity      int32     `json:"quantity" minimum:"1" maximum:"100000"`
	UnitPriceKobo int64     `json:"unitPriceKobo" minimum:"1" doc:"VAT-inclusive"`
}

// QuotePricing replaces a quote's lines with priced ones.
type QuotePricing struct {
	Lines           []PricedLine `json:"lines" minItems:"1" maxItems:"50"`
	DeliveryFeeKobo int64        `json:"deliveryFeeKobo" minimum:"0"`
	ValidUntil      string       `json:"validUntil" format:"date" doc:"Last day the prices hold (at most 30 days ahead)"`
	StaffNote       string       `json:"staffNote,omitempty" maxLength:"1000" doc:"Shown to the buyer"`
}

// PriceQuote saves the priced lines (drafting). Every line must be an active TechShop listing,
// and one listing appears once.
func (s *Service) PriceQuote(ctx context.Context, number string, in QuotePricing) (StaffQuote, error) {
	until, err := time.Parse(time.DateOnly, in.ValidUntil)
	if err != nil {
		return StaffQuote{}, httpx.Invalid("invalid_date", "Give the validity date as YYYY-MM-DD.")
	}
	today, _ := time.Parse(time.DateOnly, time.Now().In(lagos).Format(time.DateOnly))
	if until.Before(today) || until.Sub(today) > maxQuoteValidity {
		return StaffQuote{}, httpx.Invalid("invalid_validity", "A quote must hold from today for at most 30 days.")
	}
	me := httpx.MustPrincipal(ctx).UserID
	return s.withStaffQuote(ctx, number, func(tx *uow.Tx, qt store.B2bQuote) error {
		if qt.Status != "requested" && qt.Status != "drafting" {
			return httpx.Conflict("quote_closed", "This quote is already "+qt.Status+".")
		}
		ids := make([]uuid.UUID, len(in.Lines))
		seen := map[uuid.UUID]bool{}
		for i, l := range in.Lines {
			if seen[l.ListingID] {
				return httpx.Invalid("duplicate_line", "Put each product on one line.")
			}
			seen[l.ListingID], ids[i] = true, l.ListingID
		}
		rows, err := tx.Q.SalesListingLines(ctx, ids)
		if err != nil {
			return err
		}
		ok := map[uuid.UUID]bool{}
		for _, r := range rows {
			ok[r.ListingID] = r.SellerType == "first_party" && r.ListingStatus == "active"
		}
		var items int64
		for _, l := range in.Lines {
			if !ok[l.ListingID] {
				return httpx.Invalid("not_quotable", "Quotes can only include active TechShop listings ("+l.Description+").")
			}
			t, err := money.Mul(l.UnitPriceKobo, int64(l.Quantity))
			if err != nil {
				return err
			}
			items += t
		}
		if err := tx.Q.B2BDeleteQuoteLines(ctx, qt.ID); err != nil {
			return err
		}
		for _, l := range in.Lines {
			id, price := l.ListingID, l.UnitPriceKobo
			if _, err := tx.Q.B2BAddQuoteLine(ctx, store.B2BAddQuoteLineParams{QuoteID: qt.ID, ListingID: &id, Description: strings.TrimSpace(l.Description),
				Quantity: l.Quantity, UnitPriceKobo: &price}); err != nil {
				return httpx.DB(err, "quote line")
			}
		}
		total := items + in.DeliveryFeeKobo
		if _, err := tx.Q.B2BPriceQuote(ctx, store.B2BPriceQuoteParams{ID: qt.ID, DeliveryFeeKobo: &in.DeliveryFeeKobo, ValidUntil: &until,
			StaffNote: optional(in.StaffNote), TotalKobo: &total}); err != nil {
			return err
		}
		if qt.AssignedTo == nil {
			if _, err := tx.Q.B2BClaimQuote(ctx, store.B2BClaimQuoteParams{ID: qt.ID, AssignedTo: &me}); err != nil {
				return err
			}
		}
		return tx.Audit("quote.priced", "quote", qt.ID.String(), map[string]any{"lines": len(in.Lines), "totalKobo": total})
	})
}

// SendQuote sends a priced quote to the requester.
func (s *Service) SendQuote(ctx context.Context, number string) (StaffQuote, error) {
	me := httpx.MustPrincipal(ctx).UserID
	return s.withStaffQuote(ctx, number, func(tx *uow.Tx, qt store.B2bQuote) error {
		if qt.Status != "drafting" || qt.TotalKobo == nil || qt.ValidUntil == nil {
			return httpx.Conflict("quote_not_priced", "Price the quote before sending it.")
		}
		if !open(store.B2bQuote{Status: "sent", ValidUntil: qt.ValidUntil}) {
			return httpx.Conflict("quote_not_priced", "The validity date has passed. Update it before sending.")
		}
		rows, err := tx.Q.B2BQuoteLines(ctx, qt.ID)
		if err != nil {
			return err
		}
		for _, r := range rows {
			if r.ListingID == nil || r.UnitPriceKobo == nil {
				return httpx.Conflict("quote_not_priced", "Every line needs a product and a price.")
			}
		}
		if qt, err = tx.Q.B2BSendQuote(ctx, store.B2BSendQuoteParams{ID: qt.ID, SentBy: &me}); err != nil {
			return err
		}
		if err := s.tellRequester(ctx, tx, qt, "quote_sent", map[string]any{"quote": qt.QuoteNumber, "total": money.Format(*qt.TotalKobo),
			"until": qt.ValidUntil.Format("2 Jan 2006")}); err != nil {
			return err
		}
		return tx.Audit("quote.sent", "quote", qt.ID.String(), map[string]any{"totalKobo": *qt.TotalKobo})
	})
}

// CloseQuote turns down a request staff can't quote for (out of range, not stocked).
func (s *Service) CloseQuote(ctx context.Context, number, reason string) (StaffQuote, error) {
	if strings.TrimSpace(reason) == "" {
		return StaffQuote{}, httpx.Invalid("reason_required", "Tell the requester why.")
	}
	return s.withStaffQuote(ctx, number, func(tx *uow.Tx, qt store.B2bQuote) error {
		if qt.Status != "requested" && qt.Status != "drafting" {
			return httpx.Conflict("quote_closed", "This quote is already "+qt.Status+".")
		}
		qt, err := tx.Q.B2BDecideQuote(ctx, store.B2BDecideQuoteParams{ID: qt.ID, Status: "declined", DeclineReason: optional(reason)})
		if err != nil {
			return err
		}
		if err := s.tellRequester(ctx, tx, qt, "quote_closed", map[string]any{"quote": qt.QuoteNumber, "reason": strings.TrimSpace(reason)}); err != nil {
			return err
		}
		return tx.Audit("quote.closed", "quote", qt.ID.String(), map[string]any{"reason": reason})
	})
}

// LinkQuote attaches a public request to the business the requester has since registered, so
// its members can accept it.
func (s *Service) LinkQuote(ctx context.Context, number string, businessID uuid.UUID) (StaffQuote, error) {
	return s.withStaffQuote(ctx, number, func(tx *uow.Tx, qt store.B2bQuote) error {
		b, err := tx.Q.B2BGetBusiness(ctx, businessID)
		if err != nil {
			return httpx.NotFound("Business")
		}
		if err := activeOnly(b); err != nil {
			return err
		}
		if _, err := tx.Q.B2BLinkQuote(ctx, store.B2BLinkQuoteParams{ID: qt.ID, BusinessID: &businessID}); err != nil {
			return httpx.Conflict("already_linked", "This quote already belongs to a business.")
		}
		return tx.Audit("quote.linked", "quote", qt.ID.String(), map[string]any{"business": businessID})
	})
}

// tellRequester notifies whoever asked: the member who requested it (and the business email),
// or the public form's contact.
func (s *Service) tellRequester(ctx context.Context, tx *uow.Tx, qt store.B2bQuote, template string, data map[string]any) error {
	key := "quote:" + qt.QuoteNumber + ":" + template
	if qt.RequestedBy != nil && qt.BusinessID != nil {
		for _, ch := range []string{"push", "in_app"} {
			if err := s.notify.Send(ctx, tx, notify.Msg{UserID: qt.RequestedBy, Channel: ch, Category: notify.CatB2B, Template: template, Data: data, Key: key + ":" + ch}); err != nil {
				return err
			}
		}
		b, err := tx.Q.B2BGetBusiness(ctx, *qt.BusinessID)
		if err == nil && b.Email != nil {
			return s.notify.Send(ctx, tx, notify.Msg{Channel: "email", To: *b.Email, Category: notify.CatB2B, Template: template, Data: data, Key: key + ":email"})
		}
		return err
	}
	switch {
	case qt.ContactEmail != nil:
		return s.notify.Send(ctx, tx, notify.Msg{Channel: "email", To: *qt.ContactEmail, Category: notify.CatB2B, Template: template, Data: data, Key: key + ":email"})
	case qt.ContactPhone != nil:
		return s.notify.Send(ctx, tx, notify.Msg{Channel: "sms", To: *qt.ContactPhone, Category: notify.CatB2B, Template: template, Data: data, Key: key + ":sms"})
	}
	return nil
}

// ExpireQuotes lapses sent quotes past their validity date (daily job).
func (s *Service) ExpireQuotes(ctx context.Context) error {
	return s.d.Runner.Run(ctx, func(tx *uow.Tx) error {
		qs, err := tx.Q.B2BExpireQuotes(ctx)
		for _, q := range qs {
			if err := tx.Audit("quote.expired", "quote", q.ID.String(), nil); err != nil {
				return err
			}
		}
		return err
	})
}

func firstOf(ps ...*string) string {
	for _, p := range ps {
		if p != nil && *p != "" {
			return *p
		}
	}
	return ""
}

func deref64(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}
