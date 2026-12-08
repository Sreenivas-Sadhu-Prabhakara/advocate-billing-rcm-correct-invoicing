# Advocate Billing with RCM-Correct Invoicing & TDS

A free, single-binary tool for Indian advocates and small law firms. Legal services supplied to a business entity are taxable in the **client's** hands under reverse charge — the client pays the GST direct to the government, the advocate charges none and owes none. To anybody who is not a business entity, or to a small one, the same service is **exempt**. This tool gets that direction right on every bill, tracks the tax clients deduct under **section 194J**, and reconciles what actually arrived against your **Form 26AS** and AIS.

Part of **[Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/)**, a set of free, open-source tools for small businesses. Explainer: <https://sreenivas-sadhu-prabhakara.github.io/advocate-billing-rcm-correct-invoicing/>

## What it does

- **Decides who pays, per client.** Record what each client is — private person, business entity, another advocate, government body, somebody abroad — and for a business entity, last year's aggregate turnover. Every bill to that client then comes out as reverse charge, exempt or forward charge, with the notification it comes from.
- **Issues the right document.** A tax invoice carrying the reverse-charge declaration, a bill of supply for an exempt supply, or a plain fee note where you are not registered — and where your client is registered and you are not, a note that the client raises its own invoice. The exact sentence for the paper is printed ready to copy.
- **Keeps disbursements out.** A court fee or filing fee paid in the client's name and recovered at cost is a pure-agent recovery: outside the value of the supply, and outside the deduction.
- **Works out the deduction.** Section 194J bites on the year's aggregate, so the bill that crosses the limit carries the deduction on everything credited that year. The tool tracks the running total per client per financial year and shows what should actually arrive.
- **Reconciles three sets of figures.** What you billed · what arrived with what the client said it deducted · what has actually been credited in your 26AS. The gap between the last two is named, client by client, with the statement lines that match no client listed separately.
- **Audits a bill you already issued.** It flags GST charged on a reverse-charge bill (tax you collected and now owe), GST on an exempt bill, a deduction that does not match the section, and a client that paid you gross.
- **Refuses to guess.** Three cases are settings rather than answers: a Government client, a senior advocate briefed by another advocate, and a client outside India. Every bill follows your setting and still says on its face that the choice was yours.
- **CSV in and out.** Import your 26AS or AIS extract; export the billing book and the reconciliation for your accountant.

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
| TDS on fees for professional services, 10%, on the year's aggregate | Income-tax Act 1961, s. 194J | Rate and limit **editable — the limit has been raised, check current rules** |
| Higher rate where PAN is not furnished (20%) | Income-tax Act 1961, s. 206AA | Shown where no PAN is recorded |
| TDS is on the amount excluding GST shown separately | CBDT Circular No. 23/2017 | The deduction base |
| Credit for tax deducted; consequences of deducting without depositing; TDS certificate | Income-tax Act 1961, ss. 199, 201, 203; Income-tax Rules 1962, r. 37BA | The 26AS reconciliation and its findings |

The GST rate on legal services defaults to 18% and is editable: check current rules.

## Install and run

Go 1.25 or later, standard library only:

```sh
go build -o advocate-billing-rcm-correct-invoicing .
./advocate-billing-rcm-correct-invoicing        # open http://127.0.0.1:8080/
./advocate-billing-rcm-correct-invoicing -addr 127.0.0.1:8231 -data ~/chambers.json
go test ./...
```

Everything is stored in one JSON file (`-data`, default `./advocate-billing-rcm-correct-invoicing-data.json`). Only your user account can read it, and it is written atomically. The tool binds to loopback and makes **no outbound network call**. It files nothing on the GST portal and reads nothing from the income-tax portal — you download your own 26AS and import it.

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
  - sections 206AB and 194Q
  - a TDS ledger carried between financial years
- **What a check cannot do:** a GSTIN is verified for shape and check character offline, which cannot confirm it is registered. PAN and TAN are verified for shape only — PAN has no published check digit. The PAN's fourth character is shown as a hint when it contradicts the client type you recorded, never as a decision.
- **The deductor match** in the reconciliation uses TAN first, then a cautious name match that ignores "Private Limited", "Ltd", "LLP" and the like. It leaves a line unmatched rather than attach it to the wrong client. Record each client's TAN — it is on every Form 16A — and the match becomes exact.
- **Turnover** is whatever the client told you. The tool cannot verify it, and a business client with no figure recorded is treated as small (and warned about), because that is the safer error: it under-states the client's liability rather than making you charge tax you must not charge.
- Money is held in integer paise throughout; no amount is ever a binary float. Rounding is half up, and the expected deduction is rounded to the whole rupee by default because tax is deposited in whole rupees.

## Licence

MIT. See [LICENSE](LICENSE).
