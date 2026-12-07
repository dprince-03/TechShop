package b2b

import (
	"context"
	"strings"

	"github.com/google/uuid"

	"github.com/dprince-03/techshop/backend/internal/platform/httpx"
	"github.com/dprince-03/techshop/backend/internal/platform/uow"
	"github.com/dprince-03/techshop/backend/internal/store"
)

// Staff side of business accounts: B2B account managers verify new businesses (CAC number and
// details checked by hand until a KYB provider is chosen), suspend or reactivate them, and are
// assigned to them.

// StaffBusinesses lists businesses, waiting verification first.
func (s *Service) StaffBusinesses(ctx context.Context, status, q string) ([]StaffBusinessRow, error) {
	rows, err := s.d.Q.B2BStaffList(ctx, store.B2BStaffListParams{Status: optional(status), Q: optional(q)})
	out := make([]StaffBusinessRow, len(rows))
	for i, r := range rows {
		out[i] = StaffBusinessRow{ID: r.ID, LegalName: r.LegalName, RCNumber: deref(r.RcNumber), Type: r.Type, Status: r.Status, StateCode: r.StateCode,
			Members: r.MemberCount, CreditStatus: r.CreditStatus, CreditLimitKobo: r.CreditLimitKobo,
			AccountManager: fullName(r.ManagerFirstName, r.ManagerLastName), CreatedAt: r.CreatedAt, VerifiedAt: r.VerifiedAt}
	}
	return out, err
}

// StaffBusiness returns one business with its members.
func (s *Service) StaffBusiness(ctx context.Context, id uuid.UUID) (StaffBusiness, error) {
	return staffBusiness(ctx, s.d.Q, id)
}

func staffBusiness(ctx context.Context, q *store.Queries, id uuid.UUID) (StaffBusiness, error) {
	b, err := q.B2BGetBusiness(ctx, id)
	if err != nil {
		return StaffBusiness{}, httpx.DB(err, "Business")
	}
	out := StaffBusiness{Business: businessView(b, "", nil), AccountManagerID: b.AccountManagerID, VerifiedAt: b.VerifiedAt}
	if b.AccountManagerID != nil {
		if u, err := q.IdentityGetUser(ctx, *b.AccountManagerID); err == nil {
			out.AccountManager = fullName(&u.FirstName, &u.LastName)
		}
	}
	out.Members, err = members(ctx, q, id)
	return out, err
}

// BusinessStatusInput moves a business between states. A reason is required for anything but active.
type BusinessStatusInput struct {
	Status string `json:"status" enum:"active,suspended,rejected"`
	Reason string `json:"reason,omitempty" maxLength:"500" doc:"Shown to the business; required to reject or suspend"`
}

// allowedMove lists the status changes staff can make.
func allowedMove(from, to string) bool {
	switch to {
	case "active":
		return from == "pending_verification" || from == "suspended"
	case "rejected":
		return from == "pending_verification"
	case "suspended":
		return from == "active"
	}
	return false
}

// SetStatus verifies, rejects, suspends or reactivates a business and tells its admins.
func (s *Service) SetStatus(ctx context.Context, id uuid.UUID, in BusinessStatusInput) (StaffBusiness, error) {
	actor := httpx.MustPrincipal(ctx).UserID
	reason := strings.TrimSpace(in.Reason)
	if in.Status != "active" && reason == "" {
		return StaffBusiness{}, httpx.Invalid("reason_required", "Give the business a reason.")
	}
	var out StaffBusiness
	err := s.d.Runner.Run(ctx, func(tx *uow.Tx) error {
		b, err := tx.Q.B2BGetBusinessForUpdate(ctx, id)
		if err != nil {
			return httpx.DB(err, "Business")
		}
		if !allowedMove(b.Status, in.Status) {
			return httpx.Conflict("bad_status", "A "+strings.ReplaceAll(b.Status, "_", " ")+" business can't become "+in.Status+".")
		}
		nb, err := tx.Q.B2BSetStatus(ctx, store.B2BSetStatusParams{ID: id, Status: in.Status, StatusReason: optional(reason), Actor: &actor})
		if err != nil {
			return httpx.DB(err, "business")
		}
		if nb.AccountManagerID == nil && in.Status == "active" { // the verifier looks after the account until reassigned
			if nb, err = tx.Q.B2BSetAccountManager(ctx, store.B2BSetAccountManagerParams{ID: id, AccountManagerID: &actor}); err != nil {
				return err
			}
		}
		template := map[string]string{"active": "business_verified", "rejected": "business_rejected", "suspended": "business_suspended"}[in.Status]
		if err := s.tellAdmins(ctx, tx, nb, template, "business:"+id.String()+":"+in.Status+":"+nb.UpdatedAt.Format("20060102150405"),
			map[string]any{"business": nb.LegalName, "reason": reason}, true); err != nil {
			return err
		}
		if err := tx.Audit("business."+in.Status, "business", id.String(), map[string]any{"from": b.Status, "reason": reason}); err != nil {
			return err
		}
		out, err = staffBusiness(ctx, tx.Q, id)
		return err
	})
	return out, err
}

// AssignManager sets (or clears) a business's account manager.
func (s *Service) AssignManager(ctx context.Context, id uuid.UUID, managerID *uuid.UUID) (StaffBusiness, error) {
	var out StaffBusiness
	err := s.d.Runner.Run(ctx, func(tx *uow.Tx) error {
		if managerID != nil {
			ok := false
			ms, err := tx.Q.B2BAccountManagers(ctx)
			if err != nil {
				return err
			}
			for _, m := range ms {
				ok = ok || m.ID == *managerID
			}
			if !ok {
				return httpx.Invalid("not_account_manager", "Choose a staff member who can handle B2B accounts.")
			}
		}
		if _, err := tx.Q.B2BSetAccountManager(ctx, store.B2BSetAccountManagerParams{ID: id, AccountManagerID: managerID}); err != nil {
			return httpx.DB(err, "Business")
		}
		if err := tx.Audit("business.manager_assigned", "business", id.String(), map[string]any{"manager": managerID}); err != nil {
			return err
		}
		var err error
		out, err = staffBusiness(ctx, tx.Q, id)
		return err
	})
	return out, err
}

// AccountManagers lists staff who can be assigned to businesses.
func (s *Service) AccountManagers(ctx context.Context) ([]AccountManager, error) {
	rows, err := s.d.Q.B2BAccountManagers(ctx)
	out := make([]AccountManager, len(rows))
	for i, r := range rows {
		out[i] = AccountManager{ID: r.ID, Name: fullName(&r.FirstName, &r.LastName)}
	}
	return out, err
}
