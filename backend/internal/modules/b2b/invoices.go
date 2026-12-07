package b2b

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/dprince-03/techshop/backend/internal/platform/httpx"
	"github.com/dprince-03/techshop/backend/internal/platform/kit"
	"github.com/dprince-03/techshop/backend/internal/platform/outbox"
	"github.com/dprince-03/techshop/backend/internal/platform/uow"
	"github.com/dprince-03/techshop/backend/internal/store"
	"github.com/dprince-03/techshop/backend/pkg/money"
)

// Invoices (docs/plan.md 2026-12-07, slice 4). Every paid business order gets a tax invoice:
// on account it is due after the credit term; paid up front it is issued already paid. The
// buyer's details are copied onto the invoice when it is issued (later edits to the business
// don't change issued invoices). A daily job marks invoices overdue, sends reminders 3 days
// before, on, 7 and 14 days after the due date, and holds credit 30 days past due.

// reminderOffsets are days relative to the due date on which a reminder goes out.
var reminderOffsets = []int{-3, 0, 7, 14}

// BillTo is the buyer as printed on the invoice.
type BillTo struct {
	LegalName string `json:"legalName"`
	RCNumber  string `json:"rcNumber,omitempty"`
	TIN       string `json:"tin,omitempty"`
	Address   string `json:"address,omitempty"`
	Email     string `json:"email,omitempty"`
	Phone     string `json:"phone,omitempty"`
}

func billTo(b store.B2bBusiness) BillTo {
	parts := []string{}
	for _, p := range []*string{b.AddressLine, b.City, b.StateCode} {
		if p != nil && *p != "" {
			parts = append(parts, *p)
		}
	}
	return BillTo{LegalName: b.LegalName, RCNumber: deref(b.RcNumber), TIN: deref(b.Tin), Address: strings.Join(parts, ", "), Email: deref(b.Email), Phone: deref(b.Phone)}
}

// issueInvoice writes the tax invoice for a paid business order (once per order).
func (s *Service) issueInvoice(ctx context.Context, tx *uow.Tx, orderID uuid.UUID) error {
	o, err := tx.Q.SalesGetOrder(ctx, orderID)
	if err != nil || o.BusinessID == nil {
		return err
	}
	b, err := tx.Q.B2BGetBusiness(ctx, *o.BusinessID)
	if err != nil {
		return err
	}
	pays, err := tx.Q.PaymentsForOrder(ctx, &o.ID)
	if err != nil {
		return err
	}
	onAccount := false
	for _, p := range pays {
		onAccount = onAccount || (p.Provider == "credit" && p.Status == "succeeded")
	}
	now := time.Now()
	due, paid, status := now, o.TotalKobo, "paid"
	if onAccount {
		c, err := tx.Q.B2BCredit(ctx, b.ID)
		if err != nil {
			return err
		}
		due, paid, status = now.AddDate(0, 0, int(c.TermDays)), 0, "issued"
	}
	bt, _ := json.Marshal(billTo(b))
	inv, err := tx.Q.B2BCreateInvoice(ctx, store.B2BCreateInvoiceParams{BusinessID: b.ID, OrderID: o.ID, DueAt: due, SubtotalKobo: o.TotalKobo - o.VatKobo,
		VatKobo: o.VatKobo, TotalKobo: o.TotalKobo, AmountPaidKobo: paid, Status: status, BillTo: bt})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // already issued (event delivered twice)
	}
	if err != nil {
		return err
	}
	data := map[string]any{"invoice": inv.InvoiceNumber, "order": o.OrderNumber, "amount": money.Format(inv.TotalKobo), "due": inv.DueAt.In(lagos).Format("2 Jan 2006")}
	template := "invoice_issued"
	if !onAccount {
		template = "invoice_paid"
	}
	if err := s.tellAdmins(ctx, tx, b, template, "invoice:"+inv.ID.String()+":issued", data, true); err != nil {
		return err
	}
	if onAccount {
		// Money already held on the business's account pays the new invoice straight away.
		if _, err := s.allocate(ctx, tx, b.ID, &inv.ID, ""); err != nil {
			return err
		}
	}
	return tx.Audit("invoice.issued", "invoice", inv.ID.String(), map[string]any{"order": o.OrderNumber, "onAccount": onAccount, "totalKobo": inv.TotalKobo})
}

// voidUnpaid voids the invoice of a cancelled on-account order nobody has paid anything on.
func (s *Service) voidUnpaid(ctx context.Context, tx *uow.Tx, orderID uuid.UUID) error {
	inv, err := tx.Q.B2BInvoiceForOrder(ctx, orderID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := tx.Q.B2BVoidInvoice(ctx, inv.ID); errors.Is(err, pgx.ErrNoRows) {
		return nil // paid or partly paid: settled through a refund or credit note, not voided
	} else if err != nil {
		return err
	}
	return tx.Audit("invoice.voided", "invoice", inv.ID.String(), map[string]any{"reason": "order cancelled"})
}

// Events implements kit.Module.
func (s *Service) Events(r *outbox.Relay) {
	orderID := func(ev outbox.Event) uuid.UUID {
		var p struct {
			OrderID uuid.UUID `json:"orderId"`
		}
		_ = json.Unmarshal(ev.Payload, &p)
		return p.OrderID
	}
	r.On("order.paid", func(ctx context.Context, tx *uow.Tx, ev outbox.Event) error {
		return s.issueInvoice(ctx, tx, orderID(ev))
	})
	r.On("order.cancelled", func(ctx context.Context, tx *uow.Tx, ev outbox.Event) error {
		return s.voidUnpaid(ctx, tx, orderID(ev))
	})
}

// ---- Views

// InvoiceLine is a line on the invoice.
type InvoiceLine struct {
	Description   string `json:"description"`
	SKU           string `json:"sku"`
	Quantity      int32  `json:"quantity"`
	UnitPriceKobo int64  `json:"unitPriceKobo" doc:"VAT-inclusive"`
	LineTotalKobo int64  `json:"lineTotalKobo"`
	VATKobo       int64  `json:"vatKobo"`
}

// Invoice is an invoice as the business (or staff) sees it.
type Invoice struct {
	Number          string        `json:"number"`
	OrderNumber     string        `json:"orderNumber"`
	Kind            string        `json:"kind" enum:"tax,proforma"`
	Status          string        `json:"status" enum:"issued,partially_paid,paid,overdue,void,written_off"`
	IssuedAt        time.Time     `json:"issuedAt"`
	DueAt           time.Time     `json:"dueAt"`
	SubtotalKobo    int64         `json:"subtotalKobo" doc:"Before VAT"`
	VATKobo         int64         `json:"vatKobo"`
	TotalKobo       int64         `json:"totalKobo"`
	PaidKobo        int64         `json:"paidKobo"`
	BalanceKobo     int64         `json:"balanceKobo"`
	DaysOverdue     int           `json:"daysOverdue"`
	BillTo          BillTo        `json:"billTo"`
	DeliveryFeeKobo int64         `json:"deliveryFeeKobo,omitempty"`
	Lines           []InvoiceLine `json:"lines,omitempty"`
	IRN             *string       `json:"irn,omitempty" doc:"NRS e-invoicing reference, once submitted"`
	BusinessID      uuid.UUID     `json:"businessId"`
	BusinessName    string        `json:"businessName,omitempty"`
}

func daysOverdue(due time.Time, status string) int {
	if status == "paid" || status == "void" || status == "written_off" || !time.Now().After(due) {
		return 0
	}
	return int(time.Since(due).Hours() / 24)
}

func invoiceView(i store.FinanceInvoice, orderNumber string) Invoice {
	var bt BillTo
	_ = json.Unmarshal(i.BillTo, &bt)
	return Invoice{Number: i.InvoiceNumber, OrderNumber: orderNumber, Kind: i.Kind, Status: i.Status, IssuedAt: i.IssuedAt, DueAt: i.DueAt,
		SubtotalKobo: i.SubtotalKobo, VATKobo: i.VatKobo, TotalKobo: i.TotalKobo, PaidKobo: i.AmountPaidKobo, BalanceKobo: i.TotalKobo - i.AmountPaidKobo,
		DaysOverdue: daysOverdue(i.DueAt, i.Status), BillTo: bt, IRN: i.Irn, BusinessID: i.BusinessID}
}

// withLines adds the order's lines and delivery fee.
func withLines(ctx context.Context, q *store.Queries, inv Invoice, orderID uuid.UUID) (Invoice, error) {
	o, err := q.SalesGetOrder(ctx, orderID)
	if err != nil {
		return inv, err
	}
	inv.DeliveryFeeKobo = o.DeliveryFeeKobo
	lines, err := q.SalesOrderLines(ctx, orderID)
	if err != nil {
		return inv, err
	}
	inv.Lines = make([]InvoiceLine, 0, len(lines))
	for _, l := range lines {
		if l.CancelledAt != nil {
			continue
		}
		inv.Lines = append(inv.Lines, InvoiceLine{Description: strings.TrimSpace(l.ProductName + " " + l.VariantName), SKU: l.Sku, Quantity: l.Quantity,
			UnitPriceKobo: l.UnitPriceKobo, LineTotalKobo: l.LineTotalKobo, VATKobo: l.VatKobo})
	}
	return inv, nil
}

// BusinessInvoices lists the business's invoices ("open" = anything still owed).
func (s *Service) BusinessInvoices(ctx context.Context, businessID uuid.UUID, status string) ([]Invoice, error) {
	var out []Invoice
	err := s.inBusiness(ctx, businessID, anyRole, false, func(tx *uow.Tx, _ store.B2bBusiness, _ member) error {
		rows, err := tx.Q.B2BInvoices(ctx, store.B2BInvoicesParams{BusinessID: businessID, Status: optional(status)})
		out = make([]Invoice, len(rows))
		for i, r := range rows {
			out[i] = invoiceView(store.FinanceInvoice{ID: r.ID, InvoiceNumber: r.InvoiceNumber, BusinessID: r.BusinessID, OrderID: r.OrderID, Kind: r.Kind,
				IssuedAt: r.IssuedAt, DueAt: r.DueAt, SubtotalKobo: r.SubtotalKobo, VatKobo: r.VatKobo, TotalKobo: r.TotalKobo, AmountPaidKobo: r.AmountPaidKobo,
				Currency: r.Currency, Status: r.Status, BillTo: r.BillTo, Irn: r.Irn}, r.OrderNumber)
		}
		return err
	})
	return out, err
}

// invoiceByNumber loads an invoice with its lines; businessID scopes it (nil for staff).
func invoiceByNumber(ctx context.Context, q *store.Queries, number string, businessID *uuid.UUID) (Invoice, error) {
	r, err := q.B2BInvoiceByNumber(ctx, strings.ToUpper(strings.TrimSpace(number)))
	if err != nil || (businessID != nil && r.BusinessID != *businessID) {
		return Invoice{}, httpx.NotFound("Invoice")
	}
	inv := invoiceView(store.FinanceInvoice{ID: r.ID, InvoiceNumber: r.InvoiceNumber, BusinessID: r.BusinessID, OrderID: r.OrderID, Kind: r.Kind,
		IssuedAt: r.IssuedAt, DueAt: r.DueAt, SubtotalKobo: r.SubtotalKobo, VatKobo: r.VatKobo, TotalKobo: r.TotalKobo, AmountPaidKobo: r.AmountPaidKobo,
		Currency: r.Currency, Status: r.Status, BillTo: r.BillTo, Irn: r.Irn}, r.OrderNumber)
	return withLines(ctx, q, inv, r.OrderID)
}

// BusinessInvoice returns one of the business's invoices.
func (s *Service) BusinessInvoice(ctx context.Context, businessID uuid.UUID, number string) (Invoice, error) {
	var out Invoice
	err := s.inBusiness(ctx, businessID, anyRole, false, func(tx *uow.Tx, _ store.B2bBusiness, _ member) error {
		var err error
		out, err = invoiceByNumber(ctx, tx.Q, number, &businessID)
		return err
	})
	return out, err
}

// BusinessInvoicePDF renders one of the business's invoices.
func (s *Service) BusinessInvoicePDF(ctx context.Context, businessID uuid.UUID, number string) ([]byte, error) {
	inv, err := s.BusinessInvoice(ctx, businessID, number)
	if err != nil {
		return nil, err
	}
	return s.renderPDF(inv)
}

// Proforma renders a proforma invoice for one of the business's unpaid orders (what an
// approver or accounts team needs before paying). Nothing is stored.
func (s *Service) Proforma(ctx context.Context, businessID uuid.UUID, orderNumber string) ([]byte, error) {
	var inv Invoice
	err := s.inBusiness(ctx, businessID, anyRole, false, func(tx *uow.Tx, b store.B2bBusiness, _ member) error {
		o, err := tx.Q.SalesGetOrderByNumber(ctx, strings.ToUpper(strings.TrimSpace(orderNumber)))
		if err != nil || o.BusinessID == nil || *o.BusinessID != businessID {
			return httpx.NotFound("Order")
		}
		if o.Status != "pending_payment" || o.PaymentDueAt == nil {
			return httpx.Conflict("not_payable", "This order isn't waiting for payment; download its tax invoice instead.")
		}
		inv = Invoice{Number: "PRO-" + strings.TrimPrefix(o.OrderNumber, "TS-"), OrderNumber: o.OrderNumber, Kind: "proforma", Status: "issued",
			IssuedAt: time.Now(), DueAt: *o.PaymentDueAt, SubtotalKobo: o.TotalKobo - o.VatKobo, VATKobo: o.VatKobo, TotalKobo: o.TotalKobo,
			BalanceKobo: o.TotalKobo, BillTo: billTo(b), BusinessID: businessID}
		inv, err = withLines(ctx, tx.Q, inv, o.ID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return s.renderPDF(inv)
}

// StaffInvoices is the receivables list ("open" = anything still owed; overdue first).
func (s *Service) StaffInvoices(ctx context.Context, status string, businessID *uuid.UUID) ([]Invoice, error) {
	rows, err := s.d.Q.B2BStaffInvoices(ctx, store.B2BStaffInvoicesParams{Status: optional(status), Business: businessID})
	out := make([]Invoice, len(rows))
	for i, r := range rows {
		out[i] = invoiceView(store.FinanceInvoice{ID: r.ID, InvoiceNumber: r.InvoiceNumber, BusinessID: r.BusinessID, OrderID: r.OrderID, Kind: r.Kind,
			IssuedAt: r.IssuedAt, DueAt: r.DueAt, SubtotalKobo: r.SubtotalKobo, VatKobo: r.VatKobo, TotalKobo: r.TotalKobo, AmountPaidKobo: r.AmountPaidKobo,
			Currency: r.Currency, Status: r.Status, BillTo: r.BillTo, Irn: r.Irn}, r.OrderNumber)
		out[i].BusinessName = r.LegalName
	}
	return out, err
}

// StaffInvoice returns any invoice.
func (s *Service) StaffInvoice(ctx context.Context, number string) (Invoice, error) {
	return invoiceByNumber(ctx, s.d.Q, number, nil)
}

// StaffInvoicePDF renders any invoice.
func (s *Service) StaffInvoicePDF(ctx context.Context, number string) ([]byte, error) {
	inv, err := s.StaffInvoice(ctx, number)
	if err != nil {
		return nil, err
	}
	return s.renderPDF(inv)
}

// AgeingRow is one business's open balance by days past due.
type AgeingRow struct {
	BusinessID    uuid.UUID `json:"businessId"`
	BusinessName  string    `json:"businessName"`
	CurrentKobo   int64     `json:"currentKobo"`
	Days1To30     int64     `json:"days1To30Kobo"`
	Days31To60    int64     `json:"days31To60Kobo"`
	DaysOver60    int64     `json:"daysOver60Kobo"`
	OutstandingKo int64     `json:"outstandingKobo"`
}

// Ageing is the receivables ageing report.
func (s *Service) Ageing(ctx context.Context) ([]AgeingRow, error) {
	rows, err := s.d.Q.B2BReceivablesAgeing(ctx)
	out := make([]AgeingRow, len(rows))
	for i, r := range rows {
		out[i] = AgeingRow{BusinessID: r.BusinessID, BusinessName: r.LegalName, CurrentKobo: r.CurrentKobo, Days1To30: r.Days130Kobo, Days31To60: r.Days3160Kobo,
			DaysOver60: r.DaysOver60Kobo, OutstandingKo: r.CurrentKobo + r.Days130Kobo + r.Days3160Kobo + r.DaysOver60Kobo}
	}
	return out, err
}

// ---- Dunning

// Dunning marks invoices overdue, sends the day's reminders and applies or lifts automatic
// credit holds. Notification keys make a second run on the same day send nothing new.
func (s *Service) Dunning(ctx context.Context) error {
	return s.d.Runner.Run(ctx, func(tx *uow.Tx) error {
		if _, err := tx.Q.B2BMarkOverdue(ctx); err != nil {
			return err
		}
		today, _ := time.Parse(time.DateOnly, time.Now().In(lagos).Format(time.DateOnly))
		for _, off := range reminderOffsets {
			rows, err := tx.Q.B2BInvoicesDueOn(ctx, today.AddDate(0, 0, -off))
			if err != nil {
				return err
			}
			for _, r := range rows {
				b, err := tx.Q.B2BGetBusiness(ctx, r.BusinessID)
				if err != nil {
					return err
				}
				template := map[bool]string{true: "invoice_due", false: "invoice_overdue"}[off <= 0]
				data := map[string]any{"invoice": r.InvoiceNumber, "amount": money.Format(r.TotalKobo - r.AmountPaidKobo), "due": r.DueAt.In(lagos).Format("2 Jan 2006"),
					"days": max(off, -off)}
				if err := s.tellAdmins(ctx, tx, b, template, "invoice:"+r.ID.String()+":remind:"+strconv.Itoa(off), data, true); err != nil {
					return err
				}
			}
		}
		held, err := tx.Q.B2BAutoHold(ctx)
		if err != nil {
			return err
		}
		for _, id := range held {
			if err := s.creditHoldChanged(ctx, tx, id, "on hold", "An invoice is more than 30 days overdue."); err != nil {
				return err
			}
		}
		released, err := tx.Q.B2BAutoRelease(ctx)
		if err != nil {
			return err
		}
		for _, id := range released {
			if err := s.creditHoldChanged(ctx, tx, id, "approved", "Thanks for settling the overdue invoices."); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Service) creditHoldChanged(ctx context.Context, tx *uow.Tx, businessID uuid.UUID, status, reason string) error {
	b, err := tx.Q.B2BGetBusiness(ctx, businessID)
	if err != nil {
		return err
	}
	if err := s.tellAdmins(ctx, tx, b, "credit_status", fmt.Sprintf("credit:%s:auto:%s:%s", businessID, status, time.Now().In(lagos).Format(time.DateOnly)),
		map[string]any{"business": b.LegalName, "status": status, "reason": reason}, true); err != nil {
		return err
	}
	return tx.Audit("credit.auto_"+strings.ReplaceAll(status, " ", "_"), "business", businessID.String(), map[string]any{"reason": reason})
}

// devInvoiceRoutes lets tests age an invoice and run dunning now (development only).
func (s *Service) devInvoiceRoutes(r *kit.Routes) {
	if !s.d.Cfg.IsDevelopment() {
		return
	}
	r.Gin.POST("/dev/invoices/:number/age/:days", func(c *gin.Context) {
		days, err := strconv.Atoi(c.Param("days"))
		inv, ierr := s.d.Q.B2BInvoiceByNumber(c.Request.Context(), c.Param("number"))
		if err != nil || ierr != nil || days < 0 || days > 400 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "use /dev/invoices/{number}/age/{days 0-400}"})
			return
		}
		if err := s.d.Q.B2BDevBackdateInvoice(c.Request.Context(), store.B2BDevBackdateInvoiceParams{ID: inv.ID, Days: int32(days)}); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		if err := s.Dunning(c.Request.Context()); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"dunning": true})
	})
}
