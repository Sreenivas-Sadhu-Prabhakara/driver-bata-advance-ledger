package ledger

import (
	"testing"
	"time"
)

func TestParseRupees(t *testing.T) {
	good := map[string]Paise{
		"1500":       150000,
		"1,500.50":   150050,
		"₹ 750.5":    75050,
		"Rs. 12":     1200,
		"0.05":       5,
		".5":         50,
		"-300":       -30000,
		"1,23,456.7": 12345670,
	}
	for in, want := range good {
		got, err := ParseRupees(in)
		if err != nil || got != want {
			t.Errorf("ParseRupees(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"", "abc", "1.234", "12a", ".", "-", "99999999999"} {
		if _, err := ParseRupees(in); err == nil {
			t.Errorf("ParseRupees(%q) accepted a bad amount", in)
		}
	}
}

func TestPaiseFormatting(t *testing.T) {
	cases := []struct {
		p           Paise
		str, rupees string
		plain       string
	}{
		{0, "₹0.00", "₹0", "0.00"},
		{5, "₹0.05", "₹0.05", "0.05"},
		{99999, "₹999.99", "₹999.99", "999.99"},
		{150000, "₹1,500.00", "₹1,500", "1500.00"},
		{12345650, "₹1,23,456.50", "₹1,23,456.50", "123456.50"},
		{1234567800, "₹1,23,45,678.00", "₹1,23,45,678", "12345678.00"},
		{-50000, "-₹500.00", "-₹500", "-500.00"},
	}
	for _, c := range cases {
		if c.p.String() != c.str || c.p.Rupees() != c.rupees || c.p.Plain() != c.plain {
			t.Errorf("%d formats as %q %q %q; want %q %q %q", c.p, c.p.String(), c.p.Rupees(), c.p.Plain(), c.str, c.rupees, c.plain)
		}
	}
}

func TestRounding(t *testing.T) {
	if got := percentOf(1910000, 50); got != 955000 {
		t.Errorf("50%% of 19,100 = %d", got)
	}
	if got := percentOf(1001, 50); got != 500 {
		t.Errorf("percentOf floors: got %d", got)
	}
	// 1% of 120,000 = 1,200 exactly.
	if got := basisPointsRoundedToRupee(12000000, 100); got != 120000 {
		t.Errorf("1%% of 1,20,000 = %d", got)
	}
	// 1% of 12,345.67 = 123.4567 → 123; 1% of 12,350 = 123.50 → 124 (half up).
	if got := basisPointsRoundedToRupee(1234567, 100); got != 12300 {
		t.Errorf("rounding down: got %d", got)
	}
	if got := basisPointsRoundedToRupee(1235000, 100); got != 12400 {
		t.Errorf("rounding half up: got %d", got)
	}
}

func TestMonths(t *testing.T) {
	m, err := ParseMonth("2026-12")
	if err != nil {
		t.Fatal(err)
	}
	if m.Next().String() != "2027-01" || m.Label() != "Dec 2026" {
		t.Errorf("next/label wrong: %s %s", m.Next(), m.Label())
	}
	if (Month{2027, time.March}).FinancialYear() != 2026 || (Month{2027, time.April}).FinancialYear() != 2027 {
		t.Error("financial year boundary is April")
	}
	if FYLabel(2026) != "FY 2026-27" || FYLabel(2099) != "FY 2099-00" {
		t.Errorf("FY label: %s %s", FYLabel(2026), FYLabel(2099))
	}
	if _, err := ParseMonth("2026-13"); err == nil {
		t.Error("month 13 accepted")
	}
}
