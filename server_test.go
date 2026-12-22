package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/driver-bata-advance-ledger/internal/ledger"
)

func newTestServer(t *testing.T) (*Server, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ledger.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	ui := fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<!DOCTYPE html><title>t</title>")}}
	srv := NewServer(store, ui)
	srv.now = func() time.Time { return time.Date(2026, time.November, 28, 10, 0, 0, 0, time.UTC) }
	return srv, path
}

func do(t *testing.T, srv *Server, method, target string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(method, target, reader))
	return rec
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decoding %s: %v", rec.Body.String(), err)
	}
	return out
}

func TestEndToEndPayslip(t *testing.T) {
	srv, path := newTestServer(t)

	if rec := do(t, srv, http.MethodGet, "/", nil); rec.Code != http.StatusOK || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("GET / = %d", rec.Code)
	}

	rec := do(t, srv, http.MethodPut, "/api/driver", ledger.Driver{Name: "Ramesh K", Phone: "9876543210",
		BasePerMonth: 1500000, BataPerDay: 50000, StartMonth: "2026-11"})
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT driver = %d %s", rec.Code, rec.Body)
	}
	d := decode[ledger.Driver](t, rec)

	for _, e := range []ledger.Entry{
		{DriverID: d.ID, Date: "2026-11-03", Kind: ledger.Trip, Route: "BLR–MAA", Days: 2, BataPerDay: 50000},
		{DriverID: d.ID, Date: "2026-11-05", Kind: ledger.Advance, Amount: 300000},
	} {
		if rec := do(t, srv, http.MethodPut, "/api/entry", e); rec.Code != http.StatusOK {
			t.Fatalf("PUT entry = %d %s", rec.Code, rec.Body)
		}
	}

	rec = do(t, srv, http.MethodGet, "/api/payslip?driver="+d.ID+"&month=2026-11", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("payslip = %d %s", rec.Code, rec.Body)
	}
	slip := decode[payslipResponse](t, rec)
	// 15,000 + 2 × 500 = 16,000; 3,000 advance fully recovered.
	if slip.Payslip.Gross != 1600000 || slip.Payslip.Net != 1300000 || !strings.Contains(slip.Text, "*Net pay: ₹13,000*") ||
		!strings.HasPrefix(slip.WhatsApp, "https://wa.me/919876543210?text=") {
		t.Fatalf("payslip %+v", slip)
	}

	// Default month is the server's current month.
	sum := decode[ledger.MonthSummary](t, do(t, srv, http.MethodGet, "/api/month", nil))
	if sum.Month != "2026-11" || len(sum.Payslips) != 1 || sum.Totals.Net != 1300000 {
		t.Fatalf("month %+v", sum)
	}

	rec = do(t, srv, http.MethodGet, "/api/month.csv?month=2026-11", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Ramesh K") ||
		!strings.Contains(rec.Header().Get("Content-Disposition"), "driver-pay-2026-11.csv") {
		t.Fatalf("csv = %d %s", rec.Code, rec.Body)
	}

	rows := decode[[]statementRow](t, do(t, srv, http.MethodGet, "/api/statement?driver="+d.ID+"&month=2027-01", nil))
	if len(rows) != 3 || rows[0].Advance.Recovered != 300000 || rows[2].Advance.Closing != 0 {
		t.Fatalf("statement %+v", rows)
	}

	// The data file was written, privately.
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("data file: %v %v", err, info)
	}
	// And a fresh store reads back the same ledger.
	again, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	again.Read(func(b *ledger.Book) {
		if len(b.Drivers) != 1 || len(b.Entries) != 2 {
			t.Fatalf("reloaded %d drivers %d entries", len(b.Drivers), len(b.Entries))
		}
	})

	// A driver with history cannot be deleted.
	if rec := do(t, srv, http.MethodDelete, "/api/driver?id="+d.ID, nil); rec.Code != http.StatusConflict {
		t.Fatalf("delete driver with history = %d", rec.Code)
	}
}

func TestBadRequestsAreRefused(t *testing.T) {
	srv, _ := newTestServer(t)
	cases := []struct {
		method, target string
		body           any
		want           int
	}{
		{http.MethodPut, "/api/driver", map[string]any{"name": "x", "startMonth": "2026-11", "salary": 1}, http.StatusBadRequest},
		{http.MethodPut, "/api/driver", ledger.Driver{Name: "x"}, http.StatusBadRequest},
		{http.MethodPut, "/api/entry", ledger.Entry{DriverID: "nobody", Date: "2026-11-01", Kind: ledger.Advance, Amount: 1}, http.StatusBadRequest},
		{http.MethodGet, "/api/month?month=2026-13", nil, http.StatusBadRequest},
		{http.MethodGet, "/api/payslip?driver=nobody&month=2026-11", nil, http.StatusNotFound},
		{http.MethodDelete, "/api/entry?id=nope", nil, http.StatusNotFound},
		{http.MethodPut, "/api/settings", ledger.Settings{DeductionCapPct: 200}, http.StatusBadRequest},
	}
	for _, c := range cases {
		if rec := do(t, srv, c.method, c.target, c.body); rec.Code != c.want {
			t.Errorf("%s %s = %d, want %d (%s)", c.method, c.target, rec.Code, c.want, rec.Body)
		}
	}
}

func TestSettingsRoundTrip(t *testing.T) {
	srv, _ := newTestServer(t)
	s := ledger.DefaultSettings()
	s.Fleet = "  Sri Ganesh Transport "
	s.MinWageMonthly = 1600000
	rec := do(t, srv, http.MethodPut, "/api/settings", s)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT settings = %d %s", rec.Code, rec.Body)
	}
	st := decode[stateResponse](t, rec)
	if st.Settings.Fleet != "Sri Ganesh Transport" || st.Settings.MinWageMonthly != 1600000 || st.Month != "2026-11" {
		t.Fatalf("state %+v", st)
	}
}

// oldFile is a data file as the published version saved it: no fullCapFrom and
// no payers.
const oldFile = `{"settings":{"fleet":"F","deductionCapPct":50,"minWageMonthly":0,"minWageNote":"",
"tds":{"individualBp":100,"otherBp":200,"noPanBp":2000,"singleLimit":3000000,"annualLimit":10000000}},
"drivers":[
{"id":"e1","name":"Employee","phone":"","vehicle":"","engagement":"employee","payeeKind":"individual","panOnFile":false,"smallTransporter":false,"basePerMonth":1000000,"bataPerDay":0,"haltPerNight":0,"recoveryPerMonth":0,"startMonth":"2026-11"},
{"id":"c1","name":"Contractor","phone":"","vehicle":"","engagement":"contractor","payeeKind":"individual","panOnFile":true,"smallTransporter":false,"basePerMonth":4000000,"bataPerDay":0,"haltPerNight":0,"recoveryPerMonth":0,"startMonth":"2026-11"},
{"id":"c2","name":"Small jobs","phone":"","vehicle":"","engagement":"contractor","payeeKind":"individual","panOnFile":true,"smallTransporter":false,"basePerMonth":0,"bataPerDay":0,"haltPerNight":0,"recoveryPerMonth":0,"startMonth":"2026-09"}],
"entries":[
{"id":"t1","driverId":"c2","date":"2026-09-09","kind":"trip","days":1,"bataFixed":1000000},
{"id":"t2","driverId":"c2","date":"2026-10-09","kind":"trip","days":1,"bataFixed":3500000},
{"id":"t3","driverId":"c2","date":"2026-11-09","kind":"trip","days":1,"bataFixed":1000000},
{"id":"t4","driverId":"c2","date":"2026-12-09","kind":"trip","days":1,"bataFixed":1000000},
{"id":"n1","driverId":"e1","date":"2026-11-09","kind":"deduction","note":"Damage","amount":800000},
{"id":"n2","driverId":"e1","date":"2026-12-09","kind":"deduction","note":"Damage","amount":800000}]}`

func TestOldDataFileKeepsItsPastPayslips(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ledger.json")
	if err := os.WriteFile(path, []byte(oldFile), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	srv := NewServer(store, fstest.MapFS{})
	srv.now = func() time.Time { return time.Date(2026, time.December, 22, 10, 0, 0, 0, time.UTC) }
	slip := func(driver, month string) ledger.Payslip {
		return decode[payslipResponse](t, do(t, srv, http.MethodGet, "/api/payslip?driver="+driver+"&month="+month, nil)).Payslip
	}
	// November went out with the whole 8,000 taken; December keeps half.
	if nov, dec := slip("e1", "2026-11"), slip("e1", "2026-12"); nov.Net != 200000 || dec.Net != 500000 || dec.Advance.Closing != 300000 {
		t.Fatalf("november %s, december %s, closing %s", nov.Net, dec.Net, dec.Advance.Closing)
	}
	// One payment above the single limit used to bring in the whole year. The
	// issued payslips keep that and say so; December taxes no small payment.
	if m, a := slip("c2", "2026-11"), slip("c2", "2026-10"); a.TDS.Amount != 45000 || !strings.Contains(a.TDS.Reason, "₹10,000.00 more than it asks") ||
		m.TDS.Amount != 10000 || !strings.Contains(m.TDS.Reason, "₹10,000.00 more than it asks") {
		t.Fatalf("october %+v november %+v", a.TDS, m.TDS)
	}
	if dec := slip("c2", "2026-12"); dec.TDS.Amount != 0 {
		t.Fatalf("december still taxes a payment within both limits: %+v", dec.TDS)
	}
	// TDS goes on as before until the owner says who pays, and the slip says so.
	if c := slip("c1", "2026-12"); c.TDS.Amount != 40000 || len(c.Warnings) != 1 {
		t.Fatalf("contractor TDS %s, warnings %v", c.TDS.Amount, c.Warnings)
	}
	st := decode[stateResponse](t, do(t, srv, http.MethodGet, "/api/state", nil))
	if len(st.OverCap) != 1 || st.OverCap[0].Month != "Nov 2026" || st.OverCap[0].Excess != 300000 {
		t.Fatalf("over the cap: %+v", st.OverCap)
	}

	// Two choices, one save: cap every month, and no TDS from December.
	st.Settings.FullCapFrom = st.FullCapMonth
	st.Settings.Payers = []ledger.Payer{{From: "2026-12", Kind: ledger.PayerIndividualUnder}}
	if rec := do(t, srv, http.MethodPut, "/api/settings", st.Settings); rec.Code != http.StatusOK {
		t.Fatalf("PUT settings = %d %s", rec.Code, rec.Body)
	}
	if nov := slip("e1", "2026-11"); nov.Net != 500000 {
		t.Fatalf("november after the choice: %s", nov.Net)
	}
	if nov, dec := slip("c1", "2026-11"), slip("c1", "2026-12"); nov.TDS.Amount != 40000 || dec.TDS.Amount != 0 {
		t.Fatalf("contractor TDS november %s december %s", nov.TDS.Amount, dec.TDS.Amount)
	}
	// The choice is kept, not read back as an old file.
	again, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	again.Read(func(b *ledger.Book) {
		if b.Settings.FullCapFrom != ledger.FullCapMonth || len(b.Settings.Payers) != 1 || b.SingleLimitAloneFrom != ledger.OldBookSingleLimitAloneFrom {
			t.Fatalf("reloaded settings %+v", b.Settings)
		}
	})
}

func TestCorruptDataFileIsReportedNotOverwritten(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ledger.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(path); err == nil {
		t.Fatal("a corrupt data file was accepted")
	}
	raw, _ := os.ReadFile(path)
	if string(raw) != "{not json" {
		t.Fatal("the corrupt file was changed")
	}
}
