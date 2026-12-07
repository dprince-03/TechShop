package seed

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/dprince-03/techshop/backend/internal/platform/auth"
	"github.com/dprince-03/techshop/backend/internal/platform/kit"
	"github.com/dprince-03/techshop/backend/internal/store"
)

// seedB2B creates a verified dev business with one member per role (.claude/CLAUDE.md §4): an
// admin with an authenticator, a buyer with a ₦500,000 approval limit, and an approver.
func seedB2B(ctx context.Context, d *kit.Deps, out *Output, user func(email, phone, first, last string) (store.IdentityUser, error), password string) error {
	q := d.Q
	var verifier store.IdentityUser
	for _, a := range out.Accounts {
		if a.Role == "b2b_manager" {
			u, err := q.IdentityGetUser(ctx, a.UserID)
			if err != nil {
				return err
			}
			verifier = u
		}
	}
	admin, err := user("business_admin@dev.techshop.ng", "+2348031234590", "Chidi", "Nwosu")
	if err != nil {
		return err
	}
	buyer, err := user("business_buyer@dev.techshop.ng", "+2348031234591", "Funke", "Adeyemi")
	if err != nil {
		return err
	}
	approver, err := user("business_approver@dev.techshop.ng", "+2348031234592", "Musa", "Ibrahim")
	if err != nil {
		return err
	}

	rc := "RC7654321"
	b, err := q.B2BGetBusinessByRC(ctx, &rc)
	if errors.Is(err, pgx.ErrNoRows) {
		tin, email, phone, state, city, addr := "12345678-0001", "accounts@devoffice.ng", "+2348031234590", "LA", "Ikeja", "14 Allen Avenue"
		size := "11-50"
		if b, err = q.B2BCreateBusiness(ctx, store.B2BCreateBusinessParams{LegalName: "Dev Office Supplies Ltd", RcNumber: &rc, Tin: &tin, Type: "office_sme",
			SizeBand: &size, Email: &email, Phone: &phone, StateCode: &state, City: &city, AddressLine: &addr, CreatedBy: &admin.ID}); err != nil {
			return err
		}
		if b, err = q.B2BSetStatus(ctx, store.B2BSetStatusParams{ID: b.ID, Status: "active", Actor: &verifier.ID}); err != nil {
			return err
		}
		if b, err = q.B2BSetAccountManager(ctx, store.B2BSetAccountManagerParams{ID: b.ID, AccountManagerID: &verifier.ID}); err != nil {
			return err
		}
		limit := int64(50_000_000)
		for _, m := range []struct {
			id    store.IdentityUser
			role  string
			limit *int64
		}{{admin, "admin", nil}, {buyer, "buyer", &limit}, {approver, "approver", nil}} {
			if err := q.B2BAddMember(ctx, store.B2BAddMemberParams{BusinessID: b.ID, UserID: m.id.ID, Role: m.role, ApprovalLimitKobo: m.limit}); err != nil {
				return err
			}
		}
	} else if err != nil {
		return err
	}

	// Business admins need an authenticator to manage members and credit.
	secret, _, err := auth.NewTOTPSecret("TechShop", *admin.Email)
	if err != nil {
		return err
	}
	if has, err := q.SellersHasAuthenticator(ctx, admin.ID); err != nil {
		return err
	} else if !has {
		sealed, err := d.Sealer.Seal([]byte(secret), "identity.user_mfa_factors:"+admin.ID.String())
		if err != nil {
			return err
		}
		if err := q.IdentitySeedTOTP(ctx, store.IdentitySeedTOTPParams{UserID: admin.ID, SecretEncrypted: sealed}); err != nil {
			return err
		}
	} else {
		secret = "" // already enrolled on an earlier seed run; the secret was printed then
	}
	out.Accounts = append(out.Accounts,
		Account{Role: "business_admin", UserID: admin.ID, Email: *admin.Email, Phone: "+2348031234590", Password: password, TOTPSecret: secret, Audience: auth.AudWholesale},
		Account{Role: "business_buyer", UserID: buyer.ID, Email: *buyer.Email, Phone: "+2348031234591", Password: password, Audience: auth.AudWholesale},
		Account{Role: "business_approver", UserID: approver.ID, Email: *approver.Email, Phone: "+2348031234592", Password: password, Audience: auth.AudWholesale})
	out.Extra["businessId"] = b.ID.String()
	return nil
}
