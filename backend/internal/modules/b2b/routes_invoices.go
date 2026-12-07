package b2b

import (
	"context"
	"net/http"

	"github.com/google/uuid"

	"github.com/dprince-03/techshop/backend/internal/platform/auth"
	"github.com/dprince-03/techshop/backend/internal/platform/httpx"
	"github.com/dprince-03/techshop/backend/internal/platform/kit"
)

type invoiceOut struct{ Body Invoice }

// pdfOut is a PDF download. Invoices are private: never cached by shared caches.
type pdfOut struct {
	ContentType        string `header:"Content-Type"`
	ContentDisposition string `header:"Content-Disposition"`
	CacheControl       string `header:"Cache-Control"`
	Body               []byte
}

func pdf(name string, b []byte, err error) (*pdfOut, error) {
	if err != nil {
		return nil, err
	}
	return &pdfOut{ContentType: "application/pdf", ContentDisposition: `attachment; filename="` + name + `.pdf"`, CacheControl: "private, no-store", Body: b}, nil
}

func (s *Service) invoiceRoutes(r *kit.Routes) {
	g := r.Public
	op := func(o httpx.Op) httpx.Op { o.Tag = "Business"; o.Auth = buyers; return o }
	type numPath struct {
		BusinessID uuid.UUID `path:"businessId"`
		Number     string    `path:"number" maxLength:"30"`
	}
	httpx.Register(g, op(httpx.Op{ID: "businessInvoices", Method: http.MethodGet, Path: "/api/v1/business/{businessId}/invoices", Summary: "Invoices (open = still owed)"}),
		func(ctx context.Context, in *struct {
			BusinessID uuid.UUID `path:"businessId"`
			Status     string    `query:"status" enum:"open,issued,partially_paid,paid,overdue,void,"`
		}) (*struct{ Body []Invoice }, error) {
			out, err := s.BusinessInvoices(ctx, in.BusinessID, in.Status)
			return &struct{ Body []Invoice }{out}, err
		})
	httpx.Register(g, op(httpx.Op{ID: "businessInvoice", Method: http.MethodGet, Path: "/api/v1/business/{businessId}/invoices/{number}", Summary: "One invoice with its lines"}),
		func(ctx context.Context, in *numPath) (*invoiceOut, error) {
			out, err := s.BusinessInvoice(ctx, in.BusinessID, in.Number)
			return &invoiceOut{out}, err
		})
	httpx.Register(g, op(httpx.Op{ID: "businessInvoicePdf", Method: http.MethodGet, Path: "/api/v1/business/{businessId}/invoices/{number}/pdf", Summary: "Invoice as PDF"}),
		func(ctx context.Context, in *numPath) (*pdfOut, error) {
			b, err := s.BusinessInvoicePDF(ctx, in.BusinessID, in.Number)
			return pdf(in.Number, b, err)
		})
	httpx.Register(g, op(httpx.Op{ID: "businessProforma", Method: http.MethodGet, Path: "/api/v1/business/{businessId}/orders/{number}/proforma",
		Summary: "Proforma invoice (PDF) for an order waiting for payment or approval"}),
		func(ctx context.Context, in *numPath) (*pdfOut, error) {
			b, err := s.Proforma(ctx, in.BusinessID, in.Number)
			return pdf("proforma-"+in.Number, b, err)
		})

	st := func(o httpx.Op) httpx.Op {
		o.Tag, o.Auth, o.Perm = "Staff · B2B", []string{auth.AudStaff}, "business.view"
		return o
	}
	type staffNum struct {
		Number string `path:"number" maxLength:"30"`
	}
	httpx.Register(g, st(httpx.Op{ID: "staffInvoices", Method: http.MethodGet, Path: "/api/v1/staff/b2b/invoices", Summary: "Receivables: invoices, overdue first"}),
		func(ctx context.Context, in *struct {
			Status     string `query:"status" enum:"open,issued,partially_paid,paid,overdue,void,written_off,"`
			BusinessID string `query:"businessId" format:"uuid"`
		}) (*struct{ Body []Invoice }, error) {
			var biz *uuid.UUID
			if id, err := uuid.Parse(in.BusinessID); err == nil {
				biz = &id
			}
			out, err := s.StaffInvoices(ctx, in.Status, biz)
			return &struct{ Body []Invoice }{out}, err
		})
	httpx.Register(g, st(httpx.Op{ID: "staffReceivablesAgeing", Method: http.MethodGet, Path: "/api/v1/staff/b2b/receivables/ageing", Summary: "Open balances by days past due"}),
		func(ctx context.Context, _ *struct{}) (*struct{ Body []AgeingRow }, error) {
			out, err := s.Ageing(ctx)
			return &struct{ Body []AgeingRow }{out}, err
		})
	httpx.Register(g, st(httpx.Op{ID: "staffInvoice", Method: http.MethodGet, Path: "/api/v1/staff/b2b/invoices/{number}", Summary: "One invoice"}),
		func(ctx context.Context, in *staffNum) (*invoiceOut, error) {
			out, err := s.StaffInvoice(ctx, in.Number)
			return &invoiceOut{out}, err
		})
	httpx.Register(g, st(httpx.Op{ID: "staffInvoicePdf", Method: http.MethodGet, Path: "/api/v1/staff/b2b/invoices/{number}/pdf", Summary: "Invoice as PDF"}),
		func(ctx context.Context, in *staffNum) (*pdfOut, error) {
			b, err := s.StaffInvoicePDF(ctx, in.Number)
			return pdf(in.Number, b, err)
		})
}
