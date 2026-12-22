package ledger

import (
	"errors"
	"fmt"
	"sort"
)

// The law this tool follows, in one place. Checked on 22 December 2026.

const (
	// NewActMonth is the first month under the Income-tax Act 2025. The earlier
	// of credit or payment decides: up to 31 March 2026 is section 194C of the
	// 1961 Act, from 1 April 2026 section 393(1). Rates and limits are the same.
	// https://www.incometax.gov.in/iec/foportal/help/all-topics/e-filing-services/tds-compliance
	NewActMonth = "2026-04"

	// FullCapMonth is the first month under the Code on Wages 2019, in force from
	// 21 November 2025: section 18 caps an employee's total deductions at 50% of
	// the period's wages. (The Payment of Wages Act 1936 s.7(3) had the same
	// general limit before it.)
	// https://www.taxmann.com/post/blog/wages-central-rules-2026-code-on-wages-chapter-wise-guide/
	FullCapMonth = "2025-11"

	// OldBookFullCapFrom is the first month in which a ledger saved by an
	// earlier version of this tool keeps all of an employee's deductions within
	// the cap. Payslips before it were handed out with only the advance recovery
	// capped, and stay as they were. A new ledger applies the cap to every month.
	OldBookFullCapFrom = "2026-12"

	// OldBookSingleLimitAloneFrom is the same for the single-payment TDS limit.
	// The earlier version let one payment above it bring in the whole year's
	// payments, before and after. Only a sum above the limit is taxed until the
	// yearly limit is crossed: s.194C(5), now s.393(1).
	// https://taxguru.in/income-tax/section-194c-tds-payment-contractor.html
	// https://www.aubsp.com/income-tax-act-2025-section-393
	OldBookSingleLimitAloneFrom = "2026-12"
)

// tdsRule names the provision, for the note on the payslip screen.
func tdsRule(m Month, d Driver) string {
	if m.String() < NewActMonth {
		rule := "Section 194C, Income-tax Act 1961"
		if !d.PANOnFile {
			rule += "; no-PAN rate under section 206AA"
		}
		return rule
	}
	// Payment codes: https://help.tallysolutions.com/tds-nature-of-payment-income-tax-act/
	code := "1023"
	if d.PayeeKind == OtherPayee {
		code = "1024"
	}
	rule := "Section 393(1), Table Sl. No. 6(i), Income-tax Act 2025, payment code " + code
	if !d.PANOnFile {
		// https://www.aubsp.com/income-tax-act-2025-section-397
		rule += "; no-PAN rate under section 397(2)"
	}
	return rule
}

// PayerKind is who pays the drivers. It decides whether contract-payment TDS
// is due at all: companies, firms and the like always deduct; an individual or
// HUF only if last year's turnover was above ₹1 crore (business) or ₹50 lakh
// (profession). The same test applied before and after 1 April 2026.
// https://taxgst.in/tds-on-contractors-section-194c-rate-threshold/
type PayerKind string

const (
	PayerDeducts         PayerKind = "deducts"          // company, firm, LLP, trust, society
	PayerIndividualOver  PayerKind = "individual-over"  // individual or HUF above the turnover test
	PayerIndividualUnder PayerKind = "individual-under" // individual or HUF not above it: no TDS
)

// Payer is one answer to "who pays the drivers", from a month onwards, so that
// a new answer does not rewrite payslips already handed out.
type Payer struct {
	From string    `json:"from"` // YYYY-MM
	Kind PayerKind `json:"kind"`
}

func validatePayers(all []Payer) error {
	sort.SliceStable(all, func(i, j int) bool { return all[i].From < all[j].From })
	for i, p := range all {
		if _, err := ParseMonth(p.From); err != nil {
			return fmt.Errorf("who pays the drivers: %w", err)
		}
		if i > 0 && all[i-1].From == p.From {
			return fmt.Errorf("who pays the drivers is answered twice from %s", p.From)
		}
		switch p.Kind {
		case PayerDeducts, PayerIndividualOver, PayerIndividualUnder:
		default:
			return errors.New("say who pays the drivers: a company or firm, or an individual or HUF above or below the turnover limit")
		}
	}
	return nil
}

// payerIn is the answer in force in a month, or the zero Payer if there is none.
func (s Settings) payerIn(m Month) Payer {
	var out Payer
	for _, p := range s.Payers { // sorted by From
		if p.From <= m.String() {
			out = p
		}
	}
	return out
}

// payerWarning says when the TDS on a contractor's payslip rests on a question
// nobody has answered, or on last year's answer. Empty when there is nothing
// to say.
func (s Settings) payerWarning(m Month, tds Paise) string {
	p := s.payerIn(m)
	if p.Kind == "" {
		if tds == 0 {
			return ""
		}
		return "TDS is worked out as if you must deduct it. An individual or HUF with turnover of ₹1 crore or less last year (₹50 lakh for a profession) deducts none. Say who pays the drivers in Settings."
	}
	from, err := ParseMonth(p.From)
	if err != nil || p.Kind == PayerDeducts || from.FinancialYear() == m.FinancialYear() {
		return ""
	}
	return fmt.Sprintf("Whether you deduct TDS depends on last year's turnover, and your answer is for %s. Answer again for %s in Settings.",
		FYLabel(from.FinancialYear()), FYLabel(m.FinancialYear()))
}

// capCoversAll reports whether all deductions, not only advance recovery, stay
// within the cap. Contract payments are not wages, so the cap in the Code on
// Wages does not reach them.
func (s Settings) capCoversAll(d Driver, month string) bool {
	return d.Engagement == Employee && month >= s.FullCapFrom
}

// capNote says what the cap covers in a month, and under which rule.
func (s Settings) capNote(d Driver, month string) string {
	switch {
	case d.Engagement != Employee:
		return "It limits only the advance recovery: contract payments are not wages."
	case !s.capCoversAll(d, month):
		return "It limited only the advance recovery when this payslip was issued."
	case month < FullCapMonth:
		return "It covers all deductions together: Payment of Wages Act 1936, s.7(3)."
	}
	return "It covers all deductions together: Code on Wages 2019, s.18."
}

// OverCap is a past payslip that took more than the cap from an employee.
type OverCap struct {
	Driver string `json:"driver"`
	Month  string `json:"month"`
	Excess Paise  `json:"excess"`
}

// OverCapPayslips lists the payslips, from FullCapMonth up to a month, that an earlier version
// worked out with deductions above the cap.
func (b *Book) OverCapPayslips(upTo Month) []OverCap {
	out := []OverCap{}
	for _, d := range b.Drivers {
		if d.Engagement != Employee || upTo.Before(b.firstMonth(d)) {
			continue
		}
		slips, err := b.Statement(d.ID, upTo)
		if err != nil {
			continue
		}
		for _, p := range slips {
			if p.Month >= FullCapMonth && !b.Settings.capCoversAll(d, p.Month) && p.Gross > 0 && p.OtherDeductions > p.Cap {
				out = append(out, OverCap{Driver: d.Name, Month: p.MonthLabel, Excess: min(p.OtherDeductions, p.Gross) - p.Cap})
			}
		}
	}
	return out
}
