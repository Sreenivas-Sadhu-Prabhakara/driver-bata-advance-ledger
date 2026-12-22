package ledger

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// Engagement is how a driver is engaged, which decides whether the TDS note
// for contract payments applies at all.
type Engagement string

const (
	// Employee is a driver on the payroll. Pay is salary; tax on it is a
	// salary-TDS question that depends on the whole year's income and is not
	// worked out here. The minimum-wage reference applies.
	Employee Engagement = "employee"
	// Contractor is a driver (or owner-driver) paid under a contract for
	// carrying goods or driving. The contract-payment TDS note applies.
	Contractor Engagement = "contractor"
)

// PayeeKind is the kind of person a contractor is, which picks the TDS rate.
type PayeeKind string

const (
	Individual PayeeKind = "individual" // an individual or HUF
	OtherPayee PayeeKind = "other"      // a firm, company or anyone else
)

// Kind is the kind of a ledger entry.
type Kind string

const (
	Trip      Kind = "trip"      // a trip: bata per day and halt per night
	Advance   Kind = "advance"   // money given to the driver ahead of pay (udhaar)
	Repayment Kind = "repayment" // the driver paid some advance back in cash
	Fuel      Kind = "fuel"      // fuel adjustment: + owed to the driver, − a shortage
	Allowance Kind = "allowance" // anything else added to pay: loading, toll refund
	Deduction Kind = "deduction" // anything else taken off pay: fine, damage, absence
)

// Kinds lists every entry kind in the order the interface offers them.
func Kinds() []Kind { return []Kind{Trip, Advance, Repayment, Fuel, Allowance, Deduction} }

// Driver is one driver and the rates they are paid at.
type Driver struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Phone      string     `json:"phone"`   // for the WhatsApp link; digits only are used
	Vehicle    string     `json:"vehicle"` // registration number, free text
	Engagement Engagement `json:"engagement"`
	PayeeKind  PayeeKind  `json:"payeeKind"`
	PANOnFile  bool       `json:"panOnFile"`
	// SmallTransporter marks a contractor who is in the business of plying,
	// hiring or leasing goods carriages, owns ten or fewer of them, and has
	// given a declaration to that effect with a PAN — the case the Income-tax
	// Act carves out of contract-payment TDS. The owner decides; the tool
	// only follows the tick.
	SmallTransporter bool `json:"smallTransporter"`

	BasePerMonth Paise `json:"basePerMonth"` // fixed monthly pay, 0 for trip-only drivers
	BataPerDay   Paise `json:"bataPerDay"`   // default for new trips
	HaltPerNight Paise `json:"haltPerNight"` // default for new trips
	// RecoveryPerMonth is how much advance to take back from each month's pay.
	// Zero means as much as the deduction cap allows.
	RecoveryPerMonth Paise `json:"recoveryPerMonth"`

	StartMonth string `json:"startMonth"`         // first month base pay is due, YYYY-MM
	EndMonth   string `json:"endMonth,omitempty"` // last month, empty while still driving
	Notes      string `json:"notes,omitempty"`
}

// Entry is one dated line on a driver's ledger.
type Entry struct {
	ID       string `json:"id"`
	DriverID string `json:"driverId"`
	Date     string `json:"date"` // YYYY-MM-DD
	Kind     Kind   `json:"kind"`
	Note     string `json:"note,omitempty"`

	// Amount is used by every kind except trip. It is positive, except for a
	// fuel adjustment where the sign says which way it goes.
	Amount Paise `json:"amount,omitempty"`

	// Trip fields. The rates are copied onto the trip when it is recorded, so
	// a later change to the driver's rate does not rewrite past pay.
	Route        string `json:"route,omitempty"`
	Days         int    `json:"days,omitempty"`
	BataPerDay   Paise  `json:"bataPerDay,omitempty"`
	BataFixed    Paise  `json:"bataFixed,omitempty"` // a flat trip bata that replaces days × rate
	HaltNights   int    `json:"haltNights,omitempty"`
	HaltPerNight Paise  `json:"haltPerNight,omitempty"`
}

// Bata is the trip bata: the flat amount if one was set, otherwise days × rate.
func (e Entry) Bata() Paise {
	if e.Kind != Trip {
		return 0
	}
	if e.BataFixed > 0 {
		return e.BataFixed
	}
	return Paise(e.Days) * e.BataPerDay
}

// Halt is the halt allowance on a trip: nights × rate.
func (e Entry) Halt() Paise {
	if e.Kind != Trip {
		return 0
	}
	return Paise(e.HaltNights) * e.HaltPerNight
}

// TDSRates are the contract-payment TDS parameters. Every one of them is the
// owner's to edit; the defaults are labelled "check current rules" everywhere
// they are shown.
type TDSRates struct {
	IndividualBP int   `json:"individualBp"` // basis points: 100 = 1%
	OtherBP      int   `json:"otherBp"`
	NoPANBP      int   `json:"noPanBp"`
	SingleLimit  Paise `json:"singleLimit"` // a single payment above this attracts TDS
	AnnualLimit  Paise `json:"annualLimit"` // payments in a financial year above this attract TDS
}

// Settings are the fleet-wide parameters.
type Settings struct {
	Fleet string `json:"fleet"`
	// DeductionCapPct caps the deductions from a month's pay at this share of
	// gross pay. For an employee it covers every deduction, advance recovery
	// included; for a contractor it limits only the advance recovery. What does
	// not fit is carried forward on the advance balance.
	DeductionCapPct int `json:"deductionCapPct"`
	// FullCapFrom is the first month (YYYY-MM) in which the cap covers all of an
	// employee's deductions; empty means every month. See OldBookFullCapFrom.
	FullCapFrom string `json:"fullCapFrom"`
	// MinWageMonthly is the owner's own reference figure for the minimum
	// monthly wage of a driver in their state and zone. Zero means not set.
	MinWageMonthly Paise    `json:"minWageMonthly"`
	MinWageNote    string   `json:"minWageNote"`
	TDS            TDSRates `json:"tds"`
	// Payers says who pays the drivers, from which month, in date order.
	Payers []Payer `json:"payers"`
}

// DefaultSettings are the starting parameters. Each is a common figure, not a
// promise that it is current: the interface labels every one "check current
// rules".
func DefaultSettings() Settings {
	return Settings{
		DeductionCapPct: 50,
		TDS: TDSRates{
			IndividualBP: 100,
			OtherBP:      200,
			NoPANBP:      2000,
			SingleLimit:  30_000 * 100,
			AnnualLimit:  1_00_000 * 100,
		},
		Payers: []Payer{},
	}
}

// Book is everything the tool stores: the settings, the drivers and their
// entries. It is serialised whole into the data file.
type Book struct {
	Settings Settings `json:"settings"`
	// SingleLimitAloneFrom is the first month (YYYY-MM) in which a payment above
	// the single-payment TDS limit is taxed on its own; empty means every month.
	// See OldBookSingleLimitAloneFrom.
	SingleLimitAloneFrom string   `json:"singleLimitAloneFrom"`
	Drivers              []Driver `json:"drivers"`
	Entries              []Entry  `json:"entries"`
}

// New is an empty book with the default settings.
func New() *Book {
	return &Book{Settings: DefaultSettings(), Drivers: []Driver{}, Entries: []Entry{}}
}

// Normalise fills nil slices and sorts entries by date, then by ID, so the
// data file and every listing come out in one stable order.
func (b *Book) Normalise() {
	if b.Drivers == nil {
		b.Drivers = []Driver{}
	}
	if b.Entries == nil {
		b.Entries = []Entry{}
	}
	if b.Settings.Payers == nil {
		b.Settings.Payers = []Payer{}
	}
	sort.SliceStable(b.Drivers, func(i, j int) bool {
		return strings.ToLower(b.Drivers[i].Name) < strings.ToLower(b.Drivers[j].Name)
	})
	sort.SliceStable(b.Entries, func(i, j int) bool {
		if b.Entries[i].Date != b.Entries[j].Date {
			return b.Entries[i].Date < b.Entries[j].Date
		}
		return b.Entries[i].ID < b.Entries[j].ID
	})
}

// NewID is a random identifier for a driver or an entry.
func NewID() string {
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		panic("crypto/rand failed: " + err.Error()) // only on a broken OS
	}
	return hex.EncodeToString(raw[:])
}

// Driver finds a driver by ID.
func (b *Book) Driver(id string) (Driver, bool) {
	for _, d := range b.Drivers {
		if d.ID == id {
			return d, true
		}
	}
	return Driver{}, false
}

var idPattern = regexp.MustCompile(`^[a-z0-9-]{1,40}$`)

func checkAmount(name string, v Paise, allowNegative bool) error {
	if !allowNegative && v < 0 {
		return fmt.Errorf("%s cannot be negative", name)
	}
	if v > maxAmount || v < -maxAmount {
		return fmt.Errorf("%s of %s is larger than this tool accepts", name, v)
	}
	return nil
}

// ValidateSettings refuses parameters that would produce nonsense.
func ValidateSettings(s Settings) error {
	if s.DeductionCapPct < 0 || s.DeductionCapPct > 100 {
		return errors.New("the deduction cap is a percentage between 0 and 100")
	}
	for name, bp := range map[string]int{"individual": s.TDS.IndividualBP, "other": s.TDS.OtherBP, "no-PAN": s.TDS.NoPANBP} {
		if bp < 0 || bp > 5000 {
			return fmt.Errorf("the %s TDS rate must be between 0%% and 50%%", name)
		}
	}
	if err := checkAmount("the single-payment TDS limit", s.TDS.SingleLimit, false); err != nil {
		return err
	}
	if err := checkAmount("the yearly TDS limit", s.TDS.AnnualLimit, false); err != nil {
		return err
	}
	if err := checkAmount("the minimum wage reference", s.MinWageMonthly, false); err != nil {
		return err
	}
	if len(s.Fleet) > 120 || len(s.MinWageNote) > 200 {
		return errors.New("the fleet name or minimum-wage note is too long")
	}
	if s.FullCapFrom != "" {
		if _, err := ParseMonth(s.FullCapFrom); err != nil {
			return fmt.Errorf("the month the cap covers every deduction from: %w", err)
		}
	}
	return validatePayers(s.Payers)
}

// PutDriver adds a driver, or replaces the one with the same ID. A driver
// without an ID gets a new one. It returns the driver as saved.
func (b *Book) PutDriver(d Driver) (Driver, error) {
	d.Name = strings.TrimSpace(d.Name)
	d.Phone = strings.TrimSpace(d.Phone)
	d.Vehicle = strings.TrimSpace(d.Vehicle)
	if d.Name == "" {
		return Driver{}, errors.New("a driver needs a name")
	}
	if len(d.Name) > 80 || len(d.Vehicle) > 40 || len(d.Phone) > 20 || len(d.Notes) > 400 {
		return Driver{}, errors.New("a name, vehicle, phone or note is too long")
	}
	if d.Phone != "" && len(PhoneDigits(d.Phone)) < 10 {
		return Driver{}, fmt.Errorf("%q is not a phone number with at least ten digits", d.Phone)
	}
	switch d.Engagement {
	case Employee, Contractor:
	case "":
		d.Engagement = Employee
	default:
		return Driver{}, fmt.Errorf("%q is not employee or contractor", d.Engagement)
	}
	switch d.PayeeKind {
	case Individual, OtherPayee:
	case "":
		d.PayeeKind = Individual
	default:
		return Driver{}, fmt.Errorf("%q is not individual or other", d.PayeeKind)
	}
	for name, v := range map[string]Paise{"base pay": d.BasePerMonth, "bata per day": d.BataPerDay,
		"halt per night": d.HaltPerNight, "recovery per month": d.RecoveryPerMonth} {
		if err := checkAmount(name, v, false); err != nil {
			return Driver{}, err
		}
	}
	start, err := ParseMonth(d.StartMonth)
	if err != nil {
		return Driver{}, fmt.Errorf("start month: %w", err)
	}
	if d.EndMonth != "" {
		end, err := ParseMonth(d.EndMonth)
		if err != nil {
			return Driver{}, fmt.Errorf("end month: %w", err)
		}
		if end.Before(start) {
			return Driver{}, errors.New("the end month is before the start month")
		}
	}
	if d.ID == "" {
		d.ID = NewID()
	} else if !idPattern.MatchString(d.ID) {
		return Driver{}, fmt.Errorf("%q is not a valid id", d.ID)
	}
	for i := range b.Drivers {
		if b.Drivers[i].ID == d.ID {
			b.Drivers[i] = d
			b.Normalise()
			return d, nil
		}
	}
	b.Drivers = append(b.Drivers, d)
	b.Normalise()
	return d, nil
}

// RemoveDriver deletes a driver who has no entries. A driver with history is
// refused, because deleting them would lose an advance balance; set an end
// month instead.
func (b *Book) RemoveDriver(id string) error {
	for _, e := range b.Entries {
		if e.DriverID == id {
			return errors.New("this driver has entries on the ledger; set an end month instead, or delete the entries first")
		}
	}
	for i := range b.Drivers {
		if b.Drivers[i].ID == id {
			b.Drivers = append(b.Drivers[:i], b.Drivers[i+1:]...)
			return nil
		}
	}
	return errors.New("no such driver")
}

// ValidateEntry checks one entry on its own and against the book's drivers.
func (b *Book) ValidateEntry(e Entry) error {
	if _, ok := b.Driver(e.DriverID); !ok {
		return errors.New("that driver is not on the ledger")
	}
	if _, err := ParseDate(e.Date); err != nil {
		return err
	}
	if len(e.Note) > 300 || len(e.Route) > 120 {
		return errors.New("the note or route is too long")
	}
	switch e.Kind {
	case Trip:
		if e.Amount != 0 {
			return errors.New("a trip is paid by days and nights, not an amount")
		}
		if e.Days < 0 || e.Days > 62 || e.HaltNights < 0 || e.HaltNights > 62 {
			return errors.New("trip days and halt nights must be between 0 and 62")
		}
		if e.HaltNights > 0 && e.Days > 0 && e.HaltNights > e.Days {
			return errors.New("a trip cannot have more halt nights than days")
		}
		for name, v := range map[string]Paise{"bata per day": e.BataPerDay, "flat bata": e.BataFixed, "halt per night": e.HaltPerNight} {
			if err := checkAmount(name, v, false); err != nil {
				return err
			}
		}
		if e.Days == 0 && e.BataFixed == 0 && e.HaltNights == 0 {
			return errors.New("a trip needs days, a flat bata or halt nights")
		}
	case Fuel:
		if e.Amount == 0 {
			return errors.New("a fuel adjustment needs an amount: positive if owed to the driver, negative for a shortage")
		}
		if err := checkAmount("the amount", e.Amount, true); err != nil {
			return err
		}
	case Advance, Repayment, Allowance, Deduction:
		if e.Amount <= 0 {
			return fmt.Errorf("a %s needs an amount above nought", e.Kind)
		}
		if err := checkAmount("the amount", e.Amount, false); err != nil {
			return err
		}
	default:
		return fmt.Errorf("%q is not an entry kind", e.Kind)
	}
	return nil
}

// PutEntry adds an entry, or replaces the one with the same ID.
func (b *Book) PutEntry(e Entry) (Entry, error) {
	e.Note = strings.TrimSpace(e.Note)
	e.Route = strings.TrimSpace(e.Route)
	if e.Kind != Trip {
		e.Route, e.Days, e.BataPerDay, e.BataFixed, e.HaltNights, e.HaltPerNight = "", 0, 0, 0, 0, 0
	}
	if err := b.ValidateEntry(e); err != nil {
		return Entry{}, err
	}
	if e.ID == "" {
		e.ID = NewID()
	} else if !idPattern.MatchString(e.ID) {
		return Entry{}, fmt.Errorf("%q is not a valid id", e.ID)
	}
	for i := range b.Entries {
		if b.Entries[i].ID == e.ID {
			b.Entries[i] = e
			b.Normalise()
			return e, nil
		}
	}
	b.Entries = append(b.Entries, e)
	b.Normalise()
	return e, nil
}

// RemoveEntry deletes an entry by ID.
func (b *Book) RemoveEntry(id string) error {
	for i := range b.Entries {
		if b.Entries[i].ID == id {
			b.Entries = append(b.Entries[:i], b.Entries[i+1:]...)
			return nil
		}
	}
	return errors.New("no such entry")
}

// PhoneDigits keeps only the digits of a phone number.
func PhoneDigits(phone string) string {
	var out strings.Builder
	for _, r := range phone {
		if r >= '0' && r <= '9' {
			out.WriteRune(r)
		}
	}
	return out.String()
}
