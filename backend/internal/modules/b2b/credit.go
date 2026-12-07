package b2b

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/dprince-03/techshop/backend/internal/platform/httpx"
	"github.com/dprince-03/techshop/backend/internal/platform/uow"
	"github.com/dprince-03/techshop/backend/internal/store"
	"github.com/dprince-03/techshop/backend/pkg/money"
)

// Credit terms (docs/plan.md 2026-12-07, slice 3). Dual control: a business admin applies; a
// B2B account manager proposes a limit and term; someone in finance with business.credit_approve
// approves or declines, and can never approve their own proposal (also enforced by the
// database). Changing a live line's terms goes through the same two steps.

// maxCreditKobo caps a single credit line (₦500m) as a typo guard.
const maxCreditKobo = 50_000_000_000

// Credit is a business's credit line as the business sees it.
type Credit struct {
	Status             string     `json:"status" enum:"none,applied,proposed,approved,declined,on_hold,suspended,closed"`
	LimitKobo          int64      `json:"limitKobo"`
	TermDays           int32      `json:"termDays"`
	UsedKobo           int64      `json:"usedKobo" doc:"Unpaid invoices plus on-account orders not yet invoiced"`
	AvailableKobo      int64      `json:"availableKobo"`
	RequestedLimitKobo *int64     `json:"requestedLimitKobo,omitempty"`
	ChangePending      bool       `json:"changePending" doc:"New terms are waiting for approval"`
	HoldReason         *string    `json:"holdReason,omitempty"`
	DecisionNote       *string    `json:"decisionNote,omitempty"`
	ApprovedAt         *time.Time `json:"approvedAt,omitempty"`
}

// StaffCredit adds the dual-control trail.
type StaffCredit struct {
	Credit
	BusinessID        uuid.UUID  `json:"businessId"`
	BusinessName      string     `json:"businessName"`
	ApplicationNote   *string    `json:"applicationNote,omitempty"`
	ProposedLimitKobo *int64     `json:"proposedLimitKobo,omitempty"`
	ProposedTermDays  *int32     `json:"proposedTermDays,omitempty"`
	ProposedBy        *uuid.UUID `json:"proposedBy,omitempty"`
	ProposedAt        *time.Time `json:"proposedAt,omitempty"`
	ApprovedBy        *uuid.UUID `json:"approvedBy,omitempty"`
	AutoHold          bool       `json:"autoHold"`
}

func creditView(c store.B2bCreditAccount, used int64) Credit {
	out := Credit{Status: c.Status, LimitKobo: c.LimitKobo, TermDays: c.TermDays, UsedKobo: used, RequestedLimitKobo: c.RequestedLimitKobo,
		ChangePending: c.ProposedLimitKobo != nil, HoldReason: c.HoldReason, DecisionNote: c.DecisionNote, ApprovedAt: c.ApprovedAt}
	if c.Status == "approved" {
		out.AvailableKobo = max(c.LimitKobo-used, 0)
	}
	return out
}

func staffCreditView(c store.B2bCreditAccount, used int64, name string) StaffCredit {
	return StaffCredit{Credit: creditView(c, used), BusinessID: c.BusinessID, BusinessName: name, ApplicationNote: c.ApplicationNote,
		ProposedLimitKobo: c.ProposedLimitKobo, ProposedTermDays: c.ProposedTermDays, ProposedBy: c.ProposedBy, ProposedAt: c.ProposedAt,
		ApprovedBy: c.ApprovedBy, AutoHold: c.AutoHold}
}

// loadCredit returns the business's credit view; a business that never applied has status none.
func loadCredit(ctx context.Context, q *store.Queries, businessID uuid.UUID) (Credit, error) {
	c, err := q.B2BCredit(ctx, businessID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Credit{Status: "none"}, nil
	}
	if err != nil {
		return Credit{}, err
	}
	used, err := creditUsed(ctx, q, businessID)
	return creditView(c, used), err
}

// BusinessCredit returns the caller's business credit line.
func (s *Service) BusinessCredit(ctx context.Context, businessID uuid.UUID) (Credit, error) {
	var out Credit
	err := s.inBusiness(ctx, businessID, anyRole, false, func(tx *uow.Tx, _ store.B2bBusiness, _ member) error {
		var err error
		out, err = loadCredit(ctx, tx.Q, businessID)
		return err
	})
	return out, err
}

// CreditApplication asks for credit terms.
type CreditApplication struct {
	LimitKobo int64  `json:"limitKobo" minimum:"1000000" doc:"Credit you'd like (at least ₦10,000)"`
	TermDays  int32  `json:"termDays" enum:"7,14,30,60,90" doc:"Days to pay each invoice"`
	Note      string `json:"note,omitempty" maxLength:"1000" doc:"Expected monthly spend, references, anything that helps"`
}

// ApplyForCredit files an application (admins with an authenticator; verified businesses).
func (s *Service) ApplyForCredit(ctx context.Context, businessID uuid.UUID, in CreditApplication) (Credit, error) {
	if !validTerm(in.TermDays) || in.LimitKobo > maxCreditKobo {
		return Credit{}, httpx.Invalid("invalid_terms", "Choose 7, 14, 30, 60 or 90 days and a limit up to ₦500,000,000.")
	}
	var out Credit
	err := s.inBusiness(ctx, businessID, adminRoles, true, func(tx *uow.Tx, b store.B2bBusiness, m member) error {
		if err := activeOnly(b); err != nil {
			return err
		}
		c, err := tx.Q.B2BApplyCredit(ctx, store.B2BApplyCreditParams{BusinessID: businessID, RequestedLimitKobo: &in.LimitKobo, TermDays: in.TermDays,
			ApplicationNote: optional(in.Note), AppliedBy: &m.UserID})
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.Conflict("credit_exists", "Your business already has a credit application or line. Ask your account manager to change it.")
		}
		if err != nil {
			return err
		}
		tx.Emit("credit", c.ID, "credit.applied", map[string]any{"businessId": businessID, "limitKobo": in.LimitKobo})
		if err := tx.Audit("credit.applied", "business", businessID.String(), map[string]any{"limitKobo": in.LimitKobo, "termDays": in.TermDays}); err != nil {
			return err
		}
		out, err = loadCredit(ctx, tx.Q, businessID)
		return err
	})
	return out, err
}

// ---- Staff

// StaffCredits lists credit lines; "waiting" = applications and changes needing a step.
func (s *Service) StaffCredits(ctx context.Context, status string) ([]StaffCredit, error) {
	rows, err := s.d.Q.B2BStaffCredit(ctx, optional(status))
	if err != nil {
		return nil, err
	}
	out := make([]StaffCredit, len(rows))
	for i, r := range rows {
		used, err := creditUsed(ctx, s.d.Q, r.BusinessID)
		if err != nil {
			return nil, err
		}
		out[i] = staffCreditView(store.B2bCreditAccount{ID: r.ID, BusinessID: r.BusinessID, LimitKobo: r.LimitKobo, Currency: r.Currency, TermDays: r.TermDays,
			Status: r.Status, ApprovedBy: r.ApprovedBy, ApprovedAt: r.ApprovedAt, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
			RequestedLimitKobo: r.RequestedLimitKobo, ApplicationNote: r.ApplicationNote, AppliedBy: r.AppliedBy, ProposedLimitKobo: r.ProposedLimitKobo,
			ProposedTermDays: r.ProposedTermDays, ProposedBy: r.ProposedBy, ProposedAt: r.ProposedAt, DecisionNote: r.DecisionNote, HoldReason: r.HoldReason,
			AutoHold: r.AutoHold}, used, r.LegalName)
	}
	return out, nil
}

// StaffCreditFor returns one business's credit line.
func (s *Service) StaffCreditFor(ctx context.Context, businessID uuid.UUID) (StaffCredit, error) {
	return staffCredit(ctx, s.d.Q, businessID)
}

func staffCredit(ctx context.Context, q *store.Queries, businessID uuid.UUID) (StaffCredit, error) {
	b, err := q.B2BGetBusiness(ctx, businessID)
	if err != nil {
		return StaffCredit{}, httpx.DB(err, "Business")
	}
	c, err := q.B2BCredit(ctx, businessID)
	if errors.Is(err, pgx.ErrNoRows) {
		return StaffCredit{Credit: Credit{Status: "none"}, BusinessID: businessID, BusinessName: b.LegalName}, nil
	}
	if err != nil {
		return StaffCredit{}, err
	}
	used, err := creditUsed(ctx, q, businessID)
	return staffCreditView(c, used, b.LegalName), err
}

// withCredit locks a business's credit line for a staff step and returns the refreshed view.
func (s *Service) withCredit(ctx context.Context, businessID uuid.UUID, fn func(tx *uow.Tx, c store.B2bCreditAccount, b store.B2bBusiness) error) (StaffCredit, error) {
	var out StaffCredit
	err := s.d.Runner.Run(ctx, func(tx *uow.Tx) error {
		b, err := tx.Q.B2BGetBusiness(ctx, businessID)
		if err != nil {
			return httpx.DB(err, "Business")
		}
		c, err := tx.Q.B2BCreditForUpdate(ctx, businessID)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound("Credit application")
		}
		if err != nil {
			return err
		}
		if err := fn(tx, c, b); err != nil {
			return err
		}
		out, err = staffCredit(ctx, tx.Q, businessID)
		return err
	})
	return out, err
}

// CreditProposal is the account manager's recommendation.
type CreditProposal struct {
	LimitKobo int64  `json:"limitKobo" minimum:"1000000"`
	TermDays  int32  `json:"termDays" enum:"7,14,30,60,90"`
	Note      string `json:"note" minLength:"3" maxLength:"1000" doc:"Why: trading history, references, checks done"`
}

// ProposeCredit records the proposed limit and term (step one of two).
func (s *Service) ProposeCredit(ctx context.Context, businessID uuid.UUID, in CreditProposal) (StaffCredit, error) {
	if !validTerm(in.TermDays) || in.LimitKobo > maxCreditKobo {
		return StaffCredit{}, httpx.Invalid("invalid_terms", "Choose 7, 14, 30, 60 or 90 days and a limit up to ₦500,000,000.")
	}
	me := httpx.MustPrincipal(ctx).UserID
	return s.withCredit(ctx, businessID, func(tx *uow.Tx, c store.B2bCreditAccount, b store.B2bBusiness) error {
		if err := activeOnly(b); err != nil {
			return err
		}
		switch c.Status {
		case "applied", "proposed", "approved", "on_hold":
		default:
			return httpx.Conflict("credit_closed", "This credit line is "+c.Status+"; the business has to apply again.")
		}
		if c.ApprovedBy != nil && *c.ApprovedBy == me {
			return httpx.Conflict("same_person", "You approved the current terms, so a colleague has to propose the change.")
		}
		if _, err := tx.Q.B2BProposeCredit(ctx, store.B2BProposeCreditParams{BusinessID: businessID, ProposedLimitKobo: &in.LimitKobo, ProposedTermDays: &in.TermDays,
			ProposedBy: &me, DecisionNote: optional(in.Note)}); err != nil {
			return httpx.DB(err, "credit")
		}
		return tx.Audit("credit.proposed", "business", businessID.String(), map[string]any{"limitKobo": in.LimitKobo, "termDays": in.TermDays,
			"from": map[string]any{"limitKobo": c.LimitKobo, "termDays": c.TermDays}, "note": in.Note})
	})
}

// CreditDecision approves or declines the proposal (step two).
type CreditDecision struct {
	Approve bool   `json:"approve"`
	Note    string `json:"note,omitempty" maxLength:"1000" doc:"Shown to the business; required to decline"`
}

// DecideCredit approves or declines a proposal. The approver can't be the proposer.
func (s *Service) DecideCredit(ctx context.Context, businessID uuid.UUID, in CreditDecision) (StaffCredit, error) {
	note := strings.TrimSpace(in.Note)
	if !in.Approve && note == "" {
		return StaffCredit{}, httpx.Invalid("reason_required", "Tell the business why.")
	}
	me := httpx.MustPrincipal(ctx).UserID
	return s.withCredit(ctx, businessID, func(tx *uow.Tx, c store.B2bCreditAccount, b store.B2bBusiness) error {
		if c.ProposedLimitKobo == nil {
			return httpx.Conflict("nothing_proposed", "There's no proposal to decide yet. An account manager proposes the terms first.")
		}
		if c.ProposedBy != nil && *c.ProposedBy == me {
			return httpx.Forbidden("You proposed these terms, so someone else has to approve them.")
		}
		var err error
		template, data := "credit_declined", map[string]any{"business": b.LegalName, "reason": note}
		if in.Approve {
			if c, err = tx.Q.B2BApproveCredit(ctx, store.B2BApproveCreditParams{BusinessID: businessID, ApprovedBy: &me, DecisionNote: optional(note)}); err != nil {
				return httpx.DB(err, "credit")
			}
			template = "credit_approved"
			data["limit"], data["term"] = money.Format(c.LimitKobo), c.TermDays
		} else if c, err = tx.Q.B2BDeclineCredit(ctx, store.B2BDeclineCreditParams{BusinessID: businessID, DecisionNote: &note}); err != nil {
			return err
		}
		if err := s.tellAdmins(ctx, tx, b, template, "credit:"+c.ID.String()+":"+c.UpdatedAt.Format("20060102150405"), data, true); err != nil {
			return err
		}
		action := map[bool]string{true: "credit.approved", false: "credit.declined"}[in.Approve]
		return tx.Audit(action, "business", businessID.String(), map[string]any{"limitKobo": c.LimitKobo, "termDays": c.TermDays, "note": note})
	})
}

// CreditStatusInput holds, suspends, closes or reinstates a line.
type CreditStatusInput struct {
	Status string `json:"status" enum:"approved,on_hold,suspended,closed" doc:"approved = lift a hold or suspension"`
	Reason string `json:"reason,omitempty" maxLength:"500" doc:"Required unless reinstating"`
}

// SetCreditStatus changes a live line's status (finance). Closing needs nothing outstanding.
func (s *Service) SetCreditStatus(ctx context.Context, businessID uuid.UUID, in CreditStatusInput) (StaffCredit, error) {
	reason := strings.TrimSpace(in.Reason)
	if in.Status != "approved" && reason == "" {
		return StaffCredit{}, httpx.Invalid("reason_required", "Give a reason.")
	}
	return s.withCredit(ctx, businessID, func(tx *uow.Tx, c store.B2bCreditAccount, b store.B2bBusiness) error {
		live := c.Status == "approved" || c.Status == "on_hold" || c.Status == "suspended"
		if !live || c.Status == in.Status {
			return httpx.Conflict("bad_status", "A "+strings.ReplaceAll(c.Status, "_", " ")+" credit line can't become "+strings.ReplaceAll(in.Status, "_", " ")+".")
		}
		if in.Status == "closed" {
			used, err := creditUsed(ctx, tx.Q, businessID)
			if err != nil {
				return err
			}
			if used > 0 {
				return httpx.Conflict("credit_in_use", "Invoices or on-account orders are still open ("+money.Format(used)+"). Put the line on hold instead.")
			}
		}
		if _, err := tx.Q.B2BSetCreditStatus(ctx, store.B2BSetCreditStatusParams{BusinessID: businessID, Status: in.Status, HoldReason: optional(reason)}); err != nil {
			return err
		}
		if err := s.tellAdmins(ctx, tx, b, "credit_status", "credit:"+c.ID.String()+":"+in.Status+":"+time.Now().Format("20060102150405"),
			map[string]any{"business": b.LegalName, "status": strings.ReplaceAll(in.Status, "_", " "), "reason": reason}, true); err != nil {
			return err
		}
		return tx.Audit("credit."+in.Status, "business", businessID.String(), map[string]any{"from": c.Status, "reason": reason})
	})
}

// creditUsed is the credit in use, never below zero (money held on account doesn't raise the
// limit; it is applied to the next invoice instead).
func creditUsed(ctx context.Context, q *store.Queries, businessID uuid.UUID) (int64, error) {
	used, err := q.B2BCreditUsed(ctx, businessID)
	return max(used, 0), err
}
