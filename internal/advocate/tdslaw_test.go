package advocate

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

// The last day of each rule and the first day of the next.
func TestTDSLawChangesOnTheRightDay(t *testing.T) {
	cases := []struct {
		date                                   string
		limit                                  Paise
		section, cite, certificate, statements string
	}{
		{"2025-03-31", Rupees(30_000), "194J", "Income-tax Act 1961, s. 194J", "Form 16A", "Form 26AS"},
		{"2025-04-01", Rupees(50_000), "194J", "Income-tax Act 1961, s. 194J", "Form 16A", "Form 26AS"},
		{"2026-03-31", Rupees(50_000), "194J", "Income-tax Act 1961, s. 194J", "Form 16A", "Form 26AS"},
		{"2026-04-01", Rupees(50_000), "393(1) Table Sl. No. 6(iii), code 1027", "Income-tax Act 2025, s. 393(1) Table Sl. No. 6(iii)", "Form 131", "Form 168"},
	}
	for _, c := range cases {
		law := LawOn(c.date)
		if law.Certificate != c.certificate || law.Statement != c.statements {
			t.Errorf("%s: %s and %s, want %s and %s", c.date, law.Certificate, law.Statement, c.certificate, c.statements)
		}
		at := ComputeInvoice(practice(IndividualAdvocate), bigBusiness(), DefaultParams(), feeBill(c.date, c.limit), 0)
		if at.TDS.Applies {
			t.Errorf("%s: a fee of exactly %s carried a deduction", c.date, c.limit)
		}
		over := ComputeInvoice(practice(IndividualAdvocate), bigBusiness(), DefaultParams(), feeBill(c.date, c.limit+Rupees(10)), 0)
		if want := TaxAt(c.limit+Rupees(10), 1000); over.TDS.Amount != want {
			t.Errorf("%s: deduction just over the limit = %s, want %s", c.date, over.TDS.Amount, want)
		}
		if over.TDS.Section != c.section || !strings.Contains(SummariseBasis(over.TDS.Basis), c.cite) {
			t.Errorf("%s: quotes %q on the basis of %s", c.date, over.TDS.Section, SummariseBasis(over.TDS.Basis))
		}
		if len(over.TDS.Warnings) != 0 {
			t.Errorf("%s: unexpected warnings %v", c.date, over.TDS.Warnings)
		}
	}
	if LawForFY("2025-26").Statement != "Form 26AS" || LawForFY("2026-27").Statement != "Form 168" {
		t.Error("the statement form does not follow the financial year")
	}
}

func TestAClientMustSayWhoPays(t *testing.T) {
	r, _, _ := book(t)
	if _, err := r.PutClient(Client{Name: "Corner Store", Kind: BusinessEntity}); err == nil || !strings.Contains(err.Error(), "who pays") {
		t.Errorf("a business client with no payer type was accepted: %v", err)
	}
	if _, err := r.PutClient(Client{Name: "Corner Store", Kind: BusinessEntity, Payer: "friend"}); err == nil {
		t.Error("a payer type of friend was accepted")
	}
}

// A small proprietor and a fellow advocate below the limit pay in full and
// have defaulted on nothing.
func TestASmallProprietorDoesNotDeduct(t *testing.T) {
	r, _, _ := book(t)
	for _, kind := range []ClientKind{BusinessEntity, AdvocateClient} {
		client, err := r.PutClient(Client{Name: "Small " + string(kind), Kind: kind, Payer: PayerSmall, AboveThreshold: true})
		if err != nil {
			t.Fatalf("PutClient: %v", err)
		}
		if client.DeductsTDS {
			t.Errorf("%s: a small payer defaults to deducting", kind)
		}
		inv, err := r.PutInvoice(Invoice{Date: "2026-11-10", ClientID: client.ID, Lines: []Line{{Kind: LineFee, Amount: Rupees(1_00_000)}}})
		if err != nil {
			t.Fatalf("PutInvoice: %v", err)
		}
		if _, err := r.PutReceipt(Receipt{InvoiceID: inv.ID, Date: "2026-11-20", Amount: Rupees(1_00_000)}); err != nil {
			t.Fatalf("PutReceipt: %v", err)
		}
		for _, b := range r.Bills() {
			if b.InvoiceID != inv.ID {
				continue
			}
			if b.NetReceivable != Rupees(1_00_000) || !b.Settled || b.PaidGross {
				t.Errorf("%s: net %s, settled %v, paid gross %v", kind, b.NetReceivable, b.Settled, b.PaidGross)
			}
			if !strings.Contains(b.TDS.Reason, "₹1 crore") {
				t.Errorf("%s: the reason does not give the turnover test: %q", kind, b.TDS.Reason)
			}
		}
	}
}

func TestATurnoverAboveTheLimitContradictsASmallPayer(t *testing.T) {
	client := bigBusiness() // ₹5 crore
	client.Payer, client.DeductsTDS = PayerSmall, false
	c := ComputeInvoice(practice(IndividualAdvocate), client, DefaultParams(), feeBill("2026-11-10", Rupees(1_00_000)), 0)
	if !strings.Contains(strings.Join(c.Warnings, " "), "has to deduct") {
		t.Errorf("the contradiction is not named: %v", c.Warnings)
	}
	client.PrevFYTurnover = Rupees(1_00_00_000)
	c = ComputeInvoice(practice(IndividualAdvocate), client, DefaultParams(), feeBill("2026-11-10", Rupees(1_00_000)), 0)
	if len(c.TDS.Warnings) != 0 {
		t.Errorf("a turnover of exactly ₹1 crore is not above it: %v", c.TDS.Warnings)
	}
}

// Only a client known to be bound is said to have defaulted.
func TestPaidGrossBlamesOnlyAClientBoundToDeduct(t *testing.T) {
	for _, c := range []struct {
		payer Payer
		blame bool
	}{{PayerEntity, true}, {PayerLarge, true}, {PayerUnknown, false}, {PayerSmall, false}} {
		r := New()
		client := bigBusiness()
		client.Payer = c.payer
		r.Clients = []Client{client}
		r.Invoices = []Invoice{feeBill("2026-11-10", Rupees(1_00_000))}
		r.Receipts = []Receipt{{ID: "r1", ClientID: "c1", InvoiceID: "i1", Date: "2026-11-20", Amount: Rupees(1_00_000)}}
		text := findingText(r.Bills()[0].Diagnosis) + findingText(r.Reconcile("2026-27").Clients[0].Findings)
		check := CheckBill(practice(IndividualAdvocate), client, DefaultParams(), CheckInput{Date: "2026-11-10", Fees: Rupees(1_00_000), Received: Rupees(1_00_000)})
		text += findingText(check.Findings)
		blamed := strings.Contains(text, "liability of its own") || strings.Contains(text, "should have been deducted") || strings.Contains(text, "was due under section")
		if blamed != c.blame {
			t.Errorf("payer %q: blamed = %v, want %v: %s", c.payer, blamed, c.blame, text)
		}
	}
}

// A file written by the published version: one limit and one section for every
// bill, and clients with no payer type.
const publishedFile = `{
  "practice": {"name": "S. Rao", "standing": "individual", "pan": "ABCPR1234K", "invoicePrefix": "SR"},
  "params": {"gstRateBps": 1800, "smallBusinessThreshold": 200000000, "tdsRateBps": 1000, "tdsNoPanRateBps": 2000,
    "tds194jThreshold": 5000000, "tdsSection": "194J", "governmentClient": "ask", "seniorToAdvocate": "ask",
    "foreignClient": "ask", "roundTdsToRupee": true},
  "clients": [{"id": "c1", "name": "Acme", "kind": "business", "aboveThreshold": true, "deductsTds": true}],
  "invoices": [
    {"id": "a", "number": "SR/2024-25/001", "date": "2025-03-31", "clientId": "c1", "lines": [{"kind": "fee", "amount": 4000000}]},
    {"id": "b", "number": "SR/2025-26/001", "date": "2026-03-31", "clientId": "c1", "lines": [{"kind": "fee", "amount": 10000000}]},
    {"id": "c", "number": "SR/2026-27/001", "date": "2026-04-01", "clientId": "c1", "lines": [{"kind": "fee", "amount": 10000000}]}
  ],
  "receipts": [], "statement": [{"id": "s", "source": "26AS", "fy": "2026-27", "deductorName": "Acme", "section": "194J", "amountPaid": 10000000, "taxDeducted": 1000000}]
}`

func TestAPublishedFileKeepsItsFiguresUntilTheDatedOnesAreTaken(t *testing.T) {
	r := New()
	if err := json.Unmarshal([]byte(publishedFile), r); err != nil {
		t.Fatal(err)
	}
	r.Normalise()
	expect := func(when string, want ...Paise) {
		t.Helper()
		for i, c := range r.Priced() {
			if c.TDS.Amount != want[i] {
				t.Errorf("%s, %s: deduction %s, want %s", when, c.Number, c.TDS.Amount, want[i])
			}
		}
	}
	expect("on opening", 0, Rupees(10_000), Rupees(10_000))
	if got := r.Priced()[2].TDS.Section; got != "194J" {
		t.Errorf("the saved section was changed silently to %q", got)
	}
	if text := strings.Join(r.Priced()[2].Warnings, " "); !strings.Contains(text, "code 1027") || !strings.Contains(text, "nobody has recorded who pays") {
		t.Errorf("the bill does not warn: %s", text)
	}
	if r.Statement[0].Section != "194J" {
		t.Errorf("a saved statement line changed: %+v", r.Statement[0])
	}

	old := r.Outdated()
	text := strings.Join(old.Figures, " ")
	if len(old.Figures) != 2 || !strings.Contains(text, "31 March 2025") || !strings.Contains(text, "from 1 April 2026") {
		t.Errorf("figures = %v", old.Figures)
	}
	if len(old.Changes) != 1 || !strings.Contains(old.Changes[0], "SR/2024-25/001") || !strings.Contains(old.Changes[0], "₹4,000.00") {
		t.Errorf("changes = %v", old.Changes)
	}

	r.Params = r.Params.Dated()
	expect("after taking the dated figures", Rupees(4_000), Rupees(10_000), Rupees(10_000))
	if got := r.Priced()[2].TDS.Section; got != "393(1) Table Sl. No. 6(iii), code 1027" {
		t.Errorf("section = %q", got)
	}
	if got := r.Outdated(); len(got.Figures) != 0 {
		t.Errorf("still out of date: %v", got.Figures)
	}
	if fresh := New().Outdated(); len(fresh.Figures) != 0 {
		t.Errorf("a new book starts out of date: %v", fresh.Figures)
	}
}

// The bill date stands in for the credit date; where the payment falls the
// other side of 1 April 2026 the tool has to say so.
func TestABillPaidAcrossTheChangeOfActIsNamed(t *testing.T) {
	for _, c := range []struct{ billed, paid, want string }{
		{"2026-03-20", "2026-04-10", "Form 131"},
		{"2026-04-05", "2026-03-20", "Form 16A"},
		{"2026-03-20", "2026-03-31", ""},
		{"2026-04-01", "2026-05-10", ""},
	} {
		r := New()
		r.Clients = []Client{bigBusiness()}
		r.Invoices = []Invoice{feeBill(c.billed, Rupees(1_00_000))}
		r.Receipts = []Receipt{{ID: "r1", ClientID: "c1", InvoiceID: "i1", Date: c.paid, Amount: Rupees(90_000), TDSWithheld: Rupees(10_000)}}
		text := findingText(r.Bills()[0].Diagnosis)
		if c.want == "" && strings.Contains(text, "The first money came") {
			t.Errorf("%s paid %s: %s", c.billed, c.paid, text)
		}
		if c.want != "" && !strings.Contains(text, c.want+" as the certificate") {
			t.Errorf("%s paid %s does not name %s: %s", c.billed, c.paid, c.want, text)
		}
	}
}

func TestReconciliationNamesTheFormsOfItsYear(t *testing.T) {
	for _, c := range []struct{ fy, date, statement, certificate, header, never string }{
		{"2025-26", "2026-03-31", "Form 26AS", "Form 16A", "tds_in_26as", "Form 168"},
		{"2026-27", "2026-04-01", "Form 168", "Form 131", "tds_in_form_168", "26AS"},
	} {
		r := New()
		r.Clients = []Client{bigBusiness()}
		r.Invoices = []Invoice{feeBill(c.date, Rupees(1_00_000))}
		r.Receipts = []Receipt{{ID: "r1", ClientID: "c1", InvoiceID: "i1", Date: c.date, Amount: Rupees(90_000), TDSWithheld: Rupees(10_000)}}
		rec := r.Reconcile(c.fy)
		text := findingText(rec.Notes) + findingText(rec.Clients[0].Findings)
		if !strings.Contains(text, c.statement) || !strings.Contains(text, c.certificate) || strings.Contains(text, c.never) {
			t.Errorf("%s: %s", c.fy, text)
		}
		var buf bytes.Buffer
		if err := WriteReconCSV(&buf, rec); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(buf.String(), c.header) || strings.Contains(buf.String(), c.never) {
			t.Errorf("%s CSV:\n%s", c.fy, buf.String())
		}
	}
}

func TestABlankStatementSectionFollowsTheYear(t *testing.T) {
	rows, _, err := ReadStatementCSV(strings.NewReader("fy,deductor_name,tax_deducted\n2025-26,Acme,100\n2026-27,Acme,100\n"))
	if err != nil {
		t.Fatal(err)
	}
	if rows[0].Section != "194J" || !strings.Contains(rows[1].Section, "1027") {
		t.Errorf("sections = %q, %q", rows[0].Section, rows[1].Section)
	}
}
