package b2b

import (
	"context"
	"net/http"

	"github.com/google/uuid"

	"github.com/dprince-03/techshop/backend/internal/platform/auth"
	"github.com/dprince-03/techshop/backend/internal/platform/httpx"
	"github.com/dprince-03/techshop/backend/internal/platform/kit"
)

// Business buyers use the wholesale site.
var buyers = []string{auth.AudWholesale}

type bizOut struct{ Body Business }
type teamOut struct{ Body BusinessTeam }
type staffBizOut struct{ Body StaffBusiness }

type bizPath struct {
	BusinessID uuid.UUID `path:"businessId"`
}

// Routes implements kit.Module.
func (s *Service) Routes(r *kit.Routes) {
	s.accountRoutes(r)
	s.orderRoutes(r)
	s.creditRoutes(r)
	s.staffRoutes(r)
	s.staffQuoteRoutes(r)
	s.invoiceRoutes(r)
	s.receiptRoutes(r)
	s.devInvoiceRoutes(r)
}

func (s *Service) accountRoutes(r *kit.Routes) {
	g := r.Public
	op := func(o httpx.Op) httpx.Op { o.Tag = "Business"; o.Auth = buyers; return o }

	httpx.Register(g, op(httpx.Op{ID: "registerBusiness", Method: http.MethodPost, Path: "/api/v1/business", Status: 201,
		Summary: "Register a business (you become its admin; staff verify it)"}),
		func(ctx context.Context, in *struct{ Body BusinessRegistration }) (*bizOut, error) {
			out, err := s.Register(ctx, in.Body)
			return &bizOut{out}, err
		})
	httpx.Register(g, op(httpx.Op{ID: "myBusinesses", Method: http.MethodGet, Path: "/api/v1/me/businesses", Summary: "Businesses you belong to, with your role"}),
		func(ctx context.Context, _ *struct{}) (*struct{ Body []Business }, error) {
			out, err := s.MyBusinesses(ctx)
			return &struct{ Body []Business }{out}, err
		})
	httpx.Register(g, op(httpx.Op{ID: "getBusiness", Method: http.MethodGet, Path: "/api/v1/business/{businessId}", Summary: "One of your businesses"}),
		func(ctx context.Context, in *bizPath) (*bizOut, error) {
			out, err := s.Get(ctx, in.BusinessID)
			return &bizOut{out}, err
		})
	httpx.Register(g, op(httpx.Op{ID: "updateBusiness", Method: http.MethodPut, Path: "/api/v1/business/{businessId}", Summary: "Change contact and tax details (admins)"}),
		func(ctx context.Context, in *struct {
			BusinessID uuid.UUID `path:"businessId"`
			Body       BusinessUpdate
		}) (*bizOut, error) {
			out, err := s.Update(ctx, in.BusinessID, in.Body)
			return &bizOut{out}, err
		})

	httpx.Register(g, op(httpx.Op{ID: "businessTeam", Method: http.MethodGet, Path: "/api/v1/business/{businessId}/team", Summary: "Members and open invites (admins)"}),
		func(ctx context.Context, in *bizPath) (*teamOut, error) {
			out, err := s.Team(ctx, in.BusinessID)
			return &teamOut{out}, err
		})
	httpx.Register(g, op(httpx.Op{ID: "inviteBusinessMember", Method: http.MethodPost, Path: "/api/v1/business/{businessId}/team/invites", Status: 201,
		Summary: "Invite a colleague by phone or email (admins with an authenticator)"}),
		func(ctx context.Context, in *struct {
			BusinessID uuid.UUID `path:"businessId"`
			Body       BusinessInviteInput
		}) (*struct{ Body BusinessInvite }, error) {
			out, err := s.Invite(ctx, in.BusinessID, in.Body)
			return &struct{ Body BusinessInvite }{out}, err
		})
	httpx.Register(g, op(httpx.Op{ID: "resendBusinessInvite", Method: http.MethodPost, Path: "/api/v1/business/{businessId}/team/invites/{inviteId}/resend",
		Summary: "Send a new invite link (the old one stops working)"}),
		func(ctx context.Context, in *struct {
			BusinessID uuid.UUID `path:"businessId"`
			InviteID   uuid.UUID `path:"inviteId"`
		}) (*struct{ Body BusinessInvite }, error) {
			out, err := s.ResendInvite(ctx, in.BusinessID, in.InviteID)
			return &struct{ Body BusinessInvite }{out}, err
		})
	httpx.Register(g, op(httpx.Op{ID: "revokeBusinessInvite", Method: http.MethodDelete, Path: "/api/v1/business/{businessId}/team/invites/{inviteId}", Status: 204,
		Summary: "Cancel an open invite"}),
		func(ctx context.Context, in *struct {
			BusinessID uuid.UUID `path:"businessId"`
			InviteID   uuid.UUID `path:"inviteId"`
		}) (*struct{}, error) {
			return nil, s.RevokeInvite(ctx, in.BusinessID, in.InviteID)
		})
	httpx.Register(g, op(httpx.Op{ID: "setBusinessMember", Method: http.MethodPut, Path: "/api/v1/business/{businessId}/team/members/{userId}",
		Summary: "Change a member's role or approval limit"}),
		func(ctx context.Context, in *struct {
			BusinessID uuid.UUID `path:"businessId"`
			UserID     uuid.UUID `path:"userId"`
			Body       BusinessMemberInput
		}) (*teamOut, error) {
			out, err := s.SetMember(ctx, in.BusinessID, in.UserID, in.Body)
			return &teamOut{out}, err
		})
	httpx.Register(g, op(httpx.Op{ID: "removeBusinessMember", Method: http.MethodDelete, Path: "/api/v1/business/{businessId}/team/members/{userId}", Status: 204,
		Summary: "Remove a member, or leave the business yourself"}),
		func(ctx context.Context, in *struct {
			BusinessID uuid.UUID `path:"businessId"`
			UserID     uuid.UUID `path:"userId"`
		}) (*struct{}, error) {
			return nil, s.RemoveMember(ctx, in.BusinessID, in.UserID)
		})
	// The invite token travels in the body, not the URL, so it stays out of access logs.
	type tokenBody struct {
		Token string `json:"token" minLength:"20" maxLength:"100"`
	}
	httpx.Register(g, op(httpx.Op{ID: "previewBusinessInvite", Method: http.MethodPost, Path: "/api/v1/business-invites/preview", Summary: "See an invite before accepting"}),
		func(ctx context.Context, in *struct{ Body tokenBody }) (*struct{ Body BusinessInvitePreview }, error) {
			out, err := s.PreviewInvite(ctx, in.Body.Token)
			return &struct{ Body BusinessInvitePreview }{out}, err
		})
	httpx.Register(g, op(httpx.Op{ID: "acceptBusinessInvite", Method: http.MethodPost, Path: "/api/v1/business-invites/accept",
		Summary: "Join the business (from the account the invite was sent to)"}),
		func(ctx context.Context, in *struct{ Body tokenBody }) (*bizOut, error) {
			out, err := s.AcceptInvite(ctx, in.Body.Token)
			return &bizOut{out}, err
		})
}

func (s *Service) staffRoutes(r *kit.Routes) {
	g := r.Public
	st := func(perm string, o httpx.Op) httpx.Op {
		o.Tag = "Staff · B2B"
		o.Auth = []string{auth.AudStaff}
		o.Perm = perm
		return o
	}
	httpx.Register(g, st("business.view", httpx.Op{ID: "staffBusinesses", Method: http.MethodGet, Path: "/api/v1/staff/b2b/businesses",
		Summary: "Business accounts, waiting verification first"}),
		func(ctx context.Context, in *struct {
			Status string `query:"status" enum:"pending_verification,active,suspended,rejected,"`
			Q      string `query:"q" maxLength:"80" doc:"Name, CAC number or email"`
		}) (*struct{ Body []StaffBusinessRow }, error) {
			out, err := s.StaffBusinesses(ctx, in.Status, in.Q)
			return &struct{ Body []StaffBusinessRow }{out}, err
		})
	httpx.Register(g, st("business.view", httpx.Op{ID: "staffBusiness", Method: http.MethodGet, Path: "/api/v1/staff/b2b/businesses/{businessId}",
		Summary: "A business with its members"}),
		func(ctx context.Context, in *bizPath) (*staffBizOut, error) {
			out, err := s.StaffBusiness(ctx, in.BusinessID)
			return &staffBizOut{out}, err
		})
	httpx.Register(g, st("business.quotes", httpx.Op{ID: "staffBusinessStatus", Method: http.MethodPost, Path: "/api/v1/staff/b2b/businesses/{businessId}/status",
		Summary: "Verify, reject, suspend or reactivate a business"}),
		func(ctx context.Context, in *struct {
			BusinessID uuid.UUID `path:"businessId"`
			Body       BusinessStatusInput
		}) (*staffBizOut, error) {
			out, err := s.SetStatus(ctx, in.BusinessID, in.Body)
			return &staffBizOut{out}, err
		})
	httpx.Register(g, st("business.quotes", httpx.Op{ID: "staffBusinessManager", Method: http.MethodPost, Path: "/api/v1/staff/b2b/businesses/{businessId}/manager",
		Summary: "Assign the account manager (or nobody)"}),
		func(ctx context.Context, in *struct {
			BusinessID uuid.UUID `path:"businessId"`
			Body       struct {
				ManagerID *uuid.UUID `json:"managerId,omitempty"`
			}
		}) (*staffBizOut, error) {
			out, err := s.AssignManager(ctx, in.BusinessID, in.Body.ManagerID)
			return &staffBizOut{out}, err
		})
	httpx.Register(g, st("business.view", httpx.Op{ID: "staffAccountManagers", Method: http.MethodGet, Path: "/api/v1/staff/b2b/account-managers",
		Summary: "Staff who can look after business accounts"}),
		func(ctx context.Context, _ *struct{}) (*struct{ Body []AccountManager }, error) {
			out, err := s.AccountManagers(ctx)
			return &struct{ Body []AccountManager }{out}, err
		})
}
