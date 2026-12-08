// Package ledger is the pure logic of the driver bata and advance ledger:
// drivers, the dated entries a fleet owner records against them (trips,
// advances, repayments, fuel adjustments, other additions and deductions), and
// the monthly payslip worked out from them, with a running advance balance
// carried from month to month.
//
// Every amount is an integer number of paise. Nothing here uses a binary float
// for money.
package ledger

import (
	"errors"
	"fmt"
	"strings"
)

// Paise is an amount of Indian rupees in paise (one hundredth of a rupee).
type Paise int64

// maxAmount caps any single amount at one crore rupees. A driver's monthly bata
// is nowhere near it; the cap exists so a mistyped extra zero or six is refused
// rather than silently overflowing a sum.
const maxAmount Paise = 1_00_00_000 * 100

// ParseRupees reads an amount typed in rupees — "1500", "1,500.50", "₹ 750.5" —
// into paise exactly, without going through a float. More than two decimal
// places is an error rather than a silent rounding.
func ParseRupees(raw string) (Paise, error) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "₹")
	s = strings.TrimPrefix(strings.TrimPrefix(s, "Rs."), "Rs")
	s = strings.ReplaceAll(strings.TrimSpace(s), ",", "")
	if s == "" {
		return 0, errors.New("no amount given")
	}
	negative := false
	if s[0] == '-' {
		negative = true
		s = s[1:]
	}
	whole, frac, hasDot := strings.Cut(s, ".")
	if whole == "" && (!hasDot || frac == "") {
		return 0, fmt.Errorf("%q is not an amount", raw)
	}
	if len(frac) > 2 {
		return 0, fmt.Errorf("%q has more than two decimal places", raw)
	}
	for len(frac) < 2 {
		frac += "0"
	}
	var value int64
	for _, r := range whole + frac {
		if r < '0' || r > '9' {
			return 0, fmt.Errorf("%q is not an amount", raw)
		}
		value = value*10 + int64(r-'0')
		if Paise(value) > maxAmount {
			return 0, fmt.Errorf("%q is larger than this tool accepts", raw)
		}
	}
	if negative {
		value = -value
	}
	return Paise(value), nil
}

// String formats the amount the way an Indian payslip is read: rupee sign,
// lakh-and-crore grouping and two decimal places — ₹1,23,456.50.
func (p Paise) String() string {
	sign := ""
	v := int64(p)
	if v < 0 {
		sign = "-"
		v = -v
	}
	return fmt.Sprintf("%s₹%s.%02d", sign, groupIndian(v/100), v%100)
}

// Rupees formats the amount without the paise when there are none, for the
// short lines of a WhatsApp message: ₹1,500 or ₹1,500.50.
func (p Paise) Rupees() string {
	if p%100 == 0 {
		sign := ""
		v := int64(p)
		if v < 0 {
			sign = "-"
			v = -v
		}
		return sign + "₹" + groupIndian(v/100)
	}
	return p.String()
}

// Plain is the amount as a bare decimal with no sign or grouping, for CSV
// cells that a spreadsheet must read as a number: 123456.50.
func (p Paise) Plain() string {
	sign := ""
	v := int64(p)
	if v < 0 {
		sign = "-"
		v = -v
	}
	return fmt.Sprintf("%s%d.%02d", sign, v/100, v%100)
}

// groupIndian puts commas in the Indian places: the last three digits, then
// every two — 1,23,45,678.
func groupIndian(n int64) string {
	digits := fmt.Sprintf("%d", n)
	if len(digits) <= 3 {
		return digits
	}
	head, tail := digits[:len(digits)-3], digits[len(digits)-3:]
	var parts []string
	for len(head) > 2 {
		parts = append([]string{head[len(head)-2:]}, parts...)
		head = head[:len(head)-2]
	}
	if head != "" {
		parts = append([]string{head}, parts...)
	}
	return strings.Join(parts, ",") + "," + tail
}

// percentOf is floor(amount × pct / 100) for a non-negative amount.
func percentOf(amount Paise, pct int) Paise {
	if amount <= 0 || pct <= 0 {
		return 0
	}
	return amount * Paise(pct) / 100
}

// basisPointsRoundedToRupee is amount × bp / 10000, rounded to the nearest
// whole rupee, half up. Deducting tax in whole rupees is the common practice;
// the README says to check the current rounding rule.
func basisPointsRoundedToRupee(amount Paise, bp int) Paise {
	if amount <= 0 || bp <= 0 {
		return 0
	}
	exact := amount * Paise(bp) // paise × 10000
	rupees := (exact + 50*10000) / (100 * 10000)
	return rupees * 100
}
