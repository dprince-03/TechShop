package b2b

import (
	"time"

	"github.com/google/uuid"

	"github.com/dprince-03/techshop/backend/internal/store"
)

// Business is a business account as its members see it.
type Business struct {
	ID                uuid.UUID `json:"id"`
	LegalName         string    `json:"legalName"`
	RCNumber          string    `json:"rcNumber"`
	TIN               *string   `json:"tin,omitempty"`
	Type              string    `json:"type"`
	SizeBand          *string   `json:"sizeBand,omitempty"`
	Status            string    `json:"status" enum:"pending_verification,active,suspended,rejected"`
	StatusReason      *string   `json:"statusReason,omitempty"`
	Email             *string   `json:"email,omitempty"`
	Phone             *string   `json:"phone,omitempty"`
	StateCode         *string   `json:"stateCode,omitempty"`
	City              *string   `json:"city,omitempty"`
	AddressLine       *string   `json:"addressLine,omitempty"`
	Role              string    `json:"role" enum:"admin,buyer,approver" doc:"The caller's role"`
	ApprovalLimitKobo *int64    `json:"approvalLimitKobo,omitempty" doc:"The caller's limit; above it an order waits for an approver"`
	CreatedAt         time.Time `json:"createdAt"`
}

func businessView(b store.B2bBusiness, role string, limit *int64) Business {
	return Business{ID: b.ID, LegalName: b.LegalName, RCNumber: deref(b.RcNumber), TIN: b.Tin, Type: b.Type, SizeBand: b.SizeBand, Status: b.Status,
		StatusReason: b.StatusReason, Email: b.Email, Phone: b.Phone, StateCode: b.StateCode, City: b.City, AddressLine: b.AddressLine, Role: role,
		ApprovalLimitKobo: limit, CreatedAt: b.CreatedAt}
}

// StaffBusinessRow is one business in the staff list.
type StaffBusinessRow struct {
	ID              uuid.UUID  `json:"id"`
	LegalName       string     `json:"legalName"`
	RCNumber        string     `json:"rcNumber"`
	Type            string     `json:"type"`
	Status          string     `json:"status"`
	StateCode       *string    `json:"stateCode,omitempty"`
	Members         int32      `json:"members"`
	CreditStatus    *string    `json:"creditStatus,omitempty"`
	CreditLimitKobo *int64     `json:"creditLimitKobo,omitempty"`
	AccountManager  string     `json:"accountManager,omitempty"`
	CreatedAt       time.Time  `json:"createdAt"`
	VerifiedAt      *time.Time `json:"verifiedAt,omitempty"`
}

// StaffBusiness is a business with its members, for staff.
type StaffBusiness struct {
	Business
	AccountManagerID *uuid.UUID       `json:"accountManagerId,omitempty"`
	AccountManager   string           `json:"accountManager,omitempty"`
	VerifiedAt       *time.Time       `json:"verifiedAt,omitempty"`
	Members          []BusinessMember `json:"members"`
}

// AccountManager is a staff member who can be assigned.
type AccountManager struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

func fullName(first, last *string) string {
	n := deref(first)
	if l := deref(last); l != "" {
		if n != "" {
			n += " "
		}
		n += l
	}
	return n
}
