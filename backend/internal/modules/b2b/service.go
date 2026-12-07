// Package b2b runs business buying on the wholesale site: business accounts and their members,
// quote requests and priced quotes, credit (pay on account) with dual control, orders waiting
// for a business approver, tax invoices and how they are paid (docs/plan.md 2026-12-07).
package b2b

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/dprince-03/techshop/backend/internal/modules/ledger"
	"github.com/dprince-03/techshop/backend/internal/modules/notify"
	"github.com/dprince-03/techshop/backend/internal/modules/payments"
	"github.com/dprince-03/techshop/backend/internal/modules/sales"
	"github.com/dprince-03/techshop/backend/internal/platform/httpx"
	"github.com/dprince-03/techshop/backend/internal/platform/jobs"
	"github.com/dprince-03/techshop/backend/internal/platform/kit"
	"github.com/dprince-03/techshop/backend/internal/platform/uow"
	"github.com/dprince-03/techshop/backend/internal/store"
	"github.com/dprince-03/techshop/backend/pkg/validate"
)

// Service is the b2b module.
type Service struct {
	d      *kit.Deps
	notify *notify.Service
	sales  *sales.Service
	ledger *ledger.Service
	pay    *payments.Service
}

// New builds the module. Orders from quotes and approvals go through sales checkout; invoice
// payments go through payments, which hands received money back here (InvoicePort).
func New(d *kit.Deps, n *notify.Service, sl *sales.Service, led *ledger.Service, pay *payments.Service) *Service {
	s := &Service{d: d, notify: n, sales: sl, ledger: led, pay: pay}
	pay.Invoices = s
	return s
}

// Name implements kit.Module.
func (s *Service) Name() string { return "b2b" }

// Jobs implements kit.Module: hourly, close lapsed approval requests and reopen their quotes,
// lapse quotes past their validity date, and run invoice dunning (each step is safe to repeat).
func (s *Service) Jobs(reg *jobs.Registry) {
	river.AddWorker(reg.Workers, &housekeepWorker{s: s})
	reg.Every(time.Hour, func() (river.JobArgs, *river.InsertOpts) { return housekeepArgs{}, nil })
}

type housekeepArgs struct{}

// Kind identifies the job.
func (housekeepArgs) Kind() string { return "b2b.housekeep" }

type housekeepWorker struct {
	river.WorkerDefaults[housekeepArgs]
	s *Service
}

func (w *housekeepWorker) Work(ctx context.Context, _ *river.Job[housekeepArgs]) error {
	return errors.Join(w.s.ExpireApprovals(ctx), w.s.ExpireQuotes(ctx), w.s.Dunning(ctx))
}

// Member roles (identity-access.md §7.3).
var (
	anyRole    = []string{"admin", "buyer", "approver"}
	adminRoles = []string{"admin"}
)

// errAuthenticatorRequired: business admins need an authenticator to manage members and money
// (identity-access.md §3: TOTP required for business admins).
func errAuthenticatorRequired(who string) error {
	return httpx.E(403, "authenticator_required", who+" set up an authenticator app first (Account › Security). Business admins need it to manage members and credit.")
}

// ---- Registering a business

// BusinessRegistration is what a business fills in on the wholesale site.
type BusinessRegistration struct {
	LegalName   string `json:"legalName" minLength:"2" maxLength:"120" doc:"As registered with the CAC"`
	RCNumber    string `json:"rcNumber" maxLength:"20" doc:"CAC number: RC, BN or IT followed by digits"`
	TIN         string `json:"tin,omitempty" maxLength:"14" doc:"Tax ID (needed for VAT invoices)"`
	Type        string `json:"type" enum:"office_sme,school,reseller,government,ngo,healthcare,other"`
	SizeBand    string `json:"sizeBand,omitempty" enum:"1-10,11-50,51-200,201-1000,1000+,"`
	Email       string `json:"email" maxLength:"254" format:"email" doc:"Accounts email: invoices and reminders go here"`
	Phone       string `json:"phone" maxLength:"20"`
	StateCode   string `json:"stateCode" pattern:"^[A-Z]{2}$"`
	City        string `json:"city" minLength:"2" maxLength:"60"`
	AddressLine string `json:"addressLine" minLength:"5" maxLength:"200"`
}

// details validates and normalises the editable contact and tax fields.
func details(tin, email, phone, state string) (tinOut, emailOut, phoneOut *string, err error) {
	if t := strings.TrimSpace(tin); t != "" {
		if !validTIN(t) {
			return nil, nil, nil, httpx.Invalid("invalid_tin", "Enter the tax ID as 12345678-0001, or the 10-digit TIN.")
		}
		tinOut = &t
	}
	e := strings.ToLower(strings.TrimSpace(email))
	emailOut = &e
	p := validate.NormalisePhone(phone)
	if p == "" {
		return nil, nil, nil, httpx.Invalid("invalid_phone", "Enter a Nigerian phone number, for example 0803 123 4567.")
	}
	phoneOut = &p
	if !validate.StateCode(state) {
		return nil, nil, nil, httpx.Invalid("invalid_state", "Choose a Nigerian state.")
	}
	return tinOut, emailOut, phoneOut, nil
}

// Register creates a business waiting for verification; the caller becomes its admin. One
// pending or active business per person.
func (s *Service) Register(ctx context.Context, in BusinessRegistration) (Business, error) {
	userID := httpx.MustPrincipal(ctx).UserID
	rc := normaliseRC(in.RCNumber)
	if !validRC(rc) {
		return Business{}, httpx.Invalid("invalid_rc", "Enter the CAC number, for example RC1234567 or BN1234567.")
	}
	tin, email, phone, err := details(in.TIN, in.Email, in.Phone, in.StateCode)
	if err != nil {
		return Business{}, err
	}
	var out Business
	err = s.d.Runner.Run(ctx, func(tx *uow.Tx) error {
		n, err := tx.Q.B2BCountCreatedBy(ctx, &userID)
		if err != nil {
			return err
		}
		if n > 0 {
			return httpx.Conflict("business_exists", "You've already registered a business. Ask its admin to invite colleagues instead.")
		}
		if taken, err := tx.Q.B2BRCTaken(ctx, &rc); err != nil || taken {
			return errors.Join(err, httpx.Conflict("rc_taken", "This CAC number already has a TechShop business account. Ask its admin to invite you."))
		}
		state, city, addr := in.StateCode, strings.TrimSpace(in.City), strings.TrimSpace(in.AddressLine)
		b, err := tx.Q.B2BCreateBusiness(ctx, store.B2BCreateBusinessParams{LegalName: strings.TrimSpace(in.LegalName), RcNumber: &rc, Tin: tin, Type: in.Type,
			SizeBand: optional(in.SizeBand), Email: email, Phone: phone, StateCode: &state, City: &city, AddressLine: &addr, CreatedBy: &userID})
		if err != nil {
			return httpx.DB(err, "business")
		}
		if err := tx.Q.B2BAddMember(ctx, store.B2BAddMemberParams{BusinessID: b.ID, UserID: userID, Role: "admin"}); err != nil {
			return err
		}
		out = businessView(b, "admin", nil)
		return tx.Audit("business.registered", "business", b.ID.String(), map[string]string{"rc": rc, "type": in.Type})
	})
	return out, err
}

// MyBusinesses lists the businesses the caller belongs to.
func (s *Service) MyBusinesses(ctx context.Context) ([]Business, error) {
	rows, err := s.d.Q.B2BBusinessesForUser(ctx, httpx.MustPrincipal(ctx).UserID)
	out := make([]Business, len(rows))
	for i, r := range rows {
		out[i] = businessView(store.B2bBusiness{ID: r.ID, LegalName: r.LegalName, RcNumber: r.RcNumber, Tin: r.Tin, Type: r.Type, SizeBand: r.SizeBand,
			Status: r.Status, CreatedAt: r.CreatedAt, Email: r.Email, Phone: r.Phone, StateCode: r.StateCode, City: r.City, AddressLine: r.AddressLine,
			StatusReason: r.StatusReason}, r.MemberRole, r.MemberLimitKobo)
	}
	return out, err
}

// member is the caller's membership, passed to the function run by inBusiness.
type member struct {
	UserID uuid.UUID
	Role   string
	Limit  *int64
}

// inBusiness runs fn in a transaction for a member holding one of roles. A business the caller
// doesn't belong to is reported as not found, so its existence isn't revealed. Admins acting
// on members or money need an authenticator (needMFA).
func (s *Service) inBusiness(ctx context.Context, businessID uuid.UUID, roles []string, needMFA bool, fn func(tx *uow.Tx, b store.B2bBusiness, m member) error) error {
	userID := httpx.MustPrincipal(ctx).UserID
	return s.d.Runner.Run(ctx, func(tx *uow.Tx) error {
		m, err := tx.Q.B2BMember(ctx, store.B2BMemberParams{BusinessID: businessID, UserID: userID})
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound("Business")
		}
		if err != nil {
			return err
		}
		if !slices.Contains(roles, m.Role) {
			return httpx.Forbidden("Your role in this business can't do that.")
		}
		if needMFA {
			ok, err := tx.Q.SellersHasAuthenticator(ctx, userID)
			if err != nil {
				return err
			}
			if !ok {
				return errAuthenticatorRequired("Business admins must")
			}
		}
		b, err := tx.Q.B2BGetBusiness(ctx, businessID)
		if err != nil {
			return err
		}
		return fn(tx, b, member{UserID: userID, Role: m.Role, Limit: m.ApprovalLimitKobo})
	})
}

// activeOnly refuses business actions until staff have verified the account.
func activeOnly(b store.B2bBusiness) error {
	switch b.Status {
	case "active":
		return nil
	case "pending_verification":
		return httpx.Conflict("business_not_verified", "We're still verifying your business (usually within one working day).")
	default:
		return httpx.Conflict("business_inactive", "This business account is "+strings.ReplaceAll(b.Status, "_", " ")+". Contact your account manager.")
	}
}

// Get returns one of the caller's businesses.
func (s *Service) Get(ctx context.Context, businessID uuid.UUID) (Business, error) {
	var out Business
	err := s.inBusiness(ctx, businessID, anyRole, false, func(_ *uow.Tx, b store.B2bBusiness, m member) error {
		out = businessView(b, m.Role, m.Limit)
		return nil
	})
	return out, err
}

// BusinessUpdate changes a business's contact and tax details (not its legal name or CAC number,
// which staff verified).
type BusinessUpdate struct {
	TIN         string `json:"tin,omitempty" maxLength:"14"`
	SizeBand    string `json:"sizeBand,omitempty" enum:"1-10,11-50,51-200,201-1000,1000+,"`
	Email       string `json:"email" maxLength:"254" format:"email"`
	Phone       string `json:"phone" maxLength:"20"`
	StateCode   string `json:"stateCode" pattern:"^[A-Z]{2}$"`
	City        string `json:"city" minLength:"2" maxLength:"60"`
	AddressLine string `json:"addressLine" minLength:"5" maxLength:"200"`
}

// Update edits the business's details (admins).
func (s *Service) Update(ctx context.Context, businessID uuid.UUID, in BusinessUpdate) (Business, error) {
	tin, email, phone, err := details(in.TIN, in.Email, in.Phone, in.StateCode)
	if err != nil {
		return Business{}, err
	}
	var out Business
	err = s.inBusiness(ctx, businessID, adminRoles, false, func(tx *uow.Tx, b store.B2bBusiness, m member) error {
		state, city, addr := in.StateCode, strings.TrimSpace(in.City), strings.TrimSpace(in.AddressLine)
		nb, err := tx.Q.B2BUpdateBusiness(ctx, store.B2BUpdateBusinessParams{ID: b.ID, Tin: tin, SizeBand: optional(in.SizeBand), Email: email, Phone: phone,
			StateCode: &state, City: &city, AddressLine: &addr})
		if err != nil {
			return httpx.DB(err, "business")
		}
		out = businessView(nb, m.Role, m.Limit)
		return tx.Audit("business.updated", "business", b.ID.String(), map[string]any{"tinChanged": deref(b.Tin) != deref(tin)})
	})
	return out, err
}

// tellAdmins sends a business notification to every admin (push and in-app; email to the
// business's accounts address when withEmail).
func (s *Service) tellAdmins(ctx context.Context, tx *uow.Tx, b store.B2bBusiness, template, key string, data map[string]any, withEmail bool) error {
	admins, err := tx.Q.B2BAdmins(ctx, b.ID)
	if err != nil {
		return err
	}
	for _, id := range admins {
		u := id
		for _, ch := range []string{"push", "in_app"} {
			if !notify.HasChannel(template, ch) {
				continue
			}
			if err := s.notify.Send(ctx, tx, notify.Msg{UserID: &u, Channel: ch, Category: notify.CatB2B, Template: template, Data: data,
				Key: key + ":" + u.String() + ":" + ch}); err != nil {
				return err
			}
		}
	}
	if withEmail && b.Email != nil && notify.HasChannel(template, "email") {
		return s.notify.Send(ctx, tx, notify.Msg{Channel: "email", To: *b.Email, Category: notify.CatB2B, Template: template, Data: data, Key: key + ":email"})
	}
	return nil
}

func optional(s string) *string {
	if s = strings.TrimSpace(s); s == "" {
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

// notifyMsg builds a B2B notification to one user.
func notifyMsg(userID *uuid.UUID, channel, template string, data map[string]any, key string) notify.Msg {
	return notify.Msg{UserID: userID, Channel: channel, Category: notify.CatB2B, Template: template, Data: data, Key: key}
}
