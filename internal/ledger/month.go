package ledger

import (
	"fmt"
	"time"
)

// Month is a calendar month, the unit a driver is paid for.
type Month struct {
	Year  int
	Month time.Month
}

// ParseMonth reads "2026-11".
func ParseMonth(raw string) (Month, error) {
	t, err := time.Parse("2006-01", raw)
	if err != nil {
		return Month{}, fmt.Errorf("%q is not a month: use YYYY-MM", raw)
	}
	return Month{t.Year(), t.Month()}, nil
}

// MonthOf is the month a date falls in.
func MonthOf(t time.Time) Month { return Month{t.Year(), t.Month()} }

func (m Month) String() string { return fmt.Sprintf("%04d-%02d", m.Year, int(m.Month)) }

// Label is "Nov 2026", for a payslip heading.
func (m Month) Label() string { return fmt.Sprintf("%s %d", m.Month.String()[:3], m.Year) }

// Next is the month after.
func (m Month) Next() Month {
	if m.Month == time.December {
		return Month{m.Year + 1, time.January}
	}
	return Month{m.Year, m.Month + 1}
}

// Before reports whether m is earlier than o.
func (m Month) Before(o Month) bool {
	return m.Year < o.Year || (m.Year == o.Year && m.Month < o.Month)
}

// FinancialYear is the Indian financial year (April to March) the month falls
// in, named by the year it starts: April 2026 to March 2027 is 2026.
func (m Month) FinancialYear() int {
	if m.Month >= time.April {
		return m.Year
	}
	return m.Year - 1
}

// FYLabel is "FY 2026-27".
func FYLabel(start int) string { return fmt.Sprintf("FY %d-%02d", start, (start+1)%100) }

// ParseDate reads "2026-11-03".
func ParseDate(raw string) (time.Time, error) {
	t, err := time.Parse("2006-01-02", raw)
	if err != nil {
		return time.Time{}, fmt.Errorf("%q is not a date: use YYYY-MM-DD", raw)
	}
	return t, nil
}
