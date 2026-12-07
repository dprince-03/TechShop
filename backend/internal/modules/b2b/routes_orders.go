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

type placedOut struct {
	Replayed bool `header:"Idempotent-Replayed"`
	Body     *sales.Placed
}

type quoteOut struct{ Body BusinessQuote }
type staffQuoteOut struct{ Body StaffQuote }

// placeOnce runs an order-creating call once per Idempotency-Key.
func (s *Service) placeOnce(ctx context.Context, scope, key, path string, body any, fn func() (*sales.Placed, error)) (*placedOut, error) {
	p := httpx.MustPrincipal(ctx)
	out, replayed, err := idempotency.Do(ctx, s.d.Idem, scope, key, &p.UserID, http.MethodPost, path, body, fn)
	if err != nil {
		return nil, err
	}
	return &placedOut{replayed, out}, nil
}

func (s *Service) orderRoutes(r *kit.Routes) {
	g := r.Public
	op := func(o httpx.Op) httpx.Op { o.Tag = "Business"; o.Auth = buyers; return o }

	httpx.Register(g, op(httpx.Op{ID: "businessCheckout", Method: http.MethodPost, Path: "/api/v1/business/{businessId}/orders", Status: 201,
		Summary: "Place your wholesale cart as a business order (idempotent; may wait for an approver)"}),
		func(ctx context.Context, in *struct {
			BusinessID uuid.UUID `path:"businessId"`
			Key        string    `header:"Idempotency-Key" required:"true"`
			Body       CartCheckout
		}) (*placedOut, error) {
			return s.placeOnce(ctx, "b2b.checkout", in.Key, "/api/v1/business/"+in.BusinessID.String()+"/orders", in.Body, func() (*sales.Placed, error) {
				return s.CheckoutCart(ctx, in.BusinessID, in.Body)
			})
		})
	httpx.Register(g, op(httpx.Op{ID: "businessApprovals", Method: http.MethodGet, Path: "/api/v1/business/{businessId}/approvals",
		Summary: "Orders waiting for (or decided by) an approver; buyers see their own"}),
		func(ctx context.Context, in *struct {
			BusinessID uuid.UUID `path:"businessId"`
			Status     string    `query:"status" enum:"pending,approved,rejected,expired,"`
		}) (*struct{ Body []Approval }, error) {
			out, err := s.Approvals(ctx, in.BusinessID, in.Status)
			return &struct{ Body []Approval }{out}, err
		})
	httpx.Register(g, op(httpx.Op{ID: "decideBusinessApproval", Method: http.MethodPost, Path: "/api/v1/business/{businessId}/approvals/{orderId}",
		Summary: "Approve or reject an order above a buyer's limit (approvers and admins; not your own)"}),
		func(ctx context.Context, in *struct {
			BusinessID uuid.UUID `path:"businessId"`
			OrderID    uuid.UUID `path:"orderId"`
			Body       ApprovalDecision
		}) (*struct{ Body sales.PaymentAction }, error) {
			out, err := s.DecideApproval(ctx, in.BusinessID, in.OrderID, in.Body)
			return &struct{ Body sales.PaymentAction }{out}, err
		})

	// Quotes: members ask, see and decide.
	httpx.Register(g, httpx.Op{ID: "requestQuote", Method: http.MethodPost, Path: "/api/v1/quotes", Tag: "Business", Auth: buyers, Optional: true, Status: 201,
		Summary: "Ask for a quote (business members give businessId; anyone else gives contact details)"},
		func(ctx context.Context, in *struct{ Body QuoteRequest }) (*struct{ Body QuoteReceipt }, error) {
			out, err := s.RequestQuote(ctx, in.Body)
			return &struct{ Body QuoteReceipt }{out}, err
		})
	httpx.Register(g, op(httpx.Op{ID: "businessQuotes", Method: http.MethodGet, Path: "/api/v1/business/{businessId}/quotes", Summary: "The business's quotes"}),
		func(ctx context.Context, in *bizPath) (*struct{ Body []QuoteRow }, error) {
			out, err := s.BusinessQuotes(ctx, in.BusinessID)
			return &struct{ Body []QuoteRow }{out}, err
		})
	httpx.Register(g, op(httpx.Op{ID: "businessQuote", Method: http.MethodGet, Path: "/api/v1/business/{businessId}/quotes/{number}", Summary: "One quote (prices once sent)"}),
		func(ctx context.Context, in *struct {
			BusinessID uuid.UUID `path:"businessId"`
			Number     string    `path:"number" maxLength:"20"`
		}) (*quoteOut, error) {
			out, err := s.BusinessQuote(ctx, in.BusinessID, in.Number)
			return &quoteOut{out}, err
		})
	httpx.Register(g, op(httpx.Op{ID: "acceptQuote", Method: http.MethodPost, Path: "/api/v1/business/{businessId}/quotes/{number}/accept", Status: 201,
		Summary: "Accept a sent quote: places the order at the quoted prices (idempotent)"}),
		func(ctx context.Context, in *struct {
			BusinessID uuid.UUID `path:"businessId"`
			Number     string    `path:"number" maxLength:"20"`
			Key        string    `header:"Idempotency-Key" required:"true"`
			Body       QuoteAcceptance
		}) (*placedOut, error) {
			path := "/api/v1/business/" + in.BusinessID.String() + "/quotes/" + in.Number + "/accept"
			return s.placeOnce(ctx, "b2b.quote_accept", in.Key, path, in.Body, func() (*sales.Placed, error) {
				return s.AcceptQuote(ctx, in.BusinessID, in.Number, in.Body)
			})
		})
	httpx.Register(g, op(httpx.Op{ID: "declineQuote", Method: http.MethodPost, Path: "/api/v1/business/{businessId}/quotes/{number}/decline", Summary: "Decline a sent quote"}),
		func(ctx context.Context, in *struct {
			BusinessID uuid.UUID `path:"businessId"`
			Number     string    `path:"number" maxLength:"20"`
			Body       struct {
				Reason string `json:"reason,omitempty" maxLength:"500"`
			}
		}) (*quoteOut, error) {
			out, err := s.DeclineQuote(ctx, in.BusinessID, in.Number, in.Body.Reason)
			return &quoteOut{out}, err
		})
}

func (s *Service) staffQuoteRoutes(r *kit.Routes) {
	g := r.Public
	st := func(perm string, o httpx.Op) httpx.Op {
		o.Tag, o.Auth, o.Perm = "Staff · B2B", []string{auth.AudStaff}, perm
		return o
	}
	type numPath struct {
		Number string `path:"number" maxLength:"20"`
	}
	httpx.Register(g, st("business.view", httpx.Op{ID: "staffQuotes", Method: http.MethodGet, Path: "/api/v1/staff/b2b/quotes", Summary: "Quote queue (new requests first)"}),
		func(ctx context.Context, in *struct {
			Status string `query:"status" enum:"open,requested,drafting,sent,accepted,declined,expired,"`
			Mine   bool   `query:"mine"`
			Q      string `query:"q" maxLength:"80"`
		}) (*struct{ Body []QuoteRow }, error) {
			out, err := s.StaffQuotes(ctx, in.Status, in.Mine, in.Q)
			return &struct{ Body []QuoteRow }{out}, err
		})
	httpx.Register(g, st("business.view", httpx.Op{ID: "staffQuote", Method: http.MethodGet, Path: "/api/v1/staff/b2b/quotes/{number}", Summary: "One quote with stock and list prices"}),
		func(ctx context.Context, in *numPath) (*staffQuoteOut, error) {
			out, err := s.StaffQuote(ctx, in.Number)
			return &staffQuoteOut{out}, err
		})
	httpx.Register(g, st("business.quotes", httpx.Op{ID: "staffClaimQuote", Method: http.MethodPost, Path: "/api/v1/staff/b2b/quotes/{number}/claim", Summary: "Take the quote"}),
		func(ctx context.Context, in *numPath) (*staffQuoteOut, error) {
			out, err := s.ClaimQuote(ctx, in.Number)
			return &staffQuoteOut{out}, err
		})
	httpx.Register(g, st("business.quotes", httpx.Op{ID: "staffPriceQuote", Method: http.MethodPut, Path: "/api/v1/staff/b2b/quotes/{number}/pricing",
		Summary: "Set the priced lines, delivery fee and validity (TechShop listings only)"}),
		func(ctx context.Context, in *struct {
			Number string `path:"number" maxLength:"20"`
			Body   QuotePricing
		}) (*staffQuoteOut, error) {
			out, err := s.PriceQuote(ctx, in.Number, in.Body)
			return &staffQuoteOut{out}, err
		})
	httpx.Register(g, st("business.quotes", httpx.Op{ID: "staffSendQuote", Method: http.MethodPost, Path: "/api/v1/staff/b2b/quotes/{number}/send", Summary: "Send the priced quote"}),
		func(ctx context.Context, in *numPath) (*staffQuoteOut, error) {
			out, err := s.SendQuote(ctx, in.Number)
			return &staffQuoteOut{out}, err
		})
	httpx.Register(g, st("business.quotes", httpx.Op{ID: "staffCloseQuote", Method: http.MethodPost, Path: "/api/v1/staff/b2b/quotes/{number}/close", Summary: "Turn down a request (reason sent)"}),
		func(ctx context.Context, in *struct {
			Number string `path:"number" maxLength:"20"`
			Body   struct {
				Reason string `json:"reason" minLength:"3" maxLength:"500"`
			}
		}) (*staffQuoteOut, error) {
			out, err := s.CloseQuote(ctx, in.Number, in.Body.Reason)
			return &staffQuoteOut{out}, err
		})
	httpx.Register(g, st("business.quotes", httpx.Op{ID: "staffLinkQuote", Method: http.MethodPost, Path: "/api/v1/staff/b2b/quotes/{number}/business",
		Summary: "Attach a public request to the business that has since registered"}),
		func(ctx context.Context, in *struct {
			Number string `path:"number" maxLength:"20"`
			Body   struct {
				BusinessID uuid.UUID `json:"businessId"`
			}
		}) (*staffQuoteOut, error) {
			out, err := s.LinkQuote(ctx, in.Number, in.Body.BusinessID)
			return &staffQuoteOut{out}, err
		})
}
