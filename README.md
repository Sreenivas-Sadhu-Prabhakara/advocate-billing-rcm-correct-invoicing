# Advocate Billing with RCM-Correct Invoicing & TDS

A free, single-binary tool for Indian advocates and small law firms. Legal services supplied to a business entity are taxable in the **client's** hands under reverse charge — the client pays the GST direct to the government, the advocate charges none and owes none. To anybody who is not a business entity, or to a small one, the same service is **exempt**. This tool gets that direction right on every bill, tracks the tax clients deduct under **section 393(1)** of the Income-tax Act 2025 (**section 194J** of the 1961 Act before April 2026), and reconciles what actually arrived against your **Form 168** (Form 26AS for years up to 2025-26) and AIS.

Part of **[Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/)**, a set of free, open-source tools for small businesses. Explainer: <https://sreenivas-sadhu-prabhakara.github.io/advocate-billing-rcm-correct-invoicing/>

## What it does

- **Decides who pays, per client.** Record what each client is — private person, business entity, another advocate, government body, somebody abroad — and for a business entity, last year's aggregate turnover. Every bill to that client then comes out as reverse charge, exempt or forward charge, with the notification it comes from.
- **Issues the right document.** A tax invoice carrying the reverse-charge declaration, a bill of supply for an exempt supply, or a plain fee note where you are not registered — and where your client is registered and you are not, a note that the client raises its own invoice. The exact sentence for the paper is printed ready to copy.
- **Keeps disbursements out.** A court fee or filing fee paid in the client's name and recovered at cost is a pure-agent recovery: outside the value of the supply, and outside the deduction.
- **Works out the deduction.** It asks who pays, because an individual, proprietor or HUF below a turnover limit does not have to deduct. For everybody else the deduction bites on the year's aggregate, so the bill that crosses the limit carries the deduction on everything credited that year. The tool tracks the running total per client per financial year and shows what should actually arrive. The limit, section and form names follow the date of the bill.
- **Reconciles three sets of figures.** What you billed · what arrived with what the client said it deducted · what has actually been credited in your annual tax statement. The gap between the last two is named, client by client, with the statement lines that match no client listed separately.
- **Audits a bill you already issued.** It flags GST charged on a reverse-charge bill (tax you collected and now owe), GST on an exempt bill, a deduction that does not match the section, and a client that paid you gross.
- **Refuses to guess.** Three cases are settings rather than answers: a Government client, a senior advocate briefed by another advocate, and a client outside India. Every bill follows your setting and still says on its face that the choice was yours.
- **CSV in and out.** Import your tax statement or AIS extract; export the billing book and the reconciliation for your accountant.

## Who it's for

Advocates and small law firms in India who raise their own fee notes, and the accountants who prepare their figures.

## The named rules it implements

| Rule | Instrument | In the tool |
| --- | --- | --- |
| Legal services by an individual advocate (incl. a senior advocate) or a firm of advocates to a **business entity in the taxable territory**: tax payable by the recipient | Notification No. 13/2017-Central Tax (Rate), Sl. No. 2; CGST Act 2017, s. 9(3) | The bill shows **no GST**; the client's own liability is stated separately |
| Legal services to a person other than a business entity, to a small business entity, or (by a non-senior advocate or firm) to another advocate: **exempt** | Notification No. 12/2017-Central Tax (Rate), Sl. No. 45 | Exempt, nothing payable by either side |
| Small-business turnover test (the registration-exemption amount) | Same notification | Default ₹20 lakh, **editable — lower in some States, check current rules** |
| Supplier making only reverse-charge supplies is exempt from registration | Notification No. 5/2017-Central Tax | Registration verdict on the practice |
| Person supplying wholly exempt services is not liable to register | CGST Act 2017, s. 23(1)(a) | Registration verdict |
| Liability to register above the threshold | CGST Act 2017, s. 22 | Watches your forward-charge receipts |
| A tax invoice must state whether tax is payable on reverse charge | CGST Rules 2017, r. 46 | The declaration is printed for the bill |
| Bill of supply for an exempt supply | CGST Act 2017, s. 31(3)(c); CGST Rules 2017, r. 49 | Document type follows the charge |
| Registered recipient issues the invoice for a reverse-charge supply from an unregistered supplier | CGST Act 2017, s. 31(3)(f) | Flagged on the bill |
| Pure agent: expenditure recovered at cost is outside the value of supply | CGST Rules 2017, r. 33 | Disbursement lines |
| Tax collected is payable to the government whether or not properly collected | CGST Act 2017, s. 76 | The bill checker's hardest finding |
| TDS on fees for professional services, 10%, on the year's aggregate | From 1 April 2026: Income-tax Act 2025, s. 393(1) Table Sl. No. 6(iii), payment code 1027. Before: Income-tax Act 1961, s. 194J | Chosen by the bill date; see the table below |
| Who has to deduct: everybody except an individual or HUF whose turnover last year was not above ₹1 crore (business) or ₹50 lakh (profession), or who pays for a personal matter | s. 402(37), earlier s. 194J | Asked for each business or advocate client |
| Higher rate where the advocate's PAN is not given to the client (20%) | s. 397(2), earlier s. 206AA | Stated beside the normal deduction where your PAN is not recorded, and recognised by the bill checker |
| TDS is on the amount excluding GST shown separately | CBDT Circular No. 23/2017 (issued under the 1961 Act) | The deduction base |
| Credit for tax deducted; failing to deduct or deposit; TDS certificate | ss. 390(5), 398, 395(4), earlier ss. 199, 201, 203 and Income-tax Rules 1962, r. 37BA | The reconciliation and its findings |

The GST rate on legal services defaults to 18% and is editable: check current rules.

### TDS figures and form names by bill date

These live in one place, `internal/advocate/tdslaw.go`. All sources were checked on 22 December 2026.
Under Rates & rules you can type your own limit or section. It then applies to every bill, whatever its date, and the tool says where that differs from this table. Leave both blank to follow the table.

| Bills dated | Limit for the year | Section | Certificate | Annual statement | Source |
| --- | --- | --- | --- | --- | --- |
| up to 31 March 2025 | ₹30,000 | 194J | Form 16A | Form 26AS | [TaxGuru, FY 2025-26 TDS table](https://taxguru.in/income-tax/tds-tcs-provisions-applicable-fy-2025-2026.html) |
| 1 April 2025 to 31 March 2026 | ₹50,000 | 194J | Form 16A | Form 26AS | same |
| from 1 April 2026 | ₹50,000 | 393(1) Table Sl. No. 6(iii), code 1027 | Form 131 | Form 168 | [s. 393](https://eztax.in/income-tax-act-2025/section-393), [payment codes](https://taxguru.in/?p=1041298), [form numbers](https://taxguru.in/income-tax/old-vs-new-income-tax-forms-mapping-commonly-used-form.html) |

Other sources: [who has to deduct, s. 402(37)](https://eztax.in/income-tax-act-2025/section-402); [failing to deduct, s. 398](https://eztax.in/income-tax-act-2025/section-398); [old and new section numbers](https://www.aubsp.com/section-wise-comparison-between-income-tax-act-2025-and-income-tax-act-1961/25/); [which Act applies around 1 April 2026](https://bcasonline.org/wp-content/uploads/2026/04/Convergence-Divergence-Provisions-Procedures-of-TDS-and-TCS-Changes-in-Income-Tax-Act-2025-vs-Income-Tax-Act-1961.pdf). These are commercial and professional reproductions: the official income-tax site refuses automated reading.

Not in the table, and only mentioned in the tool: the rate cut from 10% to 7.5% for [14 May 2020 to 31 March 2021](https://taxguru.in/income-tax/revised-tds-tcs-rate-applicable-wef-14-05-2020.html), and the limit of ₹20,000 before [1 July 2010](https://www.indiabudget.gov.in/budget_archive/ub2010-11/mem/mem1.pdf).

**If you used an earlier version:** your file opens and no amount in it changes. Its one limit (₹50,000) stays in use until you press "Use the limit and section of each bill's date"; the notice at the top lists every bill whose expected deduction that changes. The section it carried (194J) was the tool's own default, so bills dated from 1 April 2026 now quote s. 393(1) without asking. The notice also names the clients for whom you have not yet said who pays; their bills keep the deduction setting you saved.

## Install and run

Go 1.25 or later, standard library only:

```sh
go build -o advocate-billing-rcm-correct-invoicing .
./advocate-billing-rcm-correct-invoicing        # open http://127.0.0.1:8080/
./advocate-billing-rcm-correct-invoicing -addr 127.0.0.1:8231 -data ~/chambers.json
go test ./...
```

Everything is stored in one JSON file (`-data`, default `./advocate-billing-rcm-correct-invoicing-data.json`). Only your user account can read it, and it is written atomically. The tool binds to loopback and makes **no outbound network call**. It files nothing on the GST portal and reads nothing from the income-tax portal — you download your own tax statement and import it.

Layout: `internal/advocate/` holds the rules (pure functions, tested). `server.go` and `store.go` hold the local JSON API and the data file. `web/` is the embedded interface. `docs/` is the GitHub Pages explainer.

## Scope and accuracy

- **Not legal or tax advice.** Rates, thresholds and limits change by notification and by Finance Act, so each one is a parameter you can edit. Where the tool is not confident of a rule it says so on the answer and leaves the choice to you, rather than quoting a serial number it cannot verify.
- **Three cases the tool will not decide:** a Government, local-authority or governmental-authority client; a senior advocate briefed by another advocate; a client outside India. Each is a setting labelled "check current rules", and a bill that relies on one says so.
- **Intra-State only.** GST is split CGST/SGST. There is no IGST output, no place-of-supply logic and no export-of-services treatment.
- **Not covered:**
  - e-invoicing and GST returns of any kind
  - the client's own self-invoice and payment voucher under reverse charge
  - arbitral tribunal services, which have their own entry
  - a senior advocate's fees billed through the instructing advocate
  - credit notes
  - advance tax and your own income-tax computation
  - a client type of its own for a body with no business, such as a housing society: record it as a private person for GST, and tick that it deducts tax
  - TDS on purchases (s. 393(1) Table Sl. No. 8(ii), earlier s. 194Q) and the old higher rate for non-filers (s. 206AB of the 1961 Act)
  - the separate deduction by an individual or HUF who pays you more than ₹50 lakh in a year (s. 393(1) Table Sl. No. 6(ii), earlier s. 194M)
  - a TDS ledger carried between financial years
- **What a check cannot do:** a GSTIN is verified for shape and check character offline, which cannot confirm it is registered. PAN and TAN are verified for shape only — PAN has no published check digit. The PAN's fourth character is shown as a hint when it contradicts the client type you recorded, never as a decision.
- **The bill date stands in for the credit date.** The law goes by the earlier of credit in the client's books and payment. Where the first payment falls on the other side of 1 April 2026 from the bill, the tool says which section and forms would then apply. Across 1 April 2025 it says that the other year's limit may decide.
- **Turnover, who pays and the deduction setting are yearly answers.** When you change them for a client with bills in earlier years, the tool asks from which year the new answers hold, and earlier bills keep the old ones. Choose "every year" only to correct a mistake. The client type itself (business, private, and so on) is one answer for all bills.
- **The deductor match** in the reconciliation uses TAN first, then a cautious name match that ignores "Private Limited", "Ltd", "LLP" and the like. It leaves a line unmatched rather than attach it to the wrong client. Record each client's TAN — it is on every TDS certificate — and the match becomes exact.
- **Turnover** is whatever the client told you. The tool cannot verify it, and a business client with no figure recorded is treated as small (and warned about), because that is the safer error: it under-states the client's liability rather than making you charge tax you must not charge.
- Money is held in integer paise throughout; no amount is ever a binary float. Rounding is half up, and the expected deduction is rounded to the whole rupee by default because tax is deposited in whole rupees.

## Licence

MIT. See [LICENSE](LICENSE).
