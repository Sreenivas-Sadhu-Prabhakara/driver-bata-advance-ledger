package ledger

import (
	"errors"
	"fmt"
)

// Line is one named amount on a payslip, with a count where it helps (trips,
// days, nights) and the entry it came from where there is one.
type Line struct {
	Label   string `json:"label"`
	Amount  Paise  `json:"amount"`
	Date    string `json:"date,omitempty"`
	EntryID string `json:"entryId,omitempty"`
}

// TripLine is one trip as the payslip shows it.
type TripLine struct {
	EntryID string `json:"entryId"`
	Date    string `json:"date"`
	Route   string `json:"route"`
	Days    int    `json:"days"`
	Nights  int    `json:"nights"`
	Bata    Paise  `json:"bata"`
	Halt    Paise  `json:"halt"`
}

// AdvanceMovement is the advance (udhaar) account for one month.
type AdvanceMovement struct {
	Opening   Paise `json:"opening"`   // owed by the driver at the start of the month
	Given     Paise `json:"given"`     // new advances this month
	Repaid    Paise `json:"repaid"`    // paid back in cash this month
	Recovered Paise `json:"recovered"` // taken from this month's pay
	// Shortfall is deductions this month's pay, or the cap on it, could not
	// cover, added to the balance so nothing is lost.
	Shortfall Paise `json:"shortfall"`
	// Refunded is cash repaid beyond what was owed, handed back in this
	// month's pay so the balance never goes below nought.
	Refunded Paise `json:"refunded"`
	Closing  Paise `json:"closing"` // carried forward to next month
	// Held back is the recovery the driver's plan or the balance asked for
	// that the deduction cap did not allow this month.
	HeldBack Paise `json:"heldBack"`
}

// TDS is the contract-payment TDS working for one month.
type TDS struct {
	Applies     bool   `json:"applies"`     // the driver is a contractor not carved out
	FY          string `json:"fy"`          // "FY 2026-27"
	PaidBefore  Paise  `json:"paidBefore"`  // contract payments earlier in this FY
	Payment     Paise  `json:"payment"`     // this month's gross
	Triggered   bool   `json:"triggered"`   // TDS was worked on this month's payment
	Base        Paise  `json:"base"`        // amount TDS was worked on this month
	RateBP      int    `json:"rateBp"`      // basis points
	Amount      Paise  `json:"amount"`      // TDS deducted this month
	Reason      string `json:"reason"`      // one line: why, or why not
	Rule        string `json:"rule"`        // the provision, by the month paid for
	CatchUpBase Paise  `json:"catchUpBase"` // earlier untaxed payments swept in this month
}

// Payslip is one driver's pay for one month.
type Payslip struct {
	Month           string          `json:"month"`
	MonthLabel      string          `json:"monthLabel"`
	Driver          Driver          `json:"driver"`
	Fleet           string          `json:"fleet"`
	Base            Paise           `json:"base"`
	Trips           []TripLine      `json:"trips"`
	Bata            Paise           `json:"bata"`
	Halt            Paise           `json:"halt"`
	TripDays        int             `json:"tripDays"`
	HaltNights      int             `json:"haltNights"`
	Additions       []Line          `json:"additions"` // allowances and fuel owed to the driver
	Gross           Paise           `json:"gross"`
	Deductions      []Line          `json:"deductions"` // deductions and fuel shortages, before TDS and recovery
	OtherDeductions Paise           `json:"otherDeductions"`
	TDS             TDS             `json:"tds"`
	Cap             Paise           `json:"cap"`     // the most that may be deducted this month
	CapNote         string          `json:"capNote"` // what the cap covers, and under which rule
	Advance         AdvanceMovement `json:"advance"`
	Net             Paise           `json:"net"` // to hand over on payday
	Warnings        []string        `json:"warnings"`
}

// firstMonth is the earliest month the driver's ledger needs: the start month
// or the month of the earliest entry, whichever is earlier.
func (b *Book) firstMonth(d Driver) Month {
	first, _ := ParseMonth(d.StartMonth)
	for _, e := range b.Entries {
		if e.DriverID != d.ID {
			continue
		}
		t, err := ParseDate(e.Date)
		if err == nil && MonthOf(t).Before(first) {
			first = MonthOf(t)
		}
	}
	return first
}

func (d Driver) employedIn(m Month) bool {
	start, err := ParseMonth(d.StartMonth)
	if err != nil || m.Before(start) {
		return false
	}
	if d.EndMonth != "" {
		end, err := ParseMonth(d.EndMonth)
		if err == nil && end.Before(m) {
			return false
		}
	}
	return true
}

// Statement works out every month of a driver's ledger from the first one up
// to and including `upTo`, carrying the advance balance and the financial-year
// TDS totals forward month by month. The last element is the payslip for
// `upTo`. Nothing is stored between months: change an entry in March and
// every month after it is worked out again.
func (b *Book) Statement(driverID string, upTo Month) ([]Payslip, error) {
	d, ok := b.Driver(driverID)
	if !ok {
		return nil, errors.New("no such driver")
	}
	first := b.firstMonth(d)
	if upTo.Before(first) {
		return nil, fmt.Errorf("%s has nothing on the ledger before %s", d.Name, first.Label())
	}
	// Group the driver's entries by month once.
	byMonth := map[Month][]Entry{}
	for _, e := range b.Entries {
		if e.DriverID != d.ID {
			continue
		}
		t, err := ParseDate(e.Date)
		if err != nil {
			continue // ValidateEntry keeps these out; a hand-edited file is skipped, not crashed on
		}
		byMonth[MonthOf(t)] = append(byMonth[MonthOf(t)], e)
	}

	var out []Payslip
	var balance Paise
	fy := -1
	var paidThisFY, untaxedThisFY Paise

	for m := first; !upTo.Before(m); m = m.Next() {
		if m.FinancialYear() != fy {
			fy = m.FinancialYear()
			paidThisFY, untaxedThisFY = 0, 0
		}
		p := b.month(d, m, byMonth[m], balance)

		// TDS on a contract payment.
		p.TDS = b.tds(d, m, p.Gross, paidThisFY, untaxedThisFY)
		if d.Engagement == Contractor && !d.SmallTransporter { // counted even while the payer need not deduct
			paidThisFY += p.Gross
			untaxedThisFY += p.Gross - p.TDS.Base
		}
		b.settle(&p, d)
		if d.Engagement == Contractor && !d.SmallTransporter && p.Gross > 0 {
			if w := b.Settings.payerWarning(m, p.TDS.Amount); w != "" {
				p.Warnings = append(p.Warnings, w)
			}
		}
		balance = p.Advance.Closing
		out = append(out, p)
	}
	return out, nil
}

// Payslip is the payslip for one driver and month.
func (b *Book) Payslip(driverID string, m Month) (Payslip, error) {
	all, err := b.Statement(driverID, m)
	if err != nil {
		return Payslip{}, err
	}
	return all[len(all)-1], nil
}

// month collects one month's earnings, deductions and advance movements.
func (b *Book) month(d Driver, m Month, entries []Entry, opening Paise) Payslip {
	p := Payslip{
		Month: m.String(), MonthLabel: m.Label(), Driver: d, Fleet: b.Settings.Fleet,
		Trips: []TripLine{}, Additions: []Line{}, Deductions: []Line{}, Warnings: []string{},
		Advance: AdvanceMovement{Opening: opening},
	}
	if d.employedIn(m) {
		p.Base = d.BasePerMonth
	}
	for _, e := range entries {
		switch e.Kind {
		case Trip:
			t := TripLine{EntryID: e.ID, Date: e.Date, Route: e.Route, Days: e.Days, Nights: e.HaltNights, Bata: e.Bata(), Halt: e.Halt()}
			p.Trips = append(p.Trips, t)
			p.Bata += t.Bata
			p.Halt += t.Halt
			p.TripDays += e.Days
			p.HaltNights += e.HaltNights
		case Allowance:
			p.Additions = append(p.Additions, Line{Label: labelOr(e.Note, "Allowance"), Amount: e.Amount, Date: e.Date, EntryID: e.ID})
		case Fuel:
			if e.Amount > 0 {
				p.Additions = append(p.Additions, Line{Label: labelOr(e.Note, "Fuel adjustment"), Amount: e.Amount, Date: e.Date, EntryID: e.ID})
			} else {
				p.Deductions = append(p.Deductions, Line{Label: labelOr(e.Note, "Fuel shortage"), Amount: -e.Amount, Date: e.Date, EntryID: e.ID})
			}
		case Deduction:
			p.Deductions = append(p.Deductions, Line{Label: labelOr(e.Note, "Deduction"), Amount: e.Amount, Date: e.Date, EntryID: e.ID})
		case Advance:
			p.Advance.Given += e.Amount
		case Repayment:
			p.Advance.Repaid += e.Amount
		}
	}
	p.Gross = p.Base + p.Bata + p.Halt
	for _, l := range p.Additions {
		p.Gross += l.Amount
	}
	for _, l := range p.Deductions {
		p.OtherDeductions += l.Amount
	}
	return p
}

func labelOr(note, fallback string) string {
	if note == "" {
		return fallback
	}
	return note
}

// tds works out the contract-payment TDS for one month. A payment above the
// single limit is taxed on its own: earlier and later payments within the limit
// stay free of it. Once the financial year's total is above the yearly limit,
// TDS is due on this payment, on every earlier payment that year on which none
// was deducted, and on every payment after it for the rest of the year.
func (b *Book) tds(d Driver, m Month, gross, paidBefore, untaxed Paise) TDS {
	r := b.Settings.TDS
	t := TDS{FY: FYLabel(m.FinancialYear()), PaidBefore: paidBefore, Payment: gross}
	switch {
	case d.Engagement != Contractor:
		t.Reason = "Employee: tax on salary depends on the whole year's income and is not worked out here."
		return t
	case d.SmallTransporter:
		t.Reason = "Marked as a small transporter (ten or fewer goods carriages, declaration and PAN given): no contract-payment TDS."
		return t
	case b.Settings.payerIn(m).Kind == PayerIndividualUnder:
		t.Reason = "No TDS: you pay as an individual or HUF, and last year's turnover was not above ₹1 crore (business) or ₹50 lakh (profession)."
		return t
	}
	t.Applies = true
	t.Rule = tdsRule(m, d)
	t.RateBP = r.IndividualBP
	if d.PayeeKind == OtherPayee {
		t.RateBP = r.OtherBP
	}
	if !d.PANOnFile {
		t.RateBP = r.NoPANBP
	}
	if gross <= 0 {
		t.Reason = "Nothing paid this month."
		return t
	}
	switch {
	case paidBefore+gross > r.AnnualLimit:
		t.Base = gross + untaxed
		t.CatchUpBase = untaxed
		t.Reason = fmt.Sprintf("Payments this %s now total %s, above the yearly limit of %s: TDS on every payment of the year.", t.FY, paidBefore+gross, r.AnnualLimit)
	case m.String() < b.SingleLimitAloneFrom && ((gross > r.SingleLimit && untaxed > 0) || (gross <= r.SingleLimit && paidBefore > untaxed)):
		t.Base = gross + untaxed
		t.CatchUpBase = untaxed
		excess := t.Base
		if gross > r.SingleLimit {
			excess = untaxed
		}
		t.Reason = fmt.Sprintf("Kept as this payslip was issued: one payment above %s brought in the whole year. The law taxes only the payment above that limit, so TDS was taken on %s more than it asks.", r.SingleLimit, excess)
	case gross > r.SingleLimit:
		t.Base = gross
		t.Reason = fmt.Sprintf("This payment is above the single-payment limit of %s: TDS on this payment only, while the year's total is not above %s.", r.SingleLimit, r.AnnualLimit)
	default:
		t.Reason = fmt.Sprintf("Below both limits so far this %s (%s of %s).", t.FY, paidBefore+gross, r.AnnualLimit)
		return t
	}
	t.Triggered = true
	t.Amount = basisPointsRoundedToRupee(t.Base, t.RateBP)
	return t
}

// settle takes the advance recovery, works out net pay and closes the advance
// account for the month.
//
// The order is fixed: gross pay; less the month's own deductions and TDS, which
// for an employee stop at the deduction cap; less advance recovery, which is
// limited three ways — by the driver's monthly recovery plan, by what is left
// of the deduction cap, and by what is left of the pay. Anything that cannot be
// taken goes onto the advance balance rather than vanishing.
func (b *Book) settle(p *Payslip, d Driver) {
	a := &p.Advance
	available := a.Opening + a.Given - a.Repaid
	if available < 0 {
		// The driver repaid more than they owed: hand the excess back.
		a.Refunded = -available
		available = 0
	}

	wanted := available
	if d.RecoveryPerMonth > 0 && d.RecoveryPerMonth < wanted {
		wanted = d.RecoveryPerMonth
	}
	p.Cap = percentOf(p.Gross, b.Settings.DeductionCapPct)
	p.CapNote = b.Settings.capNote(d, p.Month)
	due := p.OtherDeductions + p.TDS.Amount
	fixed := due
	if b.Settings.capCoversAll(d, p.Month) {
		fixed = min(due, p.Cap)
	}
	a.Shortfall = due - fixed
	room := p.Cap - fixed
	if room < 0 {
		room = 0
	}
	left := p.Gross - fixed
	if left < 0 {
		left = 0
	}
	a.Recovered = min(wanted, room, left)
	if wanted > a.Recovered && available > 0 {
		// Only report held-back recovery against what the plan asked for.
		a.HeldBack = wanted - a.Recovered
	}

	net := p.Gross - fixed - a.Recovered + a.Refunded
	if net < 0 {
		a.Shortfall += -net
		net = 0
	}
	p.Net = net
	a.Closing = available - a.Recovered + a.Shortfall

	if due > fixed && p.Gross > 0 {
		p.Warnings = append(p.Warnings, fmt.Sprintf(
			"Deductions of %s are more than %d%% of gross pay. %s is taken this month and %s carries forward on the advance balance.",
			due, b.Settings.DeductionCapPct, fixed, a.Shortfall))
	}
	if fixed > p.Cap && p.Gross > 0 {
		p.Warnings = append(p.Warnings, fmt.Sprintf(
			"Deductions and TDS (%s) are more than %d%% of gross pay (%s) before any advance is recovered.",
			fixed, b.Settings.DeductionCapPct, p.Cap))
	}
	if a.HeldBack > 0 {
		p.Warnings = append(p.Warnings, fmt.Sprintf(
			"%s of planned advance recovery could not be taken this month (the %d%% deduction cap, or not enough pay) and carries forward.",
			a.HeldBack, b.Settings.DeductionCapPct))
	}
	if a.Shortfall > 0 && (due == fixed || p.Gross <= 0) {
		p.Warnings = append(p.Warnings, fmt.Sprintf(
			"Deductions exceed this month's pay; %s is added to the advance balance.", a.Shortfall))
	}
	if d.Engagement == Employee && p.Base > 0 && p.Base < b.Settings.MinWageMonthly {
		p.Warnings = append(p.Warnings, fmt.Sprintf(
			"Base pay %s is below your minimum-wage reference of %s. Check which components your state's notification counts.",
			p.Base, b.Settings.MinWageMonthly))
	}
}

// MonthSummary is every driver's payslip for one month, with totals: the
// payday sheet.
type MonthSummary struct {
	Month      string    `json:"month"`
	MonthLabel string    `json:"monthLabel"`
	Payslips   []Payslip `json:"payslips"`
	Totals     Totals    `json:"totals"`
}

// Totals add up a month's payslips.
type Totals struct {
	Base            Paise `json:"base"`
	Gross           Paise `json:"gross"`
	Bata            Paise `json:"bata"`
	Halt            Paise `json:"halt"`
	OtherDeductions Paise `json:"otherDeductions"`
	TDS             Paise `json:"tds"`
	Recovered       Paise `json:"recovered"`
	Shortfall       Paise `json:"shortfall"` // deductions not taken, carried forward
	Net             Paise `json:"net"`
	AdvanceOut      Paise `json:"advanceOut"` // total advance balance carried forward
}

// Month is the payday sheet: every driver who was employed in the month or
// has an entry in it.
func (b *Book) Month(m Month) MonthSummary {
	out := MonthSummary{Month: m.String(), MonthLabel: m.Label(), Payslips: []Payslip{}}
	for _, d := range b.Drivers {
		if m.Before(b.firstMonth(d)) {
			continue
		}
		p, err := b.Payslip(d.ID, m)
		if err != nil {
			continue
		}
		if !d.employedIn(m) && p.Gross == 0 && p.Advance.Given == 0 && p.Advance.Repaid == 0 &&
			p.OtherDeductions == 0 && p.Advance.Closing == 0 {
			continue // left and fully settled: nothing to show
		}
		out.Payslips = append(out.Payslips, p)
		t := &out.Totals
		t.Base += p.Base
		t.Gross += p.Gross
		t.Bata += p.Bata
		t.Halt += p.Halt
		t.OtherDeductions += p.OtherDeductions
		t.TDS += p.TDS.Amount
		t.Recovered += p.Advance.Recovered
		t.Shortfall += p.Advance.Shortfall
		t.Net += p.Net
		t.AdvanceOut += p.Advance.Closing
	}
	return out
}
