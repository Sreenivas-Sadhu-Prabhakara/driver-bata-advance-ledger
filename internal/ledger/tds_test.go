package ledger

import (
	"strings"
	"testing"
)

// contractor pays 1,000 a day of bata and no base, so each month's gross is
// set by the trip days recorded.
func contractor(t *testing.T, b *Book, d Driver, monthDays map[string]int) Driver {
	t.Helper()
	d.Engagement = Contractor
	d.StartMonth = "2026-04"
	d = mustDriver(t, b, d)
	for month, days := range monthDays {
		mustEntry(t, b, Entry{DriverID: d.ID, Date: month + "-10", Kind: Trip, Days: days, BataPerDay: rs(1000)})
	}
	return d
}

func TestTDSAggregateLimitSweepsInEarlierPayments(t *testing.T) {
	b := New()
	d := contractor(t, b, Driver{Name: "Owner-driver", PANOnFile: true}, map[string]int{
		"2026-04": 20, "2026-05": 25, "2026-06": 25, "2026-07": 25, "2026-08": 25, "2026-09": 10, "2027-04": 10,
	})
	want := map[string]Paise{
		"2026-04": 0, "2026-05": 0, "2026-06": 0, "2026-07": 0,
		// 95,000 paid so far + 25,000 = 1,20,000 > 1,00,000: 1% on the whole 1,20,000.
		"2026-08": rs(1200),
		// once crossed, every later payment that year
		"2026-09": rs(100),
		// a new financial year starts clean
		"2027-04": 0,
	}
	for month, tds := range want {
		p := mustSlip(t, b, d.ID, month)
		if p.TDS.Amount != tds {
			t.Errorf("%s: TDS %s, want %s (%s)", month, p.TDS.Amount, tds, p.TDS.Reason)
		}
	}
	aug := mustSlip(t, b, d.ID, "2026-08")
	if aug.TDS.Base != rs(120000) || aug.TDS.CatchUpBase != rs(95000) || !aug.TDS.Triggered {
		t.Fatalf("august working %+v", aug.TDS)
	}
	if aug.Net != rs(25000-1200) {
		t.Fatalf("august net %s", aug.Net)
	}
}

func TestTDSSinglePaymentLimitAndRates(t *testing.T) {
	cases := []struct {
		name string
		d    Driver
		want Paise
	}{
		{"individual with PAN", Driver{Name: "A", PANOnFile: true}, rs(350)},
		{"firm with PAN", Driver{Name: "B", PANOnFile: true, PayeeKind: OtherPayee}, rs(700)},
		{"no PAN", Driver{Name: "C"}, rs(7000)},
		{"small transporter", Driver{Name: "D", PANOnFile: true, SmallTransporter: true}, 0},
	}
	for _, c := range cases {
		b := New()
		d := contractor(t, b, c.d, map[string]int{"2026-04": 35})
		p := mustSlip(t, b, d.ID, "2026-04")
		if p.TDS.Amount != c.want {
			t.Errorf("%s: TDS on 35,000 = %s, want %s", c.name, p.TDS.Amount, c.want)
		}
	}
}

// One payment above the single limit is taxed alone. The small payments around
// it are taxed only once the year's total is above the yearly limit.
func TestSingleLimitTaxesOnlyThatPayment(t *testing.T) {
	b := New()
	d := contractor(t, b, Driver{Name: "A", PANOnFile: true}, map[string]int{
		"2026-04": 10, "2026-05": 35, "2026-06": 10, "2026-07": 30, "2026-08": 15, "2026-09": 5})
	want := map[string]Paise{"2026-04": 0, "2026-05": rs(350), "2026-06": 0, "2026-07": 0,
		"2026-08": 0,       // exactly 1,00,000
		"2026-09": rs(700), // 1,05,000 less the 35,000 already taxed
	}
	for month, tds := range want {
		if p := mustSlip(t, b, d.ID, month); p.TDS.Amount != tds {
			t.Errorf("%s: TDS %s, want %s (%s)", month, p.TDS.Amount, tds, p.TDS.Reason)
		}
	}
}

func TestTDSLimitsAreTheOwnersToEdit(t *testing.T) {
	b := New()
	b.Settings.TDS.SingleLimit = rs(50000)
	d := contractor(t, b, Driver{Name: "A", PANOnFile: true}, map[string]int{"2026-04": 35})
	if p := mustSlip(t, b, d.ID, "2026-04"); p.TDS.Amount != 0 {
		t.Fatalf("raised single limit ignored: %s", p.TDS.Amount)
	}
}

func TestTDSCountsTowardsTheDeductionCap(t *testing.T) {
	b := New()
	d := contractor(t, b, Driver{Name: "C", RecoveryPerMonth: 0}, map[string]int{"2026-04": 35})
	mustEntry(t, b, Entry{DriverID: d.ID, Date: "2026-04-01", Kind: Advance, Amount: rs(20000)})
	p := mustSlip(t, b, d.ID, "2026-04")
	// 35,000 gross; cap 17,500; TDS at 20% (no PAN) 7,000; recovery room 10,500.
	if p.TDS.Amount != rs(7000) || p.Advance.Recovered != rs(10500) || p.Net != rs(17500) || p.Advance.Closing != rs(9500) {
		t.Fatalf("tds %s recovered %s net %s closing %s", p.TDS.Amount, p.Advance.Recovered, p.Net, p.Advance.Closing)
	}
}

func TestTDSDependsOnWhoPays(t *testing.T) {
	cases := []struct {
		kind PayerKind
		want Paise
	}{{PayerDeducts, rs(350)}, {PayerIndividualOver, rs(350)}, {PayerIndividualUnder, 0}, {"", rs(350)}}
	for _, c := range cases {
		b := New()
		if c.kind != "" {
			b.Settings.Payers = []Payer{{From: "2026-04", Kind: c.kind}}
		}
		d := contractor(t, b, Driver{Name: "A", PANOnFile: true}, map[string]int{"2026-04": 35})
		p := mustSlip(t, b, d.ID, "2026-04")
		if p.TDS.Amount != c.want || (c.kind == "") != (len(p.Warnings) == 1) {
			t.Errorf("payer %q: TDS %s, want %s; warnings %v", c.kind, p.TDS.Amount, c.want, p.Warnings)
		}
	}
}

func TestAnIndividualsAnswerIsAskedAgainEachYear(t *testing.T) {
	b := New()
	b.Settings.Payers = []Payer{{From: "2026-12", Kind: PayerIndividualUnder}}
	d := contractor(t, b, Driver{Name: "A", PANOnFile: true}, map[string]int{"2027-03": 5, "2027-04": 5})
	if p := mustSlip(t, b, d.ID, "2027-03"); len(p.Warnings) != 0 {
		t.Errorf("march: %v", p.Warnings)
	}
	if p := mustSlip(t, b, d.ID, "2027-04"); len(p.Warnings) != 1 || !strings.Contains(p.Warnings[0], "Answer again for FY 2027-28") {
		t.Errorf("april: %v", p.Warnings)
	}
}

func TestPaymentsCountEvenWhileThePayerNeedNotDeduct(t *testing.T) {
	b := New()
	b.Settings.Payers = []Payer{{From: "2026-04", Kind: PayerIndividualUnder}, {From: "2026-09", Kind: PayerDeducts}}
	d := contractor(t, b, Driver{Name: "A", PANOnFile: true}, map[string]int{"2026-04": 40, "2026-05": 40, "2026-09": 25})
	if p := mustSlip(t, b, d.ID, "2026-09"); p.TDS.Base != rs(105000) || p.TDS.Amount != rs(1050) {
		t.Fatalf("september working %+v", p.TDS)
	}
}

func TestProvisionFollowsTheMonth(t *testing.T) {
	b := New()
	d := mustDriver(t, b, Driver{Name: "A", Engagement: Contractor, PayeeKind: OtherPayee, BasePerMonth: rs(40000), StartMonth: "2026-03"})
	if p := mustSlip(t, b, d.ID, "2026-03"); p.TDS.Rule != "Section 194C, Income-tax Act 1961; no-PAN rate under section 206AA" {
		t.Errorf("march: %s", p.TDS.Rule)
	}
	if p := mustSlip(t, b, d.ID, "2026-04"); p.TDS.Rule != "Section 393(1), Table Sl. No. 6(i), Income-tax Act 2025, payment code 1024; no-PAN rate under section 397(2)" {
		t.Errorf("april: %s", p.TDS.Rule)
	}
	d.PayeeKind, d.PANOnFile = Individual, true
	mustDriver(t, b, d)
	if p := mustSlip(t, b, d.ID, "2026-04"); p.TDS.Rule != "Section 393(1), Table Sl. No. 6(i), Income-tax Act 2025, payment code 1023" {
		t.Errorf("april, individual: %s", p.TDS.Rule)
	}
}

// Contract payments are not wages: the 50% cap on deductions limits only the
// advance recovery, as the owner set it.
func TestTheCapDoesNotHoldBackAContractorsDeductions(t *testing.T) {
	b := New()
	d := contractor(t, b, Driver{Name: "A", PANOnFile: true}, map[string]int{"2026-04": 10})
	mustEntry(t, b, Entry{DriverID: d.ID, Date: "2026-04-11", Kind: Deduction, Amount: rs(8000)})
	if p := mustSlip(t, b, d.ID, "2026-04"); p.Net != rs(2000) || p.Advance.Closing != 0 {
		t.Fatalf("net %s closing %s", p.Net, p.Advance.Closing)
	}
}

func TestPayerAnswersAreChecked(t *testing.T) {
	for _, bad := range [][]Payer{{{From: "x", Kind: PayerDeducts}}, {{From: "2026-04", Kind: "maybe"}},
		{{From: "2026-04", Kind: PayerDeducts}, {From: "2026-04", Kind: PayerIndividualOver}}} {
		s := DefaultSettings()
		s.Payers = bad
		if ValidateSettings(s) == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
}
