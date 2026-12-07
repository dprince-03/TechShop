package payments

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/dprince-03/techshop/backend/internal/platform/httpx"
	"github.com/dprince-03/techshop/backend/internal/platform/uow"
	"github.com/dprince-03/techshop/backend/internal/store"
)

// Business money (docs/plan.md 2026-12-07, M6 slice 5). Businesses pay invoices by card or a
// one-time transfer (a payment row with invoice_id), or by transfer into their permanent
// reserved account (no payment row: a deposit event). Either way the money is handed to the
// b2b module, which records a receipt, allocates it to invoices and posts the ledger.

// InvoicePort is how payments reaches the b2b module (set at wiring; avoids an import cycle).
type InvoicePort interface {
	// InvoicePayer returns who pays an invoice, for the provider's checkout.
	InvoicePayer(ctx context.Context, q *store.Queries, invoiceID uuid.UUID) (InvoicePayer, error)
	// Receive records money from a business.
	Receive(ctx context.Context, tx *uow.Tx, r Receipt) error
	// CreditNote applies a refund of a pay-on-account order to the order's invoice (or holds
	// it on the business's account). The ledger side is posted by payments.
	CreditNote(ctx context.Context, tx *uow.Tx, orderID, refundID uuid.UUID, amount int64) error
}

// InvoicePayer is the business paying an invoice.
type InvoicePayer struct {
	Number string
	Email  string
	Phone  string
}

// Receipt is money a business paid. InvoiceID names the invoice it was paid against (card or
// one-time transfer); deposits into a reserved account name none and carry the narration.
// RecordedBy marks a payment finance recorded by hand; RefundID marks a credit note.
type Receipt struct {
	BusinessID        uuid.UUID
	InvoiceID         *uuid.UUID
	PaymentID         *uuid.UUID
	RefundID          *uuid.UUID
	RecordedBy        *uuid.UUID
	ReceivedAt        *time.Time
	Note              string
	Provider          string
	ProviderReference string
	AmountKobo        int64
	Narration         string
}

// ReservedAccounts is implemented by providers that issue permanent accounts (Monnify).
type ReservedAccounts interface {
	CreateReserved(ctx context.Context, r ReservedRequest) (ReservedAccount, error)
	// VerifyDeposit asks the provider about a deposit (webhooks are never trusted alone).
	VerifyDeposit(ctx context.Context, transactionReference string) (Deposit, error)
}

// ReservedRequest opens a permanent account for a business. BVN or NIN is a director's,
// required by the provider; it is passed through and never stored.
type ReservedRequest struct {
	AccountReference string
	AccountName      string
	Email            string
	BVN              string
	NIN              string
}

// ReservedAccount is the account the provider issued.
type ReservedAccount struct {
	AccountNumber string
	BankName      string
}

// Deposit is a verified transfer into a reserved account.
type Deposit struct {
	AccountReference string
	Status           string // success | pending | failed
	AmountKobo       int64
	Currency         string
	Narration        string
}

// ReservedProvider is the provider that issues business accounts.
const ReservedProvider = "moniepoint"

// InvoiceIntent creates a payment for (part of) an invoice inside the caller's transaction.
func (s *Service) InvoiceIntent(ctx context.Context, tx *uow.Tx, invoiceID uuid.UUID, amount int64, provider string) (store.PaymentsPayment, error) {
	if provider == StoreCredit || provider == OnAccount || !contains(s.Providers(ctx), provider) {
		return store.PaymentsPayment{}, httpx.Invalid("provider_unavailable", "That payment method isn't available right now; please choose another.")
	}
	ttl := s.d.Cfg.OrderPaymentTTL
	if provider == ReservedProvider {
		ttl = s.d.Cfg.TransferAccountTTL
	}
	exp := time.Now().Add(ttl)
	p, err := tx.Q.PaymentsCreate(ctx, store.PaymentsCreateParams{InvoiceID: &invoiceID, Provider: provider, IdempotencyKey: "invoice:" + invoiceID.String() + ":" + uuid.NewString(),
		AmountKobo: amount, ExpiresAt: &exp})
	return p, httpx.DB(err, "payment")
}

// applyInvoice settles a verified invoice payment. Transfers may be short or over (the
// difference stays on the business's account); a card amount must match.
func (s *Service) applyInvoice(ctx context.Context, tx *uow.Tx, p store.PaymentsPayment, v VerifyResult) error {
	if derefStr(p.Channel) != "bank_transfer" && v.AmountKobo != p.AmountKobo {
		return s.review(ctx, tx, p, v, "invoice payment amount differs from the charge")
	}
	if v.AmountKobo <= 0 {
		return nil
	}
	p, err := tx.Q.PaymentsSetStatus(ctx, store.PaymentsSetStatusParams{ID: p.ID, Status: "succeeded", ProviderStatus: &v.Status, FeesKobo: nonZero(v.FeesKobo)})
	if err != nil {
		return err
	}
	if s.Invoices == nil {
		return errors.New("payments: no invoice port wired")
	}
	return s.Invoices.Receive(ctx, tx, Receipt{InvoiceID: p.InvoiceID, PaymentID: &p.ID, Provider: p.Provider, ProviderReference: derefStr(p.ProviderReference),
		AmountKobo: v.AmountKobo})
}

// creditNote turns an approved refund of a pay-on-account order into a credit note.
func (s *Service) creditNote(ctx context.Context, tx *uow.Tx, r store.PaymentsRefund) error {
	o, err := tx.Q.SalesGetOrder(ctx, r.OrderID)
	if err != nil {
		return err
	}
	if o.BusinessID == nil || s.Invoices == nil {
		return errors.New("payments: on-account refund without a business or invoice port")
	}
	if err := s.ledger.RefundCredited(ctx, tx, r.ID, *o.BusinessID, r.AmountKobo); err != nil {
		return err
	}
	return s.Invoices.CreditNote(ctx, tx, r.OrderID, r.ID, r.AmountKobo)
}

// invoicePaymentGrace is how long after its window an unpaid invoice payment is still checked
// (a transfer sent just before expiry can arrive late). Orders expire through sales instead.
const invoicePaymentGrace = time.Hour

// expireInvoicePayment cancels an invoice payment nobody completed. The invoice is unaffected;
// the business can start another payment.
func (s *Service) expireInvoicePayment(ctx context.Context, paymentID uuid.UUID) error {
	return s.d.Runner.Run(ctx, func(tx *uow.Tx) error {
		p, err := tx.Q.PaymentsGetForUpdate(ctx, paymentID)
		if err != nil || terminal(p.Status) {
			return err
		}
		why := "payment window expired"
		_, err = tx.Q.PaymentsSetStatus(ctx, store.PaymentsSetStatusParams{ID: p.ID, Status: "cancelled", FailureReason: &why})
		return err
	})
}

// payerFor returns the email, phone and return address the provider needs for a payment.
func (s *Service) payerFor(ctx context.Context, p store.PaymentsPayment) (email, phone, callback string, err error) {
	if p.InvoiceID != nil {
		if s.Invoices == nil {
			return "", "", "", errors.New("payments: no invoice port wired")
		}
		who, err := s.Invoices.InvoicePayer(ctx, s.d.Q, *p.InvoiceID)
		return who.Email, who.Phone, strings.TrimRight(s.d.Cfg.WholesaleAppURL, "/") + "/account/invoices/" + who.Number, err
	}
	o, err := s.d.Q.PaymentsOrderWithCustomer(ctx, *p.OrderID)
	if err != nil {
		return "", "", "", err
	}
	if o.CustomerEmail != nil {
		email = *o.CustomerEmail
	} else if o.CustomerPhone != nil {
		// Providers require an email; customers who sign in by phone get a non-deliverable alias.
		email = strings.TrimPrefix(*o.CustomerPhone, "+") + "@customers.techshop.ng"
	}
	return email, derefStr(o.CustomerPhone), s.d.Cfg.PaymentCallbackURL + "?order=" + o.OrderNumber, nil
}

// OpenReserved asks the provider for a business's permanent account (network call; the caller
// stores the result).
func (s *Service) OpenReserved(ctx context.Context, r ReservedRequest) (ReservedAccount, error) {
	prov, ok := s.providers[ReservedProvider].(ReservedAccounts)
	if !ok {
		return ReservedAccount{}, httpx.E(503, "reserved_unavailable", "Business bank accounts aren't available right now. Pay invoices by card or transfer for now.")
	}
	return prov.CreateReserved(ctx, r)
}

// SaveReserved stores the issued account.
func (s *Service) SaveReserved(ctx context.Context, tx *uow.Tx, businessID uuid.UUID, ref string, a ReservedAccount) (store.PaymentsVirtualAccount, error) {
	va, err := tx.Q.PaymentsCreateReservedAccount(ctx, store.PaymentsCreateReservedAccountParams{Provider: ReservedProvider, AccountNumber: a.AccountNumber,
		BankName: a.BankName, BusinessID: &businessID, AccountReference: &ref})
	return va, httpx.DB(err, "reserved account")
}

// processDeposit handles a deposit webhook: verify with the provider, then hand the money to
// b2b against the account's business. Unknown accounts are recorded for finance to look at.
func (s *Service) processDeposit(ctx context.Context, ev store.PaymentsPaymentEvent) error {
	prov, ok := s.providers[ev.Provider].(ReservedAccounts)
	if !ok {
		return s.d.Q.PaymentsMarkEventProcessed(ctx, store.PaymentsMarkEventProcessedParams{ID: ev.ID})
	}
	ref, err := s.webhookReference(ev.Provider, ev.Payload)
	if err != nil {
		return err
	}
	d, err := prov.VerifyDeposit(ctx, ref) // network: outside the transaction
	if err != nil {
		_, _ = s.d.Q.PaymentsRecordFailure(ctx, ev.Provider)
		return err
	}
	if d.Status == "pending" {
		return errors.New("deposit still pending at the provider") // retried by the job
	}
	return s.d.Runner.Run(ctx, func(tx *uow.Tx) error {
		done := func() error {
			return tx.Q.PaymentsMarkEventProcessed(ctx, store.PaymentsMarkEventProcessedParams{ID: ev.ID})
		}
		if d.Status != "success" || d.AmountKobo <= 0 {
			return done()
		}
		va, err := tx.Q.PaymentsReservedAccountByReference(ctx, &d.AccountReference)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && va.BusinessID == nil) {
			detail, _ := json.Marshal(map[string]any{"accountReference": d.AccountReference, "reference": ref})
			if _, err := tx.Q.PaymentsCreateException(ctx, store.PaymentsCreateExceptionParams{Kind: "unmatched_deposit", Provider: &ev.Provider, Reference: &ref,
				AmountKobo: &d.AmountKobo, Detail: "Deposit into an unknown reserved account: " + string(detail)}); err != nil {
				return err
			}
			return done()
		}
		if err != nil {
			return err
		}
		if d.Currency != "" && d.Currency != "NGN" {
			if _, err := tx.Q.PaymentsCreateException(ctx, store.PaymentsCreateExceptionParams{Kind: "amount_mismatch", Provider: &ev.Provider, Reference: &ref,
				AmountKobo: &d.AmountKobo, Detail: "Deposit in " + d.Currency}); err != nil {
				return err
			}
			return done()
		}
		if err := tx.Q.PaymentsAddReceived(ctx, store.PaymentsAddReceivedParams{ID: va.ID, ReceivedKobo: d.AmountKobo}); err != nil {
			return err
		}
		if err := s.Invoices.Receive(ctx, tx, Receipt{BusinessID: *va.BusinessID, Provider: ev.Provider, ProviderReference: ref, AmountKobo: d.AmountKobo,
			Narration: d.Narration}); err != nil {
			return err
		}
		return done()
	})
}

// ---- Fake provider: reserved accounts

// FakeDeposits returns the deposit a fake provider reported for a transaction reference.
type FakeDeposits func(ctx context.Context, provider, reference string) (Deposit, error)

// CreateReserved implements ReservedAccounts for the fake provider: a deterministic account.
func (f *Fake) CreateReserved(_ context.Context, r ReservedRequest) (ReservedAccount, error) {
	if r.BVN == "" && r.NIN == "" {
		return ReservedAccount{}, errors.New("fake reserved account: BVN or NIN required")
	}
	n := uint64(0)
	for _, b := range []byte(r.AccountReference) {
		n = n*31 + uint64(b)
	}
	return ReservedAccount{AccountNumber: fmt.Sprintf("98%08d", n%100000000), BankName: "Moniepoint MFB (test)"}, nil
}

// VerifyDeposit implements ReservedAccounts from the deposit event the fake sent.
func (f *Fake) VerifyDeposit(ctx context.Context, reference string) (Deposit, error) {
	if f.deposits == nil {
		return Deposit{Status: "pending"}, nil
	}
	return f.deposits(ctx, f.name, reference)
}

func (s *Service) fakeDeposit(ctx context.Context, provider, reference string) (Deposit, error) {
	payload, err := s.d.Q.PaymentsFakeLatestDeposit(ctx, store.PaymentsFakeLatestDepositParams{Provider: provider, Reference: reference})
	if errors.Is(err, pgx.ErrNoRows) {
		return Deposit{Status: "pending"}, nil
	}
	if err != nil {
		return Deposit{}, err
	}
	var e paystackEvent
	if err := json.Unmarshal(payload, &e); err != nil {
		return Deposit{}, err
	}
	return Deposit{AccountReference: e.Data.AccountReference, Status: e.Data.Status, AmountKobo: e.Data.Amount, Currency: e.Data.Currency, Narration: e.Data.Narration}, nil
}
