package ledger

import (
	"testing"
)

func TestDriverValidation(t *testing.T) {
	b := New()
	bad := []Driver{
		{StartMonth: "2026-04"},
		{Name: "x"},
		{Name: "x", StartMonth: "2026-04", EndMonth: "2026-03"},
		{Name: "x", StartMonth: "2026-04", Phone: "12345"},
		{Name: "x", StartMonth: "2026-04", Engagement: "casual"},
		{Name: "x", StartMonth: "2026-04", BasePerMonth: -1},
		{Name: "x", StartMonth: "2026-04", ID: "../etc"},
	}
	for _, d := range bad {
		if _, err := b.PutDriver(d); err == nil {
			t.Errorf("accepted %+v", d)
		}
	}
	d, err := b.PutDriver(Driver{Name: " Ravi ", StartMonth: "2026-04"})
	if err != nil {
		t.Fatal(err)
	}
	if d.ID == "" || d.Name != "Ravi" || d.Engagement != Employee || d.PayeeKind != Individual {
		t.Fatalf("defaults not applied: %+v", d)
	}
	d.Vehicle = "TN-09"
	if _, err := b.PutDriver(d); err != nil || len(b.Drivers) != 1 || b.Drivers[0].Vehicle != "TN-09" {
		t.Fatalf("update by id failed: %v %+v", err, b.Drivers)
	}
}

func TestEntryValidation(t *testing.T) {
	b := New()
	d := mustDriver(t, b, Driver{Name: "Ravi", StartMonth: "2026-04"})
	bad := []Entry{
		{DriverID: "nobody", Date: "2026-04-01", Kind: Advance, Amount: 100},
		{DriverID: d.ID, Date: "2026-04-31", Kind: Advance, Amount: 100},
		{DriverID: d.ID, Date: "2026-04-01", Kind: Advance},
		{DriverID: d.ID, Date: "2026-04-01", Kind: Repayment, Amount: -5},
		{DriverID: d.ID, Date: "2026-04-01", Kind: Fuel},
		{DriverID: d.ID, Date: "2026-04-01", Kind: Trip},
		{DriverID: d.ID, Date: "2026-04-01", Kind: Trip, Days: 2, HaltNights: 3},
		{DriverID: d.ID, Date: "2026-04-01", Kind: Trip, Days: 99},
		{DriverID: d.ID, Date: "2026-04-01", Kind: "bonus", Amount: 100},
		{DriverID: d.ID, Date: "2026-04-01", Kind: Allowance, Amount: maxAmount + 1},
	}
	for _, e := range bad {
		if _, err := b.PutEntry(e); err == nil {
			t.Errorf("accepted %+v", e)
		}
	}
	// A non-trip entry has its trip fields cleared rather than half-kept.
	e, err := b.PutEntry(Entry{DriverID: d.ID, Date: "2026-04-01", Kind: Advance, Amount: 100, Days: 4, Route: "x"})
	if err != nil || e.Days != 0 || e.Route != "" {
		t.Fatalf("trip fields kept on an advance: %+v %v", e, err)
	}
	// A negative fuel adjustment is a shortage and allowed.
	if _, err := b.PutEntry(Entry{DriverID: d.ID, Date: "2026-04-02", Kind: Fuel, Amount: -250}); err != nil {
		t.Fatal(err)
	}
}

func TestRemoveDriverWithHistoryIsRefused(t *testing.T) {
	b := New()
	d := mustDriver(t, b, Driver{Name: "Ravi", StartMonth: "2026-04"})
	e := mustEntry(t, b, Entry{DriverID: d.ID, Date: "2026-04-01", Kind: Advance, Amount: 100})
	if err := b.RemoveDriver(d.ID); err == nil {
		t.Fatal("a driver with an advance on the ledger was deleted")
	}
	if err := b.RemoveEntry(e.ID); err != nil {
		t.Fatal(err)
	}
	if err := b.RemoveDriver(d.ID); err != nil || len(b.Drivers) != 0 {
		t.Fatalf("remove after clearing entries: %v", err)
	}
	if err := b.RemoveDriver(d.ID); err == nil {
		t.Fatal("removing twice succeeded")
	}
}

func TestEntriesAreKeptInDateOrder(t *testing.T) {
	b := New()
	d := mustDriver(t, b, Driver{Name: "Ravi", StartMonth: "2026-04"})
	for _, date := range []string{"2026-04-20", "2026-04-02", "2026-04-11"} {
		mustEntry(t, b, Entry{DriverID: d.ID, Date: date, Kind: Advance, Amount: 100})
	}
	if b.Entries[0].Date != "2026-04-02" || b.Entries[2].Date != "2026-04-20" {
		t.Fatalf("not sorted: %v", b.Entries)
	}
}

func TestSettingsValidation(t *testing.T) {
	s := DefaultSettings()
	if err := ValidateSettings(s); err != nil {
		t.Fatal(err)
	}
	s.DeductionCapPct = 101
	if ValidateSettings(s) == nil {
		t.Error("cap of 101% accepted")
	}
	s = DefaultSettings()
	s.TDS.NoPANBP = 6000
	if ValidateSettings(s) == nil {
		t.Error("TDS of 60% accepted")
	}
}

func TestStatementBeforeTheFirstMonthIsAnError(t *testing.T) {
	b := New()
	d := mustDriver(t, b, Driver{Name: "Ravi", StartMonth: "2026-04"})
	if _, err := b.Payslip(d.ID, Month{2026, 3}); err == nil {
		t.Fatal("payslip before the start month")
	}
	// An entry before the start month pulls the ledger back to it.
	mustEntry(t, b, Entry{DriverID: d.ID, Date: "2026-02-15", Kind: Advance, Amount: rs(1000)})
	p, err := b.Payslip(d.ID, Month{2026, 3})
	if err != nil || p.Base != 0 || p.Advance.Closing != rs(1000) {
		t.Fatalf("pre-start advance: %v %+v", err, p.Advance)
	}
	if _, err := b.Payslip("nobody", Month{2026, 4}); err == nil {
		t.Fatal("payslip for an unknown driver")
	}
}
