package b2b

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/dprince-03/techshop/backend/internal/modules/sales"
	"github.com/dprince-03/techshop/backend/internal/platform/httpx"
	"github.com/dprince-03/techshop/backend/internal/platform/uow"
	"github.com/dprince-03/techshop/backend/internal/store"
	"github.com/dprince-03/techshop/backend/pkg/money"
)

// Orders placed by a business (docs/plan.md 2026-12-07, slice 3): paying on account needs an
// approved credit line with room for the order; a buyer ordering above their approval limit
// waits up to approvalWindow for an approver or admin, with the stock held.

// approvalWindow is how long an order above a buyer's limit waits (the proforma window).
const approvalWindow = 24 * time.Hour

// orderHook runs inside checkout once the wholesale order exists: it applies extra (accepting
// the quote), then either files the order for approval or checks credit for pay-on-account.
func (s *Service) orderHook(businessID uuid.UUID, m member, provider string, extra func(ctx context.Context, tx *uow.Tx) error) sales.Hook {
	return func(ctx context.Context, tx *uow.Tx, o store.SalesOrder) (bool, error) {
		if extra != nil {
			if err := extra(ctx, tx); err != nil {
				return false, err
			}
		}
		if needsApproval(m.Role, m.Limit, o.TotalKobo) {
			if err := tx.Q.B2BCreateApproval(ctx, store.B2BCreateApprovalParams{OrderID: o.ID, BusinessID: businessID, RequestedBy: m.UserID,
				Provider: provider, LimitKobo: *m.Limit}); err != nil {
				return false, err
			}
			b, err := tx.Q.B2BGetBusiness(ctx, businessID)
			if err != nil {
				return false, err
			}
			if err := s.tellApprovers(ctx, tx, b, o, m.UserID); err != nil {
				return false, err
			}
			return true, tx.Audit("b2b_order.approval_requested", "order", o.ID.String(), map[string]any{"limitKobo": *m.Limit, "totalKobo": o.TotalKobo})
		}
		if provider == "credit" {
			if err := s.checkCredit(ctx, tx, businessID, o.TotalKobo); err != nil {
				return false, err
			}
		}
		return false, nil
	}
}

// checkCredit refuses an on-account order the business's credit can't cover. The order being
// placed is already in the database but not yet paid, so it isn't counted in "used".
func (s *Service) checkCredit(ctx context.Context, tx *uow.Tx, businessID uuid.UUID, total int64) error {
	c, err := tx.Q.B2BCreditForUpdate(ctx, businessID) // serialises concurrent on-account orders
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.Conflict("no_credit", "Your business doesn't have credit terms yet. Pay by card or transfer, or apply for credit.")
	}
	if err != nil {
		return err
	}
	switch c.Status {
	case "approved":
	case "on_hold":
		return httpx.Conflict("credit_on_hold", "Your credit is on hold until overdue invoices are paid. Pay by card or transfer for now.")
	default:
		return httpx.Conflict("no_credit", "Your business doesn't have approved credit. Pay by card or transfer.")
	}
	used, err := tx.Q.B2BCreditUsed(ctx, businessID)
	if err != nil {
		return err
	}
	if left := c.LimitKobo - used; total > left {
		return httpx.Conflict("credit_limit", "This order is more than your available credit ("+money.Format(max(left, 0))+"). Pay part by card or transfer, or settle open invoices first.")
	}
	return nil
}

// tellApprovers asks the business's approvers and admins (other than the buyer) to decide.
func (s *Service) tellApprovers(ctx context.Context, tx *uow.Tx, b store.B2bBusiness, o store.SalesOrder, buyer uuid.UUID) error {
	ms, err := tx.Q.B2BMembers(ctx, b.ID)
	if err != nil {
		return err
	}
	data := map[string]any{"order": o.OrderNumber, "total": money.Format(o.TotalKobo), "business": b.LegalName}
	for _, mm := range ms {
		if mm.UserID == buyer || (mm.Role != "approver" && mm.Role != "admin") {
			continue
		}
		u := mm.UserID
		for _, ch := range []string{"push", "in_app"} {
			if err := s.notify.Send(ctx, tx, notifyMsg(&u, ch, "b2b_order_approval", data, "approval:"+o.ID.String()+":"+u.String()+":"+ch)); err != nil {
				return err
			}
		}
	}
	return nil
}

// Approval is an order waiting for (or decided by) an approver.
type Approval struct {
	OrderNumber  string     `json:"orderNumber"`
	OrderID      uuid.UUID  `json:"orderId"`
	TotalKobo    int64      `json:"totalKobo"`
	LimitKobo    int64      `json:"limitKobo" doc:"The buyer's approval limit"`
	Provider     string     `json:"provider"`
	Status       string     `json:"status" enum:"pending,approved,rejected,expired"`
	RequestedBy  string     `json:"requestedBy"`
	Reason       *string    `json:"reason,omitempty"`
	ExpiresAt    *time.Time `json:"expiresAt,omitempty"`
	CreatedAt    time.Time  `json:"createdAt"`
	DecidedAt    *time.Time `json:"decidedAt,omitempty"`
	RequestedYou bool       `json:"requestedByYou"`
}

// Approvals lists the business's approval requests (approvers and admins see all; buyers see
// their own).
func (s *Service) Approvals(ctx context.Context, businessID uuid.UUID, status string) ([]Approval, error) {
	var out []Approval
	err := s.inBusiness(ctx, businessID, anyRole, false, func(tx *uow.Tx, _ store.B2bBusiness, m member) error {
		rows, err := tx.Q.B2BApprovals(ctx, store.B2BApprovalsParams{BusinessID: businessID, Status: optional(status)})
		out = make([]Approval, 0, len(rows))
		for _, r := range rows {
			if m.Role == "buyer" && r.RequestedBy != m.UserID {
				continue
			}
			out = append(out, Approval{OrderNumber: r.OrderNumber, OrderID: r.OrderID, TotalKobo: r.TotalKobo, LimitKobo: r.LimitKobo, Provider: r.Provider,
				Status: r.Status, RequestedBy: fullName(&r.FirstName, &r.LastName), Reason: r.Reason, ExpiresAt: r.PaymentDueAt, CreatedAt: r.CreatedAt,
				DecidedAt: r.DecidedAt, RequestedYou: r.RequestedBy == m.UserID})
		}
		return err
	})
	return out, err
}

// ApprovalDecision approves or rejects a waiting order.
type ApprovalDecision struct {
	Approve bool   `json:"approve"`
	Reason  string `json:"reason,omitempty" maxLength:"500" doc:"Required to reject"`
}

// DecideApproval approves (payment starts: on account at once, otherwise the buyer is sent a
// payment link) or rejects (the order is cancelled and stock released). Nobody approves their
// own order.
func (s *Service) DecideApproval(ctx context.Context, businessID, orderID uuid.UUID, in ApprovalDecision) (sales.PaymentAction, error) {
	reason := strings.TrimSpace(in.Reason)
	if !in.Approve && reason == "" {
		return sales.PaymentAction{}, httpx.Invalid("reason_required", "Tell the buyer why.")
	}
	var paymentID uuid.UUID
	err := s.inBusiness(ctx, businessID, []string{"admin", "approver"}, false, func(tx *uow.Tx, b store.B2bBusiness, m member) error {
		if err := activeOnly(b); err != nil {
			return err
		}
		a, err := tx.Q.B2BApprovalForUpdate(ctx, store.B2BApprovalForUpdateParams{OrderID: orderID, BusinessID: businessID})
		if err != nil {
			return httpx.NotFound("Approval request")
		}
		if a.RequestedBy == m.UserID {
			return httpx.Forbidden("Someone else in your business has to approve your order.")
		}
		if a.Status != "pending" || a.OrderStatus != "pending_payment" || (a.PaymentDueAt != nil && time.Now().After(*a.PaymentDueAt)) {
			return httpx.Conflict("approval_closed", "This request has already been decided or has expired.")
		}
		status := "rejected"
		if in.Approve {
			status = "approved"
		}
		if err := tx.Q.B2BDecideApproval(ctx, store.B2BDecideApprovalParams{OrderID: orderID, Status: status, DecidedBy: &m.UserID, Reason: optional(reason)}); err != nil {
			return err
		}
		data := map[string]any{"order": a.OrderNumber, "total": money.Format(a.TotalKobo), "reason": reason}
		buyer := a.RequestedBy
		if in.Approve {
			if a.Provider == "credit" {
				if err := s.checkCredit(ctx, tx, businessID, a.TotalKobo); err != nil {
					return err
				}
			}
			if paymentID, err = s.sales.PayApproved(ctx, tx, orderID, a.Provider); err != nil {
				return err
			}
		} else if err := s.sales.CancelUnpaid(ctx, tx, orderID, "Not approved by your business: "+reason, &m.UserID); err != nil {
			return err
		}
		for _, ch := range []string{"push", "in_app"} {
			if err := s.notify.Send(ctx, tx, notifyMsg(&buyer, ch, "b2b_order_"+status, data, "approval:"+orderID.String()+":"+status+":"+ch)); err != nil {
				return err
			}
		}
		return tx.Audit("b2b_order.approval_"+status, "order", orderID.String(), map[string]any{"reason": reason})
	})
	if err != nil {
		return sales.PaymentAction{}, err
	}
	if !in.Approve {
		return sales.PaymentAction{Status: "rejected"}, nil
	}
	// Card and transfer payments open after commit; the approver can pay now or leave it to the
	// buyer, who pays from the order page.
	return s.sales.OpenPayment(ctx, paymentID)
}

// ExpireApprovals closes requests whose order lapsed and reopens quotes whose order never went
// ahead (hourly job).
func (s *Service) ExpireApprovals(ctx context.Context) error {
	return s.d.Runner.Run(ctx, func(tx *uow.Tx) error {
		rows, err := tx.Q.B2BExpireApprovals(ctx)
		if err != nil {
			return err
		}
		for _, r := range rows {
			if err := tx.Audit("b2b_order.approval_expired", "order", r.OrderID.String(), nil); err != nil {
				return err
			}
		}
		_, err = tx.Q.B2BReopenQuotes(ctx)
		return err
	})
}

// CartCheckout places the business's wholesale cart as one of its orders.
type CartCheckout struct {
	AddressID  uuid.UUID `json:"addressId"`
	CouponCode string    `json:"couponCode,omitempty" maxLength:"40"`
	PriceHash  string    `json:"priceHash" minLength:"8" maxLength:"64"`
	Provider   string    `json:"provider" enum:"paystack,opay,moniepoint,credit" doc:"credit = pay on account (approved credit only)"`
}

// CheckoutCart places the caller's wholesale cart for the business: trade prices, the buyer's
// approval limit and, on account, the credit limit all apply.
func (s *Service) CheckoutCart(ctx context.Context, businessID uuid.UUID, in CartCheckout) (*sales.Placed, error) {
	var m member
	err := s.inBusiness(ctx, businessID, anyRole, false, func(_ *uow.Tx, b store.B2bBusiness, mm member) error {
		m = mm
		return activeOnly(b)
	})
	if err != nil {
		return nil, err
	}
	return s.sales.PlaceOrder(ctx, sales.CheckoutInput{UserID: m.UserID, Channel: "wholesale", AddressID: in.AddressID, CouponCode: in.CouponCode,
		PriceHash: in.PriceHash, Provider: in.Provider, BusinessID: &businessID, Within: s.orderHook(businessID, m, in.Provider, nil), HoldFor: approvalWindow})
}
