package ledger

import (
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
