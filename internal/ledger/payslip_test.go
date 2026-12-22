package ledger

import (
	"bytes"
	"encoding/csv"
	"strings"
	"testing"
)

func rs(r int64) Paise { return Paise(r * 100) }

func mustDriver(t *testing.T, b *Book, d Driver) Driver {
	t.Helper()
	saved, err := b.PutDriver(d)
	if err != nil {
		t.Fatalf("PutDriver: %v", err)
	}
	return saved
}

func mustEntry(t *testing.T, b *Book, e Entry) Entry {
	t.Helper()
	saved, err := b.PutEntry(e)
	if err != nil {
		t.Fatalf("PutEntry %+v: %v", e, err)
	}
	return saved
}

func mustSlip(t *testing.T, b *Book, id, month string) Payslip {
	t.Helper()
	m, err := ParseMonth(month)
	if err != nil {
		t.Fatal(err)
	}
	p, err := b.Payslip(id, m)
	if err != nil {
		t.Fatalf("Payslip %s: %v", month, err)
	}
	return p
}

// workedExample is the README's example: a salaried driver with an advance,
// two months of trips, a fuel shortage and a cash repayment.
func workedExample(t *testing.T) (*Book, Driver) {
	t.Helper()
	b := New()
	b.Settings.Fleet = "Sri Ganesh Transport"
	d := mustDriver(t, b, Driver{Name: "Ramesh K", Phone: "98765 43210", Vehicle: "KA-01-AB-1234",
		Engagement: Employee, BasePerMonth: rs(15000), BataPerDay: rs(500), HaltPerNight: rs(300),
		StartMonth: "2026-10"})
	mustEntry(t, b, Entry{DriverID: d.ID, Date: "2026-10-05", Kind: Advance, Amount: rs(10000), Note: "School fees"})
	mustEntry(t, b, Entry{DriverID: d.ID, Date: "2026-10-10", Kind: Trip, Route: "Bengaluru–Chennai",
		Days: 3, BataPerDay: rs(500), HaltNights: 2, HaltPerNight: rs(300)})
	mustEntry(t, b, Entry{DriverID: d.ID, Date: "2026-11-03", Kind: Trip, Route: "Bengaluru–Hyderabad",
		Days: 4, BataPerDay: rs(500), HaltNights: 3, HaltPerNight: rs(300)})
	mustEntry(t, b, Entry{DriverID: d.ID, Date: "2026-11-15", Kind: Trip, Route: "Local run, Peenya", BataFixed: rs(1200)})
	mustEntry(t, b, Entry{DriverID: d.ID, Date: "2026-11-18", Kind: Fuel, Amount: -rs(500), Note: "Diesel shortage 5 L"})
	mustEntry(t, b, Entry{DriverID: d.ID, Date: "2026-11-20", Kind: Advance, Amount: rs(2000)})
	mustEntry(t, b, Entry{DriverID: d.ID, Date: "2026-11-25", Kind: Repayment, Amount: rs(450)})
	return b, d
}

func TestWorkedExampleOctober(t *testing.T) {
	b, d := workedExample(t)
	p := mustSlip(t, b, d.ID, "2026-10")
	// 15,000 base + 3 days × 500 + 2 nights × 300 = 17,100.
	if p.Gross != rs(17100) || p.Bata != rs(1500) || p.Halt != rs(600) {
		t.Fatalf("gross %s bata %s halt %s", p.Gross, p.Bata, p.Halt)
	}
	// Cap 50% = 8,550; the full 10,000 advance cannot come out in one month.
	if p.Cap != rs(8550) || p.Advance.Recovered != rs(8550) || p.Advance.HeldBack != rs(1450) {
		t.Fatalf("cap %s recovered %s held %s", p.Cap, p.Advance.Recovered, p.Advance.HeldBack)
	}
	if p.Net != rs(8550) || p.Advance.Closing != rs(1450) {
		t.Fatalf("net %s closing %s", p.Net, p.Advance.Closing)
	}
	if len(p.Warnings) != 1 || !strings.Contains(p.Warnings[0], "carries forward") {
		t.Fatalf("warnings %v", p.Warnings)
	}
	if p.TDS.Applies || p.TDS.Amount != 0 {
		t.Fatal("an employee gets no contract-payment TDS")
	}
}

func TestWorkedExampleNovember(t *testing.T) {
	b, d := workedExample(t)
	p := mustSlip(t, b, d.ID, "2026-11")
	// 15,000 + (4 × 500 + 1,200 flat) + 3 × 300 = 19,100.
	if p.Gross != rs(19100) || p.Bata != rs(3200) || p.Halt != rs(900) || p.TripDays != 4 || p.HaltNights != 3 {
		t.Fatalf("gross %s bata %s halt %s days %d nights %d", p.Gross, p.Bata, p.Halt, p.TripDays, p.HaltNights)
	}
	a := p.Advance
	// Opening 1,450 carried from October, + 2,000 given − 450 repaid = 3,000, all recoverable.
	if a.Opening != rs(1450) || a.Given != rs(2000) || a.Repaid != rs(450) || a.Recovered != rs(3000) || a.Closing != 0 {
		t.Fatalf("advance %+v", a)
	}
	if p.OtherDeductions != rs(500) || p.Net != rs(15600) {
		t.Fatalf("deductions %s net %s", p.OtherDeductions, p.Net)
	}
	if len(p.Warnings) != 0 {
		t.Fatalf("unexpected warnings %v", p.Warnings)
	}
}

func TestMoneyIsConservedEveryMonth(t *testing.T) {
	b, d := workedExample(t)
	all, err := b.Statement(d.ID, Month{2027, 2})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range all {
		a := p.Advance
		// pay identity
		if p.Net != p.Gross-p.OtherDeductions-p.TDS.Amount-a.Recovered+a.Refunded+a.Shortfall {
			t.Errorf("%s: net %s does not add up", p.Month, p.Net)
		}
		// advance identity
		if a.Closing != a.Opening+a.Given-a.Repaid-a.Recovered+a.Shortfall+a.Refunded {
			t.Errorf("%s: closing %s does not add up", p.Month, a.Closing)
		}
		if a.Closing < 0 || p.Net < 0 {
			t.Errorf("%s: negative closing or net", p.Month)
		}
	}
	if len(all) != 5 || all[4].Base != rs(15000) {
		t.Fatalf("statement runs Oct–Feb with base pay each month: %d months", len(all))
	}
}

func TestRecoveryPlanLimitsEachMonth(t *testing.T) {
	b := New()
	d := mustDriver(t, b, Driver{Name: "Suresh", BasePerMonth: rs(20000), RecoveryPerMonth: rs(2000), StartMonth: "2026-04"})
	mustEntry(t, b, Entry{DriverID: d.ID, Date: "2026-04-02", Kind: Advance, Amount: rs(5000)})
	all, err := b.Statement(d.ID, Month{2026, 7})
	if err != nil {
		t.Fatal(err)
	}
	wantRecovered := []Paise{rs(2000), rs(2000), rs(1000), 0}
	wantClosing := []Paise{rs(3000), rs(1000), 0, 0}
	for i, p := range all {
		if p.Advance.Recovered != wantRecovered[i] || p.Advance.Closing != wantClosing[i] || p.Advance.HeldBack != 0 {
			t.Errorf("%s: recovered %s closing %s held %s", p.Month, p.Advance.Recovered, p.Advance.Closing, p.Advance.HeldBack)
		}
	}
}

func TestShortfallGoesOntoTheBalance(t *testing.T) {
	b := New()
	d := mustDriver(t, b, Driver{Name: "Trip-only", StartMonth: "2026-05"})
	mustEntry(t, b, Entry{DriverID: d.ID, Date: "2026-05-04", Kind: Trip, BataFixed: rs(1000)})
	mustEntry(t, b, Entry{DriverID: d.ID, Date: "2026-05-09", Kind: Deduction, Amount: rs(3000), Note: "Mirror damage"})
	p := mustSlip(t, b, d.ID, "2026-05")
	// Half of 1,000 may be taken; 2,500 of the 3,000 waits.
	if p.Net != rs(500) || p.Advance.Shortfall != rs(2500) || p.Advance.Closing != rs(2500) {
		t.Fatalf("net %s shortfall %s closing %s", p.Net, p.Advance.Shortfall, p.Advance.Closing)
	}
	if len(p.Warnings) != 1 || !strings.Contains(p.Warnings[0], "₹2,500.00 carries forward") {
		t.Fatalf("want one cap warning, got %v", p.Warnings)
	}
	if text := p.Text(); !strings.Contains(text, "Not taken this month, carried forward: -₹2,500") {
		t.Fatalf("the message does not say what was carried forward:\n%s", text)
	}
	// Next month the shortfall is recovered like an advance.
	mustEntry(t, b, Entry{DriverID: d.ID, Date: "2026-06-04", Kind: Trip, BataFixed: rs(5000)})
	june := mustSlip(t, b, d.ID, "2026-06")
	if june.Advance.Opening != rs(2500) || june.Advance.Recovered != rs(2500) || june.Net != rs(2500) {
		t.Fatalf("june %+v net %s", june.Advance, june.Net)
	}
}

func TestOverRepaymentIsHandedBack(t *testing.T) {
	b := New()
	d := mustDriver(t, b, Driver{Name: "Over", BasePerMonth: rs(10000), StartMonth: "2026-05"})
	mustEntry(t, b, Entry{DriverID: d.ID, Date: "2026-05-04", Kind: Advance, Amount: rs(1000)})
	mustEntry(t, b, Entry{DriverID: d.ID, Date: "2026-05-05", Kind: Repayment, Amount: rs(1500)})
	p := mustSlip(t, b, d.ID, "2026-05")
	if p.Advance.Refunded != rs(500) || p.Net != rs(10500) || p.Advance.Closing != 0 {
		t.Fatalf("refunded %s net %s closing %s", p.Advance.Refunded, p.Net, p.Advance.Closing)
	}
}

func TestRateChangeDoesNotRewritePastTrips(t *testing.T) {
	b, d := workedExample(t)
	before := mustSlip(t, b, d.ID, "2026-10").Gross
	d.BataPerDay = rs(900)
	d.HaltPerNight = rs(900)
	mustDriver(t, b, d)
	if after := mustSlip(t, b, d.ID, "2026-10").Gross; after != before {
		t.Fatalf("October gross changed from %s to %s after a rate edit", before, after)
	}
}

func TestEndMonthStopsBasePay(t *testing.T) {
	b, d := workedExample(t)
	d.EndMonth = "2026-11"
	mustDriver(t, b, d)
	dec := mustSlip(t, b, d.ID, "2026-12")
	if dec.Base != 0 {
		t.Fatalf("base pay after the end month: %s", dec.Base)
	}
	sum := b.Month(Month{2027, 1})
	if len(sum.Payslips) != 0 {
		t.Fatalf("a settled leaver still on the payday sheet: %d", len(sum.Payslips))
	}
}

func TestMinimumWageWarning(t *testing.T) {
	b, d := workedExample(t)
	b.Settings.MinWageMonthly = rs(16000)
	p := mustSlip(t, b, d.ID, "2026-11")
	found := false
	for _, w := range p.Warnings {
		found = found || strings.Contains(w, "minimum-wage reference")
	}
	if !found {
		t.Fatalf("no minimum-wage warning: %v", p.Warnings)
	}
}

func TestMonthSummaryTotals(t *testing.T) {
	b, d := workedExample(t)
	other := mustDriver(t, b, Driver{Name: "Anil", BasePerMonth: rs(12000), StartMonth: "2026-11"})
	_ = other
	s := b.Month(Month{2026, 11})
	if len(s.Payslips) != 2 {
		t.Fatalf("want 2 payslips, got %d", len(s.Payslips))
	}
	if s.Totals.Gross != rs(19100+12000) || s.Totals.Net != rs(15600+12000) || s.Totals.Recovered != rs(3000) {
		t.Fatalf("totals %+v", s.Totals)
	}
	// Before anyone started, the sheet is empty.
	if got := b.Month(Month{2026, 9}); len(got.Payslips) != 0 {
		t.Fatalf("September has %d payslips", len(got.Payslips))
	}
	_ = d
}

func TestPayslipText(t *testing.T) {
	b, d := workedExample(t)
	p := mustSlip(t, b, d.ID, "2026-11")
	text := p.Text()
	for _, want := range []string{
		"*Payslip — Nov 2026*", "Sri Ganesh Transport", "Driver: Ramesh K · KA-01-AB-1234",
		"Base pay: ₹15,000", "Trip bata (2 trips, 4 days): ₹3,200", "Halt allowance (3 nights): ₹900",
		"*Gross: ₹19,100*", "Diesel shortage 5 L: ₹500", "Advance recovered: ₹3,000",
		"*Net pay: ₹15,600*", "Opening balance: ₹1,450", "*Balance carried forward: ₹0*",
		"03 Nov Bengaluru–Hyderabad, 4 days: ₹2,000 + 3 nights halt ₹900",
		"15 Nov Local run, Peenya, flat bata: ₹1,200",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("payslip text is missing %q\n%s", want, text)
		}
	}
	link := p.WhatsAppLink()
	if !strings.HasPrefix(link, "https://wa.me/919876543210?text=") || strings.Contains(link, "+") || strings.Contains(link, " ") {
		t.Fatalf("bad link %s", link)
	}
}

func TestMonthCSV(t *testing.T) {
	b, d := workedExample(t)
	d.Name = "=cmd()"
	mustDriver(t, b, d)
	var buf bytes.Buffer
	if err := WriteMonthCSV(&buf, b.Month(Month{2026, 11})); err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(&buf).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 || rows[1][1] != "'=cmd()" || rows[1][11] != "19100.00" || rows[2][1] != "TOTAL" || rows[2][19] != "15600.00" {
		t.Fatalf("csv rows %v", rows)
	}
}

// Gross less deductions is not net once the cap holds some back, so the sheet
// must show what was carried forward, and the slip which rule the cap is.
func TestSheetShowsDeductionsCarriedForward(t *testing.T) {
	b := New()
	d := mustDriver(t, b, Driver{Name: "A", BasePerMonth: rs(12000), StartMonth: "2026-12"})
	mustEntry(t, b, Entry{DriverID: d.ID, Date: "2026-12-09", Kind: Deduction, Amount: rs(8000)})
	m, _ := ParseMonth("2026-12")
	sheet := b.Month(m)
	if x := sheet.Totals; x.Shortfall != rs(2000) || x.Gross-x.OtherDeductions-x.TDS-x.Recovered+x.Shortfall != x.Net {
		t.Fatalf("totals do not add up: %+v", x)
	}
	var out strings.Builder
	if err := WriteMonthCSV(&out, sheet); err != nil {
		t.Fatal(err)
	}
	for i, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if want := []string{"deductions_carried_forward", "2000", "2000"}[i]; !strings.HasSuffix(strings.TrimSuffix(line, ".00"), ","+want) {
			t.Errorf("line %d ends %q, want %s", i, line, want)
		}
	}
	if note := sheet.Payslips[0].CapNote; !strings.Contains(note, "Code on Wages 2019, s.18") {
		t.Errorf("cap note: %q", note)
	}
}
