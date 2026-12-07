package b2b

import (
	"context"
	"errors"
	"net/mail"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/dprince-03/techshop/backend/internal/modules/notify"
	"github.com/dprince-03/techshop/backend/internal/platform/httpx"
	"github.com/dprince-03/techshop/backend/internal/platform/uow"
	"github.com/dprince-03/techshop/backend/internal/store"
	"github.com/dprince-03/techshop/backend/pkg/crypto"
	"github.com/dprince-03/techshop/backend/pkg/validate"
)

// Business members (identity-access.md §7.3). Admins invite colleagues by phone or email with
// the same rules as seller teams (docs/plan.md 2026-10-21 decision 4): the link is single use,
// valid 7 days, only its hash is stored, and it is accepted only from the account it was sent
// to. A business always keeps one admin.

const inviteTTL = 7 * 24 * time.Hour

// BusinessMember is one person in a business.
type BusinessMember struct {
	UserID            uuid.UUID `json:"userId"`
	FirstName         string    `json:"firstName"`
	LastName          string    `json:"lastName"`
	Role              string    `json:"role" enum:"admin,buyer,approver"`
	ApprovalLimitKobo *int64    `json:"approvalLimitKobo,omitempty"`
	Contact           string    `json:"contact" doc:"Masked phone, or email"`
	JoinedAt          time.Time `json:"joinedAt"`
}

// BusinessInvite is an open invitation.
type BusinessInvite struct {
	ID                uuid.UUID `json:"id"`
	Contact           string    `json:"contact"`
	Role              string    `json:"role" enum:"admin,buyer,approver"`
	ApprovalLimitKobo *int64    `json:"approvalLimitKobo,omitempty"`
	InvitedBy         string    `json:"invitedBy"`
	ExpiresAt         time.Time `json:"expiresAt"`
	Expired           bool      `json:"expired"`
	Link              string    `json:"link,omitempty" doc:"Development only; otherwise the link is only sent to the invitee"`
}

// BusinessTeam is a business's members and open invites.
type BusinessTeam struct {
	Members []BusinessMember `json:"members"`
	Invites []BusinessInvite `json:"invites"`
}

// BusinessInviteInput invites one person by phone or email.
type BusinessInviteInput struct {
	Phone             string `json:"phone,omitempty" maxLength:"20"`
	Email             string `json:"email,omitempty" maxLength:"254" format:"email"`
	Role              string `json:"role" enum:"admin,buyer,approver"`
	ApprovalLimitKobo *int64 `json:"approvalLimitKobo,omitempty" minimum:"0" doc:"Buyers only: orders above this wait for an approver"`
}

// BusinessMemberInput changes a member's role or limit.
type BusinessMemberInput struct {
	Role              string `json:"role" enum:"admin,buyer,approver"`
	ApprovalLimitKobo *int64 `json:"approvalLimitKobo,omitempty" minimum:"0"`
}

// BusinessInvitePreview is what an invitee sees before accepting.
type BusinessInvitePreview struct {
	Business  string    `json:"business"`
	Role      string    `json:"role" enum:"admin,buyer,approver"`
	ExpiresAt time.Time `json:"expiresAt"`
	SentTo    string    `json:"sentTo"`
}

func maskContact(phone, email *string) string {
	if phone != nil {
		return validate.MaskPhone(*phone)
	}
	return deref(email)
}

// limitFor keeps approval limits on buyers only.
func limitFor(role string, limit *int64) *int64 {
	if role != "buyer" {
		return nil
	}
	return limit
}

func (in BusinessInviteInput) target() (phone, email *string, err error) {
	p, e := strings.TrimSpace(in.Phone), strings.ToLower(strings.TrimSpace(in.Email))
	switch {
	case p != "" && e != "", p == "" && e == "":
		return nil, nil, httpx.Invalid("phone_or_email", "Give a phone number or an email address (one of them).")
	case p != "":
		n := validate.NormalisePhone(p)
		if n == "" {
			return nil, nil, httpx.Invalid("invalid_phone", "Enter a Nigerian mobile number, for example 0803 123 4567.")
		}
		return &n, nil, nil
	default:
		if _, err := mail.ParseAddress(e); err != nil {
			return nil, nil, httpx.Invalid("invalid_email", "Enter a valid email address.")
		}
		return nil, &e, nil
	}
}

// BusinessTeam lists members and open invites (admins).
func (s *Service) Team(ctx context.Context, businessID uuid.UUID) (BusinessTeam, error) {
	var out BusinessTeam
	err := s.inBusiness(ctx, businessID, adminRoles, false, func(tx *uow.Tx, _ store.B2bBusiness, _ member) error {
		var err error
		out, err = team(ctx, tx.Q, businessID)
		return err
	})
	return out, err
}

func members(ctx context.Context, q *store.Queries, businessID uuid.UUID) ([]BusinessMember, error) {
	ms, err := q.B2BMembers(ctx, businessID)
	out := make([]BusinessMember, len(ms))
	for i, m := range ms {
		out[i] = BusinessMember{UserID: m.UserID, FirstName: m.FirstName, LastName: m.LastName, Role: m.Role, ApprovalLimitKobo: m.ApprovalLimitKobo,
			Contact: maskContact(m.Phone, m.Email), JoinedAt: m.CreatedAt}
	}
	return out, err
}

func team(ctx context.Context, q *store.Queries, businessID uuid.UUID) (BusinessTeam, error) {
	out := BusinessTeam{Invites: []BusinessInvite{}}
	var err error
	if out.Members, err = members(ctx, q, businessID); err != nil {
		return out, err
	}
	invs, err := q.B2BOpenInvites(ctx, businessID)
	for _, i := range invs {
		out.Invites = append(out.Invites, BusinessInvite{ID: i.ID, Contact: maskContact(i.Phone, i.Email), Role: i.Role, ApprovalLimitKobo: i.ApprovalLimitKobo,
			InvitedBy: i.InvitedByFirstName, ExpiresAt: i.ExpiresAt, Expired: time.Now().After(i.ExpiresAt)})
	}
	return out, err
}

// Invite sends a 7-day, single-use invite link by text or email. The business must be verified.
func (s *Service) Invite(ctx context.Context, businessID uuid.UUID, in BusinessInviteInput) (BusinessInvite, error) {
	phone, email, err := in.target()
	if err != nil {
		return BusinessInvite{}, err
	}
	token := crypto.RandomToken(32)
	var out BusinessInvite
	err = s.inBusiness(ctx, businessID, adminRoles, true, func(tx *uow.Tx, b store.B2bBusiness, m member) error {
		if err := activeOnly(b); err != nil {
			return err
		}
		if err := notMemberYet(ctx, tx.Q, businessID, phone, email); err != nil {
			return err
		}
		limit := limitFor(in.Role, in.ApprovalLimitKobo)
		inv, err := tx.Q.B2BCreateInvite(ctx, store.B2BCreateInviteParams{BusinessID: businessID, Phone: phone, Email: email, Role: in.Role,
			ApprovalLimitKobo: limit, TokenHash: crypto.SHA256(token), InvitedBy: m.UserID, ExpiresAt: time.Now().Add(inviteTTL)})
		if err != nil {
			if strings.Contains(err.Error(), "business_invites_one_open") {
				return httpx.Conflict("already_invited", "This person already has an open invite. Re-send it instead.")
			}
			return httpx.DB(err, "invite")
		}
		if err := s.sendInvite(ctx, tx, b, inv, token, m.UserID); err != nil {
			return err
		}
		out = BusinessInvite{ID: inv.ID, Contact: maskContact(phone, email), Role: inv.Role, ApprovalLimitKobo: limit, ExpiresAt: inv.ExpiresAt}
		return tx.Audit("business.member_invited", "business", businessID.String(), map[string]any{"invite": inv.ID, "role": in.Role, "limit": limit})
	})
	if err == nil && s.d.Cfg.IsDevelopment() {
		out.Link = s.inviteLink(token)
	}
	return out, err
}

func notMemberYet(ctx context.Context, q *store.Queries, businessID uuid.UUID, phone, email *string) error {
	var u store.IdentityUser
	var err error
	if phone != nil {
		u, err = q.IdentityGetUserByPhone(ctx, phone)
	} else {
		u, err = q.IdentityGetUserByEmail(ctx, email)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := q.B2BMember(ctx, store.B2BMemberParams{BusinessID: businessID, UserID: u.ID}); err == nil {
		return httpx.Conflict("already_member", "This person is already a member.")
	}
	return nil
}

func (s *Service) inviteLink(token string) string {
	return strings.TrimRight(s.d.Cfg.WholesaleAppURL, "/") + "/business/invite/" + token
}

func (s *Service) sendInvite(ctx context.Context, tx *uow.Tx, b store.B2bBusiness, inv store.B2bBusinessInvite, token string, actor uuid.UUID) error {
	inviter, err := tx.Q.IdentityGetUser(ctx, actor)
	if err != nil {
		return err
	}
	m := notify.Msg{Category: notify.CatB2B, Template: "business_invite", Key: "business-invite:" + inv.ID.String() + ":" + token[:8],
		Data: map[string]any{"inviter": inviter.FirstName, "business": b.LegalName, "role": inv.Role, "link": s.inviteLink(token)}}
	if inv.Phone != nil {
		m.Channel, m.To = "sms", *inv.Phone
	} else {
		m.Channel, m.To = "email", *inv.Email
	}
	return s.notify.Send(ctx, tx, m)
}

// ResendInvite issues a new link with a fresh 7 days; the old link stops working.
func (s *Service) ResendInvite(ctx context.Context, businessID, inviteID uuid.UUID) (BusinessInvite, error) {
	token := crypto.RandomToken(32)
	var out BusinessInvite
	err := s.inBusiness(ctx, businessID, adminRoles, true, func(tx *uow.Tx, b store.B2bBusiness, m member) error {
		inv, err := tx.Q.B2BGetInvite(ctx, store.B2BGetInviteParams{ID: inviteID, BusinessID: businessID})
		if err != nil {
			return httpx.NotFound("Invite")
		}
		if inv, err = tx.Q.B2BRenewInvite(ctx, store.B2BRenewInviteParams{ID: inv.ID, TokenHash: crypto.SHA256(token), ExpiresAt: time.Now().Add(inviteTTL)}); err != nil {
			return httpx.Conflict("invite_closed", "This invite was already used or cancelled.")
		}
		if err := s.sendInvite(ctx, tx, b, inv, token, m.UserID); err != nil {
			return err
		}
		out = BusinessInvite{ID: inv.ID, Contact: maskContact(inv.Phone, inv.Email), Role: inv.Role, ApprovalLimitKobo: inv.ApprovalLimitKobo, ExpiresAt: inv.ExpiresAt}
		return tx.Audit("business.invite_resent", "business", businessID.String(), map[string]any{"invite": inv.ID})
	})
	if err == nil && s.d.Cfg.IsDevelopment() {
		out.Link = s.inviteLink(token)
	}
	return out, err
}

// RevokeInvite cancels an open invite.
func (s *Service) RevokeInvite(ctx context.Context, businessID, inviteID uuid.UUID) error {
	return s.inBusiness(ctx, businessID, adminRoles, true, func(tx *uow.Tx, _ store.B2bBusiness, _ member) error {
		n, err := tx.Q.B2BRevokeInvite(ctx, store.B2BRevokeInviteParams{ID: inviteID, BusinessID: businessID})
		if err != nil || n == 0 {
			return errors.Join(err, httpx.Conflict("invite_closed", "This invite was already used or cancelled."))
		}
		return tx.Audit("business.invite_revoked", "business", businessID.String(), map[string]any{"invite": inviteID})
	})
}

func openInvite(ctx context.Context, q *store.Queries, token string) (store.B2BInviteByTokenRow, error) {
	inv, err := q.B2BInviteByToken(ctx, crypto.SHA256(token))
	if err != nil || inv.AcceptedAt != nil || inv.RevokedAt != nil || time.Now().After(inv.ExpiresAt) || inv.BusinessStatus != "active" {
		return inv, httpx.Invalid("invite_invalid", "This invite link is used, cancelled or expired. Ask your business admin to send a new one.")
	}
	return inv, nil
}

// PreviewInvite shows the business and role to the signed-in invitee.
func (s *Service) PreviewInvite(ctx context.Context, token string) (BusinessInvitePreview, error) {
	inv, err := openInvite(ctx, s.d.Q, token)
	if err != nil {
		return BusinessInvitePreview{}, err
	}
	return BusinessInvitePreview{Business: inv.LegalName, Role: inv.Role, ExpiresAt: inv.ExpiresAt, SentTo: maskContact(inv.Phone, inv.Email)}, nil
}

// AcceptInvite adds the signed-in user to the business, from the account the invite was sent
// to only (a forwarded link can't add a stranger).
func (s *Service) AcceptInvite(ctx context.Context, token string) (Business, error) {
	userID := httpx.MustPrincipal(ctx).UserID
	var out Business
	err := s.d.Runner.Run(ctx, func(tx *uow.Tx) error {
		inv, err := openInvite(ctx, tx.Q, token)
		if err != nil {
			return err
		}
		u, err := tx.Q.IdentityGetUser(ctx, userID)
		if err != nil {
			return err
		}
		matches := (inv.Phone != nil && u.Phone != nil && *u.Phone == *inv.Phone) ||
			(inv.Email != nil && u.Email != nil && strings.EqualFold(*u.Email, *inv.Email))
		if !matches {
			return httpx.Forbidden("This invite was sent to " + maskContact(inv.Phone, inv.Email) + ". Sign in with that account to accept it.")
		}
		if _, err := tx.Q.B2BMember(ctx, store.B2BMemberParams{BusinessID: inv.BusinessID, UserID: userID}); err == nil {
			return httpx.Conflict("already_member", "You're already a member of this business.")
		}
		if n, err := tx.Q.B2BAcceptInvite(ctx, store.B2BAcceptInviteParams{ID: inv.ID, AcceptedBy: &userID}); err != nil || n == 0 {
			return errors.Join(err, httpx.Invalid("invite_invalid", "This invite link is used, cancelled or expired. Ask your business admin to send a new one."))
		}
		if err := tx.Q.B2BAddMember(ctx, store.B2BAddMemberParams{BusinessID: inv.BusinessID, UserID: userID, Role: inv.Role, ApprovalLimitKobo: inv.ApprovalLimitKobo}); err != nil {
			return httpx.DB(err, "member")
		}
		b, err := tx.Q.B2BGetBusiness(ctx, inv.BusinessID)
		if err != nil {
			return err
		}
		out = businessView(b, inv.Role, inv.ApprovalLimitKobo)
		return tx.Audit("business.member_joined", "business", inv.BusinessID.String(), map[string]any{"invite": inv.ID, "role": inv.Role, "user": userID})
	})
	return out, err
}

// SetMember changes a member's role or approval limit. The last admin can't be demoted.
func (s *Service) SetMember(ctx context.Context, businessID, userID uuid.UUID, in BusinessMemberInput) (BusinessTeam, error) {
	var out BusinessTeam
	err := s.inBusiness(ctx, businessID, adminRoles, true, func(tx *uow.Tx, _ store.B2bBusiness, _ member) error {
		cur, err := tx.Q.B2BMember(ctx, store.B2BMemberParams{BusinessID: businessID, UserID: userID})
		if err != nil {
			return httpx.NotFound("Member")
		}
		if cur.Role == "admin" && in.Role != "admin" {
			if err := lastAdminGuard(ctx, tx.Q, businessID); err != nil {
				return err
			}
		}
		limit := limitFor(in.Role, in.ApprovalLimitKobo)
		if _, err := tx.Q.B2BSetMember(ctx, store.B2BSetMemberParams{BusinessID: businessID, UserID: userID, Role: in.Role, ApprovalLimitKobo: limit}); err != nil {
			return err
		}
		if err := tx.Audit("business.member_changed", "business", businessID.String(), map[string]any{"user": userID, "from": cur.Role, "to": in.Role, "limit": limit}); err != nil {
			return err
		}
		out, err = team(ctx, tx.Q, businessID)
		return err
	})
	return out, err
}

// RemoveMember takes someone out of the business (members may also leave themselves, unless
// they're the last admin).
func (s *Service) RemoveMember(ctx context.Context, businessID, userID uuid.UUID) error {
	self := httpx.MustPrincipal(ctx).UserID == userID
	roles := adminRoles
	if self {
		roles = anyRole
	}
	return s.inBusiness(ctx, businessID, roles, !self, func(tx *uow.Tx, _ store.B2bBusiness, _ member) error {
		cur, err := tx.Q.B2BMember(ctx, store.B2BMemberParams{BusinessID: businessID, UserID: userID})
		if err != nil {
			return httpx.NotFound("Member")
		}
		if cur.Role == "admin" {
			if err := lastAdminGuard(ctx, tx.Q, businessID); err != nil {
				return err
			}
		}
		if _, err := tx.Q.B2BRemoveMember(ctx, store.B2BRemoveMemberParams{BusinessID: businessID, UserID: userID}); err != nil {
			return err
		}
		return tx.Audit("business.member_removed", "business", businessID.String(), map[string]any{"user": userID, "role": cur.Role, "self": self})
	})
}

func lastAdminGuard(ctx context.Context, q *store.Queries, businessID uuid.UUID) error {
	n, err := q.B2BCountAdmins(ctx, businessID)
	if err != nil {
		return err
	}
	if n <= 1 {
		return httpx.Conflict("last_admin", "A business needs at least one admin. Make someone else an admin first.")
	}
	return nil
}
