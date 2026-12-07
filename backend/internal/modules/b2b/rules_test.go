package b2b

import "testing"

func TestNormaliseRC(t *testing.T) {
	cases := map[string]string{"rc 123456": "RC123456", "1234567": "RC1234567", "BN-3344556": "BN3344556", " it 99 ": "IT99", "": ""}
	for in, want := range cases {
		if got := normaliseRC(in); got != want {
			t.Errorf("normaliseRC(%q) = %q, want %q", in, got, want)
		}
	}
	for _, ok := range []string{"RC1", "RC12345678", "BN1234567", "IT55"} {
		if !validRC(ok) {
			t.Errorf("validRC(%q) = false", ok)
		}
	}
	for _, bad := range []string{"RC", "RC123456789", "XX1234", "RCABC"} {
		if validRC(bad) {
			t.Errorf("validRC(%q) = true", bad)
		}
	}
}

func TestValidTIN(t *testing.T) {
	for _, ok := range []string{"12345678-0001", "1234567890"} {
		if !validTIN(ok) {
			t.Errorf("validTIN(%q) = false", ok)
		}
	}
	for _, bad := range []string{"1234567-0001", "123456789", "abcdefgh-0001"} {
		if validTIN(bad) {
			t.Errorf("validTIN(%q) = true", bad)
		}
	}
}

func TestNeedsApproval(t *testing.T) {
	limit := int64(100_000_00)
	cases := []struct {
		role  string
		limit *int64
		total int64
		want  bool
	}{
		{"buyer", &limit, limit, false},
		{"buyer", &limit, limit + 1, true},
		{"buyer", nil, 1 << 40, false},
		{"approver", &limit, limit + 1, false},
		{"admin", nil, 1 << 40, false},
	}
	for _, c := range cases {
		if got := needsApproval(c.role, c.limit, c.total); got != c.want {
			t.Errorf("needsApproval(%s, %v, %d) = %v", c.role, c.limit, c.total, got)
		}
	}
}

func TestValidTerm(t *testing.T) {
	if !validTerm(30) || validTerm(45) || validTerm(0) {
		t.Fatal("credit terms are 7, 14, 30, 60 or 90 days")
	}
}
