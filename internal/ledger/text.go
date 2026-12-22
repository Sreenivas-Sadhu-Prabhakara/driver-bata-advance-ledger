package ledger

import (
	"encoding/csv"
	"fmt"
	"io"
	"net/url"
	"strings"
)

// Text is the payslip as a plain WhatsApp message. Asterisks are WhatsApp's
// bold. Every figure the driver might dispute is on it: each trip with its
// days and nights, each deduction by name, and the advance account from
// opening balance to the balance carried forward.
func (p Payslip) Text() string {
	var b strings.Builder
	line := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }

	line("*Payslip — %s*", p.MonthLabel)
	if p.Fleet != "" {
		line("%s", p.Fleet)
	}
	who := p.Driver.Name
	if p.Driver.Vehicle != "" {
		who += " · " + p.Driver.Vehicle
	}
	line("Driver: %s", who)
	line("")

	line("*Earnings*")
	if p.Base > 0 {
		line("Base pay: %s", p.Base.Rupees())
	}
	if len(p.Trips) > 0 {
		line("Trip bata (%d %s, %d %s): %s", len(p.Trips), plural(len(p.Trips), "trip", "trips"),
			p.TripDays, plural(p.TripDays, "day", "days"), p.Bata.Rupees())
	}
	if p.Halt > 0 {
		line("Halt allowance (%d %s): %s", p.HaltNights, plural(p.HaltNights, "night", "nights"), p.Halt.Rupees())
	}
	for _, a := range p.Additions {
		line("%s: %s", a.Label, a.Amount.Rupees())
	}
	line("*Gross: %s*", p.Gross.Rupees())
	line("")

	if len(p.Deductions) > 0 || p.TDS.Amount > 0 || p.Advance.Recovered > 0 {
		line("*Deductions*")
		for _, d := range p.Deductions {
			line("%s: %s", d.Label, d.Amount.Rupees())
		}
		if p.TDS.Amount > 0 {
			line("TDS (%s): %s", bpText(p.TDS.RateBP), p.TDS.Amount.Rupees())
		}
		if p.Advance.Recovered > 0 {
			line("Advance recovered: %s", p.Advance.Recovered.Rupees())
		}
		if p.Advance.Shortfall > 0 {
			line("Not taken this month, carried forward: -%s", p.Advance.Shortfall.Rupees())
		}
		line("")
	}
	if p.Advance.Refunded > 0 {
		line("Excess repayment returned: %s", p.Advance.Refunded.Rupees())
	}
	line("*Net pay: %s*", p.Net.Rupees())
	line("")

	a := p.Advance
	if a.Opening != 0 || a.Given != 0 || a.Repaid != 0 || a.Closing != 0 {
		line("*Advance (udhaar)*")
		line("Opening balance: %s", a.Opening.Rupees())
		if a.Given > 0 {
			line("Given this month: %s", a.Given.Rupees())
		}
		if a.Repaid > 0 {
			line("Repaid in cash: %s", a.Repaid.Rupees())
		}
		if a.Recovered > 0 {
			line("Recovered from pay: %s", a.Recovered.Rupees())
		}
		if a.Shortfall > 0 {
			line("Unpaid deductions added: %s", a.Shortfall.Rupees())
		}
		line("*Balance carried forward: %s*", a.Closing.Rupees())
		line("")
	}

	if len(p.Trips) > 0 {
		line("*Trips*")
		for _, t := range p.Trips {
			route := t.Route
			if route == "" {
				route = "Trip"
			}
			extra := ""
			if t.Nights > 0 {
				extra = fmt.Sprintf(" + %d %s halt %s", t.Nights, plural(t.Nights, "night", "nights"), t.Halt.Rupees())
			}
			days := fmt.Sprintf("%d %s", t.Days, plural(t.Days, "day", "days"))
			if t.Days == 0 {
				days = "flat bata"
			}
			line("%s %s, %s: %s%s", shortDate(t.Date), route, days, t.Bata.Rupees(), extra)
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

// WhatsAppLink is a wa.me link that opens WhatsApp with the payslip typed in,
// addressed to the driver's number when there is one. A ten-digit number is
// taken as Indian and given the 91 prefix. The tool never opens the link
// itself; the owner clicks it.
func (p Payslip) WhatsAppLink() string {
	text := strings.ReplaceAll(url.QueryEscape(p.Text()), "+", "%20")
	phone := PhoneDigits(p.Driver.Phone)
	if len(phone) == 11 && phone[0] == '0' {
		phone = phone[1:]
	}
	if len(phone) == 10 {
		phone = "91" + phone
	}
	return "https://wa.me/" + phone + "?text=" + text
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// bpText shows basis points as a percentage: 100 → "1%", 75 → "0.75%".
func bpText(bp int) string {
	if bp%100 == 0 {
		return fmt.Sprintf("%d%%", bp/100)
	}
	return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%d.%02d", bp/100, bp%100), "0"), ".") + "%"
}

func shortDate(iso string) string {
	t, err := ParseDate(iso)
	if err != nil {
		return iso
	}
	return t.Format("02 Jan")
}

// WriteMonthCSV writes the payday sheet as CSV, one driver per row, amounts as
// plain rupee decimals a spreadsheet reads as numbers.
func WriteMonthCSV(w io.Writer, s MonthSummary) error {
	out := csv.NewWriter(w)
	header := []string{"month", "driver", "vehicle", "engagement", "base", "trips", "trip_days", "bata",
		"halt_nights", "halt", "other_additions", "gross", "other_deductions", "tds", "advance_opening",
		"advance_given", "advance_repaid", "advance_recovered", "advance_closing", "net_pay", "warnings", "deductions_carried_forward"}
	if err := out.Write(header); err != nil {
		return err
	}
	for _, p := range s.Payslips {
		var adds Paise
		for _, a := range p.Additions {
			adds += a.Amount
		}
		row := []string{p.Month, safeCell(p.Driver.Name), safeCell(p.Driver.Vehicle), string(p.Driver.Engagement),
			p.Base.Plain(), fmt.Sprint(len(p.Trips)), fmt.Sprint(p.TripDays), p.Bata.Plain(),
			fmt.Sprint(p.HaltNights), p.Halt.Plain(), adds.Plain(), p.Gross.Plain(), p.OtherDeductions.Plain(),
			p.TDS.Amount.Plain(), p.Advance.Opening.Plain(), p.Advance.Given.Plain(), p.Advance.Repaid.Plain(),
			p.Advance.Recovered.Plain(), p.Advance.Closing.Plain(), p.Net.Plain(), safeCell(strings.Join(p.Warnings, " | ")),
			p.Advance.Shortfall.Plain()}
		if err := out.Write(row); err != nil {
			return err
		}
	}
	t := s.Totals
	if err := out.Write([]string{s.Month, "TOTAL", "", "", t.Base.Plain(), "", "", t.Bata.Plain(), "", t.Halt.Plain(), "",
		t.Gross.Plain(), t.OtherDeductions.Plain(), t.TDS.Plain(), "", "", "", t.Recovered.Plain(),
		t.AdvanceOut.Plain(), t.Net.Plain(), "", t.Shortfall.Plain()}); err != nil {
		return err
	}
	out.Flush()
	return out.Error()
}

// safeCell stops a typed name such as "=HYPERLINK(...)" being run as a
// formula when the sheet is opened in a spreadsheet.
func safeCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}
