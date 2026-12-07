package b2b

import (
	"context"
	"net/http"

	"github.com/google/uuid"

	"github.com/dprince-03/techshop/backend/internal/platform/auth"
	"github.com/dprince-03/techshop/backend/internal/platform/httpx"
	"github.com/dprince-03/techshop/backend/internal/platform/kit"
)

type creditOut struct{ Body Credit }
type staffCreditOut struct{ Body StaffCredit }

func (s *Service) creditRoutes(r *kit.Routes) {
	g := r.Public
	op := func(o httpx.Op) httpx.Op { o.Tag = "Business"; o.Auth = buyers; return o }
	httpx.Register(g, op(httpx.Op{ID: "businessCredit", Method: http.MethodGet, Path: "/api/v1/business/{businessId}/credit", Summary: "Credit line: limit, term, used and available"}),
		func(ctx context.Context, in *bizPath) (*creditOut, error) {
			out, err := s.BusinessCredit(ctx, in.BusinessID)
			return &creditOut{out}, err
		})
	httpx.Register(g, op(httpx.Op{ID: "applyForCredit", Method: http.MethodPost, Path: "/api/v1/business/{businessId}/credit", Status: 201,
		Summary: "Apply for credit terms (admins with an authenticator)"}),
		func(ctx context.Context, in *struct {
			BusinessID uuid.UUID `path:"businessId"`
			Body       CreditApplication
		}) (*creditOut, error) {
			out, err := s.ApplyForCredit(ctx, in.BusinessID, in.Body)
			return &creditOut{out}, err
		})

	st := func(perm string, o httpx.Op) httpx.Op {
		o.Tag, o.Auth, o.Perm = "Staff · B2B", []string{auth.AudStaff}, perm
		return o
	}
	httpx.Register(g, st("business.view", httpx.Op{ID: "staffCreditLines", Method: http.MethodGet, Path: "/api/v1/staff/b2b/credit",
		Summary: "Credit lines; status=waiting lists applications and changes needing a step"}),
		func(ctx context.Context, in *struct {
			Status string `query:"status" enum:"waiting,applied,proposed,approved,declined,on_hold,suspended,closed,"`
		}) (*struct{ Body []StaffCredit }, error) {
			out, err := s.StaffCredits(ctx, in.Status)
			return &struct{ Body []StaffCredit }{out}, err
		})
	httpx.Register(g, st("business.view", httpx.Op{ID: "staffBusinessCredit", Method: http.MethodGet, Path: "/api/v1/staff/b2b/businesses/{businessId}/credit", Summary: "A business's credit line"}),
		func(ctx context.Context, in *bizPath) (*staffCreditOut, error) {
			out, err := s.StaffCreditFor(ctx, in.BusinessID)
			return &staffCreditOut{out}, err
		})
	httpx.Register(g, st("business.credit_request", httpx.Op{ID: "staffProposeCredit", Method: http.MethodPost, Path: "/api/v1/staff/b2b/businesses/{businessId}/credit/proposal",
		Summary: "Propose a limit and term (step 1 of 2)"}),
		func(ctx context.Context, in *struct {
			ID   uuid.UUID `path:"businessId"`
			Body CreditProposal
		}) (*staffCreditOut, error) {
			out, err := s.ProposeCredit(ctx, in.ID, in.Body)
			return &staffCreditOut{out}, err
		})
	httpx.Register(g, st("business.credit_approve", httpx.Op{ID: "staffDecideCredit", Method: http.MethodPost, Path: "/api/v1/staff/b2b/businesses/{businessId}/credit/decision",
		Summary: "Approve or decline the proposal (step 2; not your own proposal)"}),
		func(ctx context.Context, in *struct {
			ID   uuid.UUID `path:"businessId"`
			Body CreditDecision
		}) (*staffCreditOut, error) {
			out, err := s.DecideCredit(ctx, in.ID, in.Body)
			return &staffCreditOut{out}, err
		})
	httpx.Register(g, st("business.credit_approve", httpx.Op{ID: "staffSetCreditStatus", Method: http.MethodPost, Path: "/api/v1/staff/b2b/businesses/{businessId}/credit/status",
		Summary: "Hold, suspend, close or reinstate a credit line"}),
		func(ctx context.Context, in *struct {
			ID   uuid.UUID `path:"businessId"`
			Body CreditStatusInput
		}) (*staffCreditOut, error) {
			out, err := s.SetCreditStatus(ctx, in.ID, in.Body)
			return &staffCreditOut{out}, err
		})
}
