package b2b

import (
	"regexp"
	"slices"
	"strings"
)

// Pure validation rules for business accounts, unit-tested without a database.

var (
	rcPattern  = regexp.MustCompile(`^(RC|BN|IT)[0-9]{1,8}$`)
	tinPattern = regexp.MustCompile(`^([0-9]{8}-[0-9]{4}|[0-9]{10})$`)
)

// normaliseRC turns a CAC number as typed ("rc 123456", "1234567") into its canonical form
// ("RC123456"). Bare digits are a company (RC); business names are BN and trustees IT.
func normaliseRC(s string) string {
	s = strings.ToUpper(strings.NewReplacer(" ", "", "-", "", ".", "").Replace(strings.TrimSpace(s)))
	if s != "" && s[0] >= '0' && s[0] <= '9' {
		s = "RC" + s
	}
	return s
}

// validRC checks a normalised CAC registration number.
func validRC(s string) bool { return rcPattern.MatchString(s) }

// validTIN accepts the FIRS (NRS) format 12345678-0001 or a 10-digit JTB TIN.
func validTIN(s string) bool { return tinPattern.MatchString(s) }

// creditTerms are the payment terms finance can grant (payments-finance.md §2: 7–90 days).
var creditTerms = []int32{7, 14, 30, 60, 90}

func validTerm(days int32) bool { return slices.Contains(creditTerms, days) }

// needsApproval reports whether a buyer's order waits for an approver: only buyers with a set
// limit, and only above it. Admins and approvers have no limit unless one is set.
func needsApproval(role string, limit *int64, totalKobo int64) bool {
	if role != "buyer" || limit == nil {
		return false
	}
	return totalKobo > *limit
}
