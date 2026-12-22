package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strings"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/driver-bata-advance-ledger/internal/ledger"
)

// maxBodyBytes caps every request body. The interface sends one driver or one
// entry at a time.
const maxBodyBytes = 1 << 20 // 1 MiB

// Server wires the local web interface and the JSON API over one Store.
// Everything is same-origin: the interface is served from the binary and talks
// to /api on the same loopback address.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux
	now   func() time.Time
}

// NewServer builds the router.
func NewServer(store *Store, ui fs.FS) *Server {
	s := &Server{store: store, ui: ui, mux: http.NewServeMux(), now: time.Now}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// A local tool still sets the headers that stop a stray page in another
	// tab from reading what the drivers are paid.
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.Handle("GET /", http.FileServerFS(s.ui))

	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/month", s.handleMonth)
	s.mux.HandleFunc("GET /api/month.csv", s.handleMonthCSV)
	s.mux.HandleFunc("GET /api/payslip", s.handlePayslip)
	s.mux.HandleFunc("GET /api/statement", s.handleStatement)

	s.mux.HandleFunc("PUT /api/settings", s.handlePutSettings)
	s.mux.HandleFunc("PUT /api/driver", s.handlePutDriver)
	s.mux.HandleFunc("DELETE /api/driver", s.handleDeleteDriver)
	s.mux.HandleFunc("PUT /api/entry", s.handlePutEntry)
	s.mux.HandleFunc("DELETE /api/entry", s.handleDeleteEntry)
}

// ---------- reads ----------

type stateResponse struct {
	Today    string          `json:"today"`
	Month    string          `json:"month"`
	DataFile string          `json:"dataFile"`
	Settings ledger.Settings `json:"settings"`
	Defaults ledger.Settings `json:"defaults"`
	Drivers  []ledger.Driver `json:"drivers"`
	Entries  []ledger.Entry  `json:"entries"`
	Kinds    []ledger.Kind   `json:"kinds"`
	// OverCap lists past payslips an earlier version worked out with more than
	// the cap taken from an employee.
	OverCap      []ledger.OverCap `json:"overCap"`
	FullCapMonth string           `json:"fullCapMonth"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	now := s.now()
	out := stateResponse{
		Today:    now.Format("2006-01-02"),
		Month:    ledger.MonthOf(now).String(),
		DataFile: s.store.Path(),
		Defaults: ledger.DefaultSettings(),
		Kinds:    ledger.Kinds(),

		FullCapMonth: ledger.FullCapMonth,
	}
	s.store.Read(func(b *ledger.Book) {
		out.Settings = b.Settings
		out.Drivers = append([]ledger.Driver{}, b.Drivers...)
		out.Entries = append([]ledger.Entry{}, b.Entries...)
		out.OverCap = b.OverCapPayslips(ledger.MonthOf(now))
	})
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleMonth(w http.ResponseWriter, r *http.Request) {
	m, err := s.monthParam(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var out ledger.MonthSummary
	s.store.Read(func(b *ledger.Book) { out = b.Month(m) })
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleMonthCSV(w http.ResponseWriter, r *http.Request) {
	m, err := s.monthParam(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var sheet ledger.MonthSummary
	s.store.Read(func(b *ledger.Book) { sheet = b.Month(m) })
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="driver-pay-%s.csv"`, m))
	// The status line has gone out with the first byte; a failed write can
	// only stop, and the owner downloads it again. Nothing is written to disk.
	_ = ledger.WriteMonthCSV(w, sheet)
}

type payslipResponse struct {
	Payslip  ledger.Payslip `json:"payslip"`
	Text     string         `json:"text"`
	WhatsApp string         `json:"whatsapp"`
}

func (s *Server) handlePayslip(w http.ResponseWriter, r *http.Request) {
	m, err := s.monthParam(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var p ledger.Payslip
	s.store.Read(func(b *ledger.Book) { p, err = b.Payslip(r.URL.Query().Get("driver"), m) })
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, payslipResponse{Payslip: p, Text: p.Text(), WhatsApp: p.WhatsAppLink()})
}

// statementRow is one month of the running advance account.
type statementRow struct {
	Month      string                 `json:"month"`
	MonthLabel string                 `json:"monthLabel"`
	Gross      ledger.Paise           `json:"gross"`
	TDS        ledger.Paise           `json:"tds"`
	Net        ledger.Paise           `json:"net"`
	Advance    ledger.AdvanceMovement `json:"advance"`
}

func (s *Server) handleStatement(w http.ResponseWriter, r *http.Request) {
	m, err := s.monthParam(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var all []ledger.Payslip
	s.store.Read(func(b *ledger.Book) { all, err = b.Statement(r.URL.Query().Get("driver"), m) })
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	out := make([]statementRow, 0, len(all))
	for _, p := range all {
		out = append(out, statementRow{Month: p.Month, MonthLabel: p.MonthLabel, Gross: p.Gross,
			TDS: p.TDS.Amount, Net: p.Net, Advance: p.Advance})
	}
	writeJSON(w, http.StatusOK, out)
}

// ---------- writes ----------

func (s *Server) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	var in ledger.Settings
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	in.Fleet = strings.TrimSpace(in.Fleet)
	in.MinWageNote = strings.TrimSpace(in.MinWageNote)
	if err := s.store.Write(func(b *ledger.Book) error {
		if err := ledger.ValidateSettings(in); err != nil {
			return err
		}
		b.Settings = in
		return nil
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.handleState(w, r)
}

func (s *Server) handlePutDriver(w http.ResponseWriter, r *http.Request) {
	var in ledger.Driver
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved ledger.Driver
	if err := s.store.Write(func(b *ledger.Book) error {
		var err error
		saved, err = b.PutDriver(in)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteDriver(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	if err := s.store.Write(func(b *ledger.Book) error { return b.RemoveDriver(id) }); err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"removed": id})
}

func (s *Server) handlePutEntry(w http.ResponseWriter, r *http.Request) {
	var in ledger.Entry
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved ledger.Entry
	if err := s.store.Write(func(b *ledger.Book) error {
		var err error
		saved, err = b.PutEntry(in)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteEntry(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	if err := s.store.Write(func(b *ledger.Book) error { return b.RemoveEntry(id) }); err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"removed": id})
}

// ---------- plumbing ----------

// monthParam reads ?month=YYYY-MM, defaulting to the current month.
func (s *Server) monthParam(r *http.Request) (ledger.Month, error) {
	raw := strings.TrimSpace(r.URL.Query().Get("month"))
	if raw == "" {
		return ledger.MonthOf(s.now()), nil
	}
	return ledger.ParseMonth(raw)
}

func decodeBody(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	if decoder.More() {
		return errors.New("could not read the request: more than one JSON value")
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(true)
	_ = encoder.Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
