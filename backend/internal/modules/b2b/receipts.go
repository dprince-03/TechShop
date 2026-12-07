package b2b

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/dprince-03/techshop/backend/internal/modules/ledger"
	"github.com/dprince-03/techshop/backend/internal/modules/payments"
	"github.com/dprince-03/techshop/backend/internal/modules/sales"
	"github.com/dprince-03/techshop/backend/internal/platform/httpx"
	"github.com/dprince-03/techshop/backend/internal/platform/uow"
	"github.com/dprince-03/techshop/backend/internal/store"
	"github.com/dprince-03/techshop/backend/pkg/money"
)

// Money from businesses (docs/plan.md 2026-12-07, slice 5). Every payment becomes a receipt:
// card and one-time transfers name their invoice; deposits into the business's reserved
// account are matched by an invoice number in the narration, otherwise oldest invoice first.
// Whatever is left stays on account and pays the next invoice. Ledger: Dr provider clearing,
// Cr the business's receivable.

// invoiceRef finds invoice numbers people type into transfer narrations ("inv 000123", "INV-000123").
var invoiceRef = regexp.MustCompile(`(?i)\bINV[\s\-_]?0*([0-9]{1,10})\b`)

// InvoicePayer implements payments.InvoicePort.
func (s *Service) InvoicePayer(ctx context.Context, q *store.Queries, invoiceID uuid.UUID) (payments.InvoicePayer, error) {
	inv, err := q.B2BInvoiceGet(ctx, invoiceID)
	if err != nil {
		return payments.InvoicePayer{}, err
	}
	b, err := q.B2BGetBusiness(ctx, inv.BusinessID)
	if err != nil {
		return payments.InvoicePayer{}, err
	}
	return payments.InvoicePayer{Number: inv.InvoiceNumber, Email: deref(b.Email), Phone: deref(b.Phone)}, nil
}

// Receive implements payments.InvoicePort: record the receipt once, post it, allocate it.
func (s *Service) Receive(ctx context.Context, tx *uow.Tx, r payments.Receipt) error {
	_, err := s.receive(ctx, tx, r)
	return err
}

// receive records a receipt and returns it (zero value when it was already recorded).
// Ledger: money in is Dr provider clearing (or the bank account for payments recorded by
// hand), Cr the receivable. Credit notes are posted by payments with the refund.
func (s *Service) receive(ctx context.Context, tx *uow.Tx, r payments.Receipt) (store.B2bReceipt, error) {
	source, debit, template := "reserved_account", ledger.Clearing(r.Provider), "payment_received"
	switch {
	case r.RefundID != nil:
		source, debit, template = "credit_note", "", "credit_note_issued"
	case r.RecordedBy != nil:
		source, debit = "manual", ledger.BankOperating
	case r.PaymentID != nil:
		source = "payment"
	}
	if r.InvoiceID != nil {
		inv, err := tx.Q.B2BInvoiceGet(ctx, *r.InvoiceID)
		if err != nil {
			return store.B2bReceipt{}, err
		}
		r.BusinessID = inv.BusinessID
	}
	rc, err := tx.Q.B2BCreateReceipt(ctx, store.B2BCreateReceiptParams{BusinessID: r.BusinessID, Source: source, PaymentID: r.PaymentID, Provider: r.Provider,
		ProviderReference: r.ProviderReference, AmountKobo: r.AmountKobo, Narration: optional(r.Narration), RefundID: r.RefundID, RecordedBy: r.RecordedBy,
		Note: optional(r.Note), ReceivedAt: r.ReceivedAt})
	if errors.Is(err, pgx.ErrNoRows) {
		return store.B2bReceipt{}, nil // already received (event retried)
	}
	if err != nil {
		return store.B2bReceipt{}, err
	}
	if debit != "" {
		if _, _, err := s.ledger.Post(ctx, tx, ledger.Journal{Key: "receipt:" + rc.ID.String(), Kind: "receipt", RefType: "receipt", RefID: rc.ID, PostedBy: r.RecordedBy,
			Memo:  "Payment from business (" + r.Provider + ")",
			Lines: []ledger.Line{{Code: debit, Amount: r.AmountKobo}, {Code: ledger.Receivable(r.BusinessID), Amount: -r.AmountKobo}}}); err != nil {
			return store.B2bReceipt{}, err
		}
	}
	paid, err := s.allocate(ctx, tx, r.BusinessID, r.InvoiceID, r.Narration)
	if err != nil {
		return store.B2bReceipt{}, err
	}
	b, err := tx.Q.B2BGetBusiness(ctx, r.BusinessID)
	if err != nil {
		return store.B2bReceipt{}, err
	}
	data := map[string]any{"amount": money.Format(r.AmountKobo), "business": b.LegalName, "invoices": strings.Join(paid, ", ")}
	if len(paid) == 0 {
		data["invoices"] = "your account (it will pay your next invoice)"
	}
	if err := s.tellAdmins(ctx, tx, b, template, "receipt:"+rc.ID.String(), data, true); err != nil {
		return store.B2bReceipt{}, err
	}
	if err := s.releaseHolds(ctx, tx); err != nil {
		return store.B2bReceipt{}, err
	}
	return rc, tx.Audit("receipt.recorded", "business", r.BusinessID.String(), map[string]any{"receipt": rc.ID, "amountKobo": r.AmountKobo, "source": source})
}

// CreditNote implements payments.InvoicePort: the refund pays down the order's invoice first;
// what it doesn't cover stays on the business's account. A voided invoice was never owed, so
// there is nothing to credit (the ledger entry by payments already cancels the receivable).
func (s *Service) CreditNote(ctx context.Context, tx *uow.Tx, orderID, refundID uuid.UUID, amount int64) error {
	o, err := tx.Q.SalesGetOrder(ctx, orderID)
	if err != nil {
		return err
	}
	if o.BusinessID == nil {
		return errors.New("b2b: credit note for an order without a business")
	}
	r := payments.Receipt{BusinessID: *o.BusinessID, RefundID: &refundID, Provider: "credit_note", ProviderReference: refundID.String(), AmountKobo: amount,
		Note: "Credit note for order " + o.OrderNumber}
	inv, err := tx.Q.B2BInvoiceForOrder(ctx, orderID)
	switch {
	case err == nil && inv.Status == "void":
		return tx.Audit("credit_note.void_invoice", "business", o.BusinessID.String(), map[string]any{"refund": refundID, "invoice": inv.InvoiceNumber})
	case err == nil:
		r.InvoiceID = &inv.ID
	case !errors.Is(err, pgx.ErrNoRows):
		return err
	}
	_, err = s.receive(ctx, tx, r)
	return err
}

// allocate spends a business's unapplied receipts on its open invoices: the named invoice first
// (the payment's own, or numbers in the narration), then oldest first. It returns the invoice
// numbers paid into.
func (s *Service) allocate(ctx context.Context, tx *uow.Tx, businessID uuid.UUID, named *uuid.UUID, narration string) ([]string, error) {
	receipts, err := tx.Q.B2BUnappliedReceipts(ctx, businessID)
	if err != nil || len(receipts) == 0 {
		return nil, err
	}
	invs, err := tx.Q.B2BOpenInvoicesForUpdate(ctx, businessID)
	if err != nil {
		return nil, err
	}
	invs = orderForAllocation(invs, named, narration)
	var touched []string
	ri := 0
	for _, inv := range invs {
		due := inv.TotalKobo - inv.AmountPaidKobo
		for due > 0 && ri < len(receipts) {
			rc := &receipts[ri]
			amt := min(due, rc.UnappliedKobo)
			if _, err := tx.Q.B2BApplyToInvoice(ctx, store.B2BApplyToInvoiceParams{ID: inv.ID, Amount: amt}); err != nil {
				return nil, err
			}
			if err := tx.Q.B2BAddAllocation(ctx, store.B2BAddAllocationParams{ReceiptID: rc.ID, InvoiceID: inv.ID, AmountKobo: amt}); err != nil {
				return nil, err
			}
			rc.UnappliedKobo -= amt
			due -= amt
			if err := tx.Q.B2BSetUnapplied(ctx, store.B2BSetUnappliedParams{ID: rc.ID, UnappliedKobo: rc.UnappliedKobo}); err != nil {
				return nil, err
			}
			if rc.UnappliedKobo == 0 {
				ri++
			}
			if len(touched) == 0 || touched[len(touched)-1] != inv.InvoiceNumber {
				touched = append(touched, inv.InvoiceNumber)
			}
		}
		if ri == len(receipts) {
			break
		}
	}
	return touched, nil
}

// orderForAllocation puts the named invoice, then invoices named in the narration, ahead of
// the rest (which stay oldest first).
func orderForAllocation(invs []store.FinanceInvoice, named *uuid.UUID, narration string) []store.FinanceInvoice {
	wanted := map[string]bool{}
	for _, m := range invoiceRef.FindAllStringSubmatch(narration, -1) {
		wanted[strings.TrimLeft(m[1], "0")] = true
	}
	rank := func(inv store.FinanceInvoice) int {
		switch {
		case named != nil && inv.ID == *named:
			return 0
		case wanted[strings.TrimLeft(strings.TrimPrefix(inv.InvoiceNumber, "INV-"), "0")]:
			return 1
		}
		return 2
	}
	out := make([]store.FinanceInvoice, 0, len(invs))
	for r := 0; r <= 2; r++ {
		for _, inv := range invs {
			if rank(inv) == r {
				out = append(out, inv)
			}
		}
	}
	return out
}

// releaseHolds lifts automatic credit holds that no longer apply (after a payment).
func (s *Service) releaseHolds(ctx context.Context, tx *uow.Tx) error {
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
}

// ---- Paying an invoice

// InvoicePayment pays (part of) an invoice by card or one-time transfer.
type InvoicePayment struct {
	Provider   string `json:"provider" enum:"paystack,moniepoint,opay"`
	AmountKobo int64  `json:"amountKobo,omitempty" minimum:"0" doc:"Leave out to pay the balance"`
}

// PayInvoice starts a payment for an invoice; the action says where to pay.
func (s *Service) PayInvoice(ctx context.Context, businessID uuid.UUID, number string, in InvoicePayment) (sales.PaymentAction, error) {
	var paymentID uuid.UUID
	err := s.inBusiness(ctx, businessID, anyRole, false, func(tx *uow.Tx, _ store.B2bBusiness, _ member) error {
		r, err := tx.Q.B2BInvoiceByNumber(ctx, strings.ToUpper(strings.TrimSpace(number)))
		if err != nil || r.BusinessID != businessID {
			return httpx.NotFound("Invoice")
		}
		balance := r.TotalKobo - r.AmountPaidKobo
		if r.Status == "paid" || r.Status == "void" || r.Status == "written_off" || balance <= 0 {
			return httpx.Conflict("nothing_due", "Nothing is due on this invoice.")
		}
		amount := in.AmountKobo
		if amount == 0 {
			amount = balance
		}
		if amount < 100 || amount > balance {
			return httpx.Invalid("invalid_amount", "Pay between ₦1 and the balance ("+money.Format(balance)+").")
		}
		p, err := s.pay.InvoiceIntent(ctx, tx, r.ID, amount, in.Provider)
		paymentID = p.ID
		return err
	})
	if err != nil {
		return sales.PaymentAction{}, err
	}
	return s.pay.Open(ctx, paymentID)
}

// Receipts lists money received from the business.
type ReceiptRow struct {
	ID          uuid.UUID `json:"id"`
	Source      string    `json:"source" enum:"payment,reserved_account,manual,credit_note" doc:"credit_note: a refund on an on-account order"`
	Provider    string    `json:"provider"`
	AmountKobo  int64     `json:"amountKobo"`
	OnAccount   int64     `json:"onAccountKobo" doc:"Not yet applied to an invoice"`
	Narration   *string   `json:"narration,omitempty"`
	Note        *string   `json:"note,omitempty"`
	Invoices    string    `json:"invoices,omitempty" doc:"Invoices it paid"`
	ReceivedAt  time.Time `json:"receivedAt"`
	ProviderRef string    `json:"providerReference"`
}

// BusinessReceipts lists the business's receipts.
func (s *Service) BusinessReceipts(ctx context.Context, businessID uuid.UUID) ([]ReceiptRow, error) {
	var out []ReceiptRow
	err := s.inBusiness(ctx, businessID, anyRole, false, func(tx *uow.Tx, _ store.B2bBusiness, _ member) error {
		var err error
		out, err = receipts(ctx, tx.Q, businessID)
		return err
	})
	return out, err
}

func receipts(ctx context.Context, q *store.Queries, businessID uuid.UUID) ([]ReceiptRow, error) {
	rows, err := q.B2BReceipts(ctx, businessID)
	out := make([]ReceiptRow, len(rows))
	for i, r := range rows {
		out[i] = ReceiptRow{ID: r.ID, Source: r.Source, Provider: r.Provider, AmountKobo: r.AmountKobo, OnAccount: r.UnappliedKobo, Narration: r.Narration, Note: r.Note,
			Invoices: r.Invoices, ReceivedAt: r.ReceivedAt, ProviderRef: r.ProviderReference}
	}
	return out, err
}

// ---- Reserved account

// ReservedAccountView is the business's permanent transfer account.
type ReservedAccountView struct {
	AccountNumber string    `json:"accountNumber"`
	BankName      string    `json:"bankName"`
	AccountName   string    `json:"accountName"`
	CreatedAt     time.Time `json:"createdAt"`
	Hint          string    `json:"hint"`
}

const reservedHint = "Transfer any amount, any time. Put the invoice number (e.g. INV-000123) in the narration to pay that invoice; otherwise your oldest invoice is paid first."

// ReservedAccount returns the business's account, or nil if it has none.
func (s *Service) ReservedAccount(ctx context.Context, businessID uuid.UUID) (*ReservedAccountView, error) {
	var out *ReservedAccountView
	err := s.inBusiness(ctx, businessID, anyRole, false, func(tx *uow.Tx, b store.B2bBusiness, _ member) error {
		va, err := tx.Q.PaymentsReservedAccountForBusiness(ctx, &businessID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		out = &ReservedAccountView{AccountNumber: va.AccountNumber, BankName: va.BankName, AccountName: b.LegalName, CreatedAt: va.CreatedAt, Hint: reservedHint}
		return nil
	})
	return out, err
}

// ReservedAccountRequest carries a director's BVN or NIN (the provider requires one). It is
// sent to the provider and never stored or logged.
type ReservedAccountRequest struct {
	BVN string `json:"bvn,omitempty" pattern:"^([0-9]{11})?$" doc:"A director's BVN (11 digits)"`
	NIN string `json:"nin,omitempty" pattern:"^([0-9]{11})?$" doc:"Or a director's NIN (11 digits)"`
}

// OpenReservedAccount gets the business a permanent account (admins with an authenticator).
func (s *Service) OpenReservedAccount(ctx context.Context, businessID uuid.UUID, in ReservedAccountRequest) (*ReservedAccountView, error) {
	if in.BVN == "" && in.NIN == "" {
		return nil, httpx.Invalid("bvn_or_nin_required", "Give a director's BVN or NIN; the bank needs one to open the account.")
	}
	var b store.B2bBusiness
	err := s.inBusiness(ctx, businessID, adminRoles, true, func(tx *uow.Tx, bb store.B2bBusiness, _ member) error {
		if err := activeOnly(bb); err != nil {
			return err
		}
		if _, err := tx.Q.PaymentsReservedAccountForBusiness(ctx, &businessID); err == nil {
			return httpx.Conflict("account_exists", "Your business already has a transfer account.")
		}
		b = bb
		return nil
	})
	if err != nil {
		return nil, err
	}
	ref := "TSB-" + businessID.String()
	acct, err := s.pay.OpenReserved(ctx, payments.ReservedRequest{AccountReference: ref, AccountName: b.LegalName, Email: deref(b.Email), BVN: in.BVN, NIN: in.NIN})
	if err != nil {
		var he *httpx.Problem
		if errors.As(err, &he) {
			return nil, err
		}
		s.d.Logger.Warn("reserved account request failed", "business", businessID, "error", err.Error())
		return nil, httpx.E(502, "reserved_failed", "The bank couldn't open the account. Check the BVN or NIN and try again.")
	}
	err = s.d.Runner.Run(ctx, func(tx *uow.Tx) error {
		if _, err := s.pay.SaveReserved(ctx, tx, businessID, ref, acct); err != nil {
			return err
		}
		return tx.Audit("reserved_account.opened", "business", businessID.String(), map[string]any{"bank": acct.BankName, "idType": map[bool]string{true: "bvn", false: "nin"}[in.BVN != ""]})
	})
	if err != nil {
		return nil, err
	}
	return s.ReservedAccount(ctx, businessID)
}

// ---- Payments finance records by hand

// ManualPayment is a cheque or direct bank transfer finance has seen arrive in the bank.
type ManualPayment struct {
	Method        string `json:"method" enum:"bank_transfer,cheque"`
	Reference     string `json:"reference" minLength:"3" maxLength:"60" doc:"Bank transaction reference or cheque number, as on the bank statement"`
	AmountKobo    int64  `json:"amountKobo" minimum:"100"`
	ReceivedOn    string `json:"receivedOn" format:"date" doc:"The date the money cleared (Lagos)"`
	InvoiceNumber string `json:"invoiceNumber,omitempty" maxLength:"30" doc:"Pay this invoice first; otherwise oldest first"`
	Note          string `json:"note,omitempty" maxLength:"300"`
}

// maxBackdate is how far back a cleared payment may be dated (older ones go through finance
// adjustments instead).
const maxBackdate = 90 * 24 * time.Hour

// RecordPayment records a payment that reached TechShop's bank outside the payment providers.
// Record it only once the money has cleared: a bounced cheque would otherwise lift a credit hold.
func (s *Service) RecordPayment(ctx context.Context, businessID uuid.UUID, in ManualPayment) (ReceiptRow, error) {
	p := httpx.MustPrincipal(ctx)
	day, err := time.ParseInLocation(time.DateOnly, in.ReceivedOn, lagos)
	if err != nil || day.After(time.Now()) || time.Since(day) > maxBackdate {
		return ReceiptRow{}, httpx.Invalid("invalid_date", "Use the date the money cleared: today or within the last 90 days.")
	}
	ref := strings.ToUpper(strings.Join(strings.Fields(in.Reference), " "))
	var out ReceiptRow
	err = s.d.Runner.Run(ctx, func(tx *uow.Tx) error {
		b, err := tx.Q.B2BGetBusiness(ctx, businessID)
		if err != nil {
			return httpx.NotFound("Business")
		}
		if b.Status != "active" && b.Status != "suspended" {
			return httpx.Conflict("not_active", "Only verified businesses have invoices to pay.")
		}
		if _, err := tx.Q.B2BReceiptByReference(ctx, store.B2BReceiptByReferenceParams{Provider: in.Method, ProviderReference: ref}); err == nil {
			return httpx.Conflict("duplicate_reference", "A payment with this reference is already recorded.")
		}
		r := payments.Receipt{BusinessID: businessID, Provider: in.Method, ProviderReference: ref, AmountKobo: in.AmountKobo, RecordedBy: &p.UserID,
			ReceivedAt: &day, Note: in.Note}
		if in.InvoiceNumber != "" {
			inv, err := tx.Q.B2BInvoiceByNumber(ctx, strings.ToUpper(strings.TrimSpace(in.InvoiceNumber)))
			if err != nil || inv.BusinessID != businessID {
				return httpx.Invalid("unknown_invoice", "That invoice doesn't belong to this business.")
			}
			r.InvoiceID = &inv.ID
		}
		rc, err := s.receive(ctx, tx, r)
		if err != nil {
			return err
		}
		rows, err := receipts(ctx, tx.Q, businessID)
		for _, x := range rows {
			if x.ID == rc.ID {
				out = x
			}
		}
		return err
	})
	return out, err
}
