# Driver Bata & Advance Ledger

A free, single-binary tool for Indian fleet owners: a per-driver ledger of trips, bata, halt allowance, advances (udhaar), fuel adjustments and deductions that works out each month's payslip, recovers advances within a deduction cap, carries the advance balance forward, and produces a payslip ready to send over WhatsApp.

Part of [Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/) — free, open-source tools for micro and small businesses in India and the Philippines. Explainer: https://sreenivas-sadhu-prabhakara.github.io/driver-bata-advance-ledger/

## What it does

Driver pay is base + per-trip bata + halt allowance − advances ± fuel adjustments, usually worked out by hand, so payday disputes are routine. This tool keeps the working in one place:

- **Record** trips (route, days, halt nights; the driver's rates are copied onto the trip so a later rate change does not rewrite past pay; optional flat bata), advances, cash repayments, fuel adjustments (shortage or owed to the driver) and other additions or deductions.
- **Payslip per driver per month**: gross = base + bata + halt + additions; less deductions and (contractors only) TDS; less advance recovery, limited by the driver's monthly recovery plan, the deduction cap and what is left of the pay. For an employee the cap covers every deduction. What cannot be taken goes onto the advance balance; over-repayments come back in pay. Every month is recomputed from the driver's first month, so editing an old entry flows through.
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
| Limit on total deductions from wages | Code on Wages, 2019, s.18, in force since 21 November 2025 ([source](https://www.taxmann.com/post/blog/wages-central-rules-2026-code-on-wages-chapter-wise-guide/), checked 22 December 2026). Before that, Payment of Wages Act, 1936, s.7(3) | Employees: all deductions together, advance recovery included, stay within 50% of gross pay (editable); the rest carries forward. The Code does not govern contract payments, so for contractors the figure limits only advance recovery. *Check current rules.* |
| Minimum wages | State notifications under the Code on Wages, 2019, which since 21 November 2025 covers every job ([source](https://www.aaptaxlaw.com/labour-codes/minimum-wage-floor-wage-code-on-wages.html), checked 22 December 2026) | No figure shipped. You enter your own monthly reference; an employee's base below it is flagged. *Check current rules.* |
| TDS on payments to contractors | Pay from April 2026: Income-tax Act, 2025, s.393(1), Table Sl. No. 6(i), payment code 1023 (individual/HUF) or 1024 (others); no-PAN rate s.397(2). Up to March 2026: Income-tax Act, 1961, s.194C and s.206AA. Sources: [section 393](https://www.aubsp.com/income-tax-act-2025-section-393), [codes](https://help.tallysolutions.com/tds-nature-of-payment-income-tax-act/), [section 397](https://www.aubsp.com/income-tax-act-2025-section-397), [switch date](https://www.incometax.gov.in/iec/foportal/help/all-topics/e-filing-services/tds-compliance), checked 22 December 2026 | Contractors only, except goods-carriage operators owning ten or fewer with declaration and PAN. The payslip names the provision for its month. Defaults 1% individual/HUF, 2% others, 20% without PAN; limits ₹30,000 per payment and ₹1,00,000 per financial year (April–March). A payment above the first is taxed on its own ([s.194C(5)](https://taxguru.in/income-tax/section-194c-tds-payment-contractor.html), now s.393(1)). Once the year's total is above the second, TDS is on that payment plus the year's earlier untaxed payments. Rounded to the rupee. All editable. *Check current rules.* |
| Who must deduct that TDS | Companies, firms and similar payers always. An individual or HUF only if last year's turnover was above ₹1 crore (business) or ₹50 lakh (profession); the same before and after 1 April 2026 ([source](https://taxgst.in/tds-on-contractors-section-194c-rate-threshold/), checked 22 December 2026) | You answer in Settings, from a month onwards; a payer below the limit gets no TDS. The payslip asks again each April. Until you answer, TDS is worked out as if you must deduct, with a warning. |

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
- For an employee every deduction stops at the cap and the rest goes onto the advance balance. For a contractor only advance recovery is reduced; other deductions and TDS come off in full, count toward the cap, and raise a warning when they alone exceed it.
- The cap is worked on gross pay, bata and halt included. Which allowances count as wages is for your adviser; where bata only repays travel costs the legal limit is lower, so enter a lower percentage.
- The separate 3% limit on fines in the Code on Wages is not checked.
- **Ledgers saved before 22 December 2026** open unchanged. Payslips up to November 2026 keep the old working, in which only advance recovery was capped; the full cap applies from December 2026. The earlier version also let one contract payment above ₹30,000 bring the whole year into TDS. Those payslips keep their figures too and say how much TDS was too much; from December 2026 only the payment above the limit is taxed. If an old payslip took more than the cap from an employee, a note at the top lists it and one button works those months out again. The month is also in Settings.
- The month paid for decides which Income-tax Act is named. Pay for March 2026 that was neither credited nor paid until April falls under the 2025 Act; the tool cannot see that.
- TDS is worked on the month's gross as one payment, and treated as a single contract per driver per financial year. If the business becomes a company during the year, start a new ledger: the company's yearly limit starts from nought.
- Base pay is not effective-dated: changing it changes every month, past ones included. Trip rates are snapshotted per trip.
- A driver with entries cannot be deleted (that would lose an advance balance); set an end month instead.
- Base pay is a full month for every month between the start and end months; absences are recorded as deductions.
- Every rate, limit and cap is a user-editable parameter labelled "check current rules". Confirm with your tax adviser and your state's labour department.

## Licence

MIT — see [LICENSE](LICENSE).
