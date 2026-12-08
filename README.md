# Driver Bata & Advance Ledger

A free, single-binary tool for Indian fleet owners: a per-driver ledger of trips, bata, halt allowance, advances (udhaar), fuel adjustments and deductions that works out each month's payslip, recovers advances within a deduction cap, carries the advance balance forward, and produces a payslip ready to send over WhatsApp.

Part of [Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/) — free, open-source tools for micro and small businesses in India and the Philippines. Explainer: https://sreenivas-sadhu-prabhakara.github.io/driver-bata-advance-ledger/

## What it does

Driver pay is base + per-trip bata + halt allowance − advances ± fuel adjustments, usually worked out by hand, so payday disputes are routine. This tool keeps the working in one place:

- **Record** trips (route, days, halt nights; the driver's rates are copied onto the trip so a later rate change does not rewrite past pay; optional flat bata), advances, cash repayments, fuel adjustments (shortage or owed to the driver) and other additions or deductions.
- **Payslip per driver per month**: gross = base + bata + halt + additions; less deductions and (contractors only) TDS; less advance recovery, limited by the driver's monthly recovery plan, the deduction cap and what is left of the pay. Unrecoverable deductions go onto the advance balance; over-repayments come back in pay. Every month is recomputed from the driver's first month, so editing an old entry flows through.
- **Running advance balance** carried month to month, with a month-by-month statement.
- **Payday sheet** for the whole fleet with totals, downloadable as CSV.
- **WhatsApp payslip**: plain text with every trip, deduction and the advance account, plus a `wa.me` link addressed to the driver (ten-digit numbers get +91). The tool never opens the link; you click it.
- **Warnings** when deductions exceed the cap, recovery is held back, deductions exceed pay, or an employee's base pay is below your minimum-wage reference.

Money is integer paise throughout; there is no floating-point currency arithmetic.

## Who it's for

Fleet owners and transport managers in India running a handful to a few dozen trucks, tempos or cabs, who pay drivers a mix of fixed pay, bata and halt and lend them money between paydays.

## The named rules it implements

| Rule | Source | How the tool uses it |
|---|---|---|
| Limit on total deductions from wages | Payment of Wages Act, 1936, s.7(3); Code on Wages, 2019, s.18 | Deduction cap, default 50% of gross, editable. Advance recovery is the part that gives way. *Check current rules.* |
| Minimum wages | State (and Central) minimum-wage notifications under the Minimum Wages Act, 1948 / Code on Wages, 2019 | No figure shipped. You enter your own monthly reference; an employee's base below it is flagged. *Check current rules.* |
| TDS on payments to contractors | Income-tax Act, 1961, s.194C, incl. s.194C(6) (goods-carriage operators owning ten or fewer, with declaration and PAN) | Contractors only. Defaults 1% individual/HUF, 2% others, 20% without PAN; limits ₹30,000 per payment and ₹1,00,000 per financial year (April–March); once crossed, TDS on that payment plus the year's earlier untaxed payments, rounded to the rupee. All editable. The Income-tax Act, 2025 replaces the 1961 Act from 1 April 2026 and renumbers sections. *Check current rules.* |

## Install and run

Requires Go 1.25+. Standard library only.

```sh
go run . -addr 127.0.0.1:8080 -data ./driver-bata-advance-ledger-data.json
# open http://127.0.0.1:8080
```

Or `go build` and copy the binary. All data lives in the one JSON file given by `-data` (written atomically, mode 0600). No network calls, no accounts, no telemetry.

Checks:

```sh
gofmt -l .        # prints nothing
go vet ./...
go test ./...
```

Layout: `main.go` (flags, server start), `server.go` (JSON API + embedded `web/`), `store.go` (JSON file store), `internal/ledger/` (pure logic and tests), `web/` (local UI), `docs/` (GitHub Pages explainer).

## Scope and accuracy

What it does **not** do, and the calls made:

- Not a payroll or tax service. No salary TDS for employees (that depends on the whole year's income), no PF, ESI, professional tax, bonus or gratuity; no TDS returns or certificates.
- Statutory deductions (other deductions and TDS) are never reduced by the cap; only advance recovery is. A warning shows when they alone exceed it. TDS counts toward the cap.
- TDS is worked on the month's gross as one payment, and treated as a single contract per driver per financial year.
- Base pay is not effective-dated: changing it changes every month, past ones included. Trip rates are snapshotted per trip.
- A driver with entries cannot be deleted (that would lose an advance balance); set an end month instead.
- Base pay is a full month for every month between the start and end months; absences are recorded as deductions.
- Every rate, limit and cap is a user-editable parameter labelled "check current rules". Confirm with your tax adviser and your state's labour department.

## Licence

MIT — see [LICENSE](LICENSE).
