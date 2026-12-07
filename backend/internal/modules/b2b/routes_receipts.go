package b2b

import (
	"context"
	"net/http"

	"github.com/google/uuid"

	"github.com/dprince-03/techshop/backend/internal/modules/sales"
	"github.com/dprince-03/techshop/backend/internal/platform/auth"
	"github.com/dprince-03/techshop/backend/internal/platform/httpx"
	"github.com/dprince-03/techshop/backend/internal/platform/idempotency"
	"github.com/dprince-03/techshop/backend/internal/platform/kit"
)

type paymentActionOut struct {
	Replayed bool `header:"Idempotent-Replayed"`
	Body     *sales.PaymentAction
}

type reservedOut struct{ Body *ReservedAccountView }

func (s *Service) receiptRoutes(r *kit.Routes) {
	g := r.Public
	op := func(o httpx.Op) httpx.Op { o.Tag = "Business"; o.Auth = buyers; return o }
	httpx.Register(g, op(httpx.Op{ID: "payInvoice", Method: http.MethodPost, Path: "/api/v1/business/{businessId}/invoices/{number}/payments", Status: 201,
		Summary: "Pay (part of) an invoice by card or one-time transfer (idempotent)"}),
		func(ctx context.Context, in *struct {
			BusinessID uuid.UUID `path:"businessId"`
			Number     string    `path:"number" maxLength:"30"`
			Key        string    `header:"Idempotency-Key" required:"true"`
			Body       InvoicePayment
		}) (*paymentActionOut, error) {
			p := httpx.MustPrincipal(ctx)
			path := "/api/v1/business/" + in.BusinessID.String() + "/invoices/" + in.Number + "/payments"
			out, replayed, err := idempotency.Do(ctx, s.d.Idem, "b2b.invoice_pay", in.Key, &p.UserID, http.MethodPost, path, in.Body, func() (*sales.PaymentAction, error) {
				a, err := s.PayInvoice(ctx, in.BusinessID, in.Number, in.Body)
				return &a, err
			})
			if err != nil {
				return nil, err
			}
			return &paymentActionOut{replayed, out}, nil
		})
	httpx.Register(g, op(httpx.Op{ID: "businessReceipts", Method: http.MethodGet, Path: "/api/v1/business/{businessId}/receipts",
		Summary: "Payments received and the invoices they paid"}),
		func(ctx context.Context, in *bizPath) (*struct{ Body []ReceiptRow }, error) {
			out, err := s.BusinessReceipts(ctx, in.BusinessID)
			return &struct{ Body []ReceiptRow }{out}, err
		})
	httpx.Register(g, op(httpx.Op{ID: "businessReservedAccount", Method: http.MethodGet, Path: "/api/v1/business/{businessId}/transfer-account",
		Summary: "The business's permanent transfer account (null until opened)"}),
		func(ctx context.Context, in *bizPath) (*reservedOut, error) {
			out, err := s.ReservedAccount(ctx, in.BusinessID)
			return &reservedOut{out}, err
		})
	httpx.Register(g, op(httpx.Op{ID: "openReservedAccount", Method: http.MethodPost, Path: "/api/v1/business/{businessId}/transfer-account", Status: 201,
		Summary: "Open a permanent transfer account (admins with an authenticator; the BVN/NIN is not stored)"}),
		func(ctx context.Context, in *struct {
			BusinessID uuid.UUID `path:"businessId"`
			Body       ReservedAccountRequest
		}) (*reservedOut, error) {
			out, err := s.OpenReservedAccount(ctx, in.BusinessID, in.Body)
			return &reservedOut{out}, err
		})

	httpx.Register(g, httpx.Op{ID: "recordBusinessPayment", Method: http.MethodPost, Path: "/api/v1/staff/b2b/businesses/{businessId}/receipts", Status: 201,
		Tag: "Staff · B2B", Auth: []string{auth.AudStaff}, Perm: "business.payments_record",
		Summary: "Record a cleared cheque or direct bank transfer (the reference must be unique)"},
		func(ctx context.Context, in *struct {
			BusinessID uuid.UUID `path:"businessId"`
			Body       ManualPayment
		}) (*struct{ Body ReceiptRow }, error) {
			out, err := s.RecordPayment(ctx, in.BusinessID, in.Body)
			return &struct{ Body ReceiptRow }{out}, err
		})
	httpx.Register(g, httpx.Op{ID: "staffBusinessReceipts", Method: http.MethodGet, Path: "/api/v1/staff/b2b/businesses/{businessId}/receipts",
		Tag: "Staff · B2B", Auth: []string{auth.AudStaff}, Perm: "business.view", Summary: "Payments received from a business"},
		func(ctx context.Context, in *bizPath) (*struct{ Body []ReceiptRow }, error) {
			out, err := receipts(ctx, s.d.Q, in.BusinessID)
			return &struct{ Body []ReceiptRow }{out}, err
		})
}
