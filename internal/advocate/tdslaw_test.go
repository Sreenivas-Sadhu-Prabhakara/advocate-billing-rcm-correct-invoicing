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
	// The published version wrote 194J into every file. Each bill has to quote
	// the section in force on its own date, without anybody pressing a button.
	for i, want := range []string{"194J", "194J", "393(1) Table Sl. No. 6(iii), code 1027"} {
		if got := r.Priced()[i].TDS.Section; got != want {
			t.Errorf("bill %d quotes %q, want %q", i, got, want)
		}
	}
	if text := strings.Join(r.Priced()[2].Warnings, " "); !strings.Contains(text, "nobody has recorded who pays") {
		t.Errorf("the bill does not warn: %s", text)
	}
	if r.Statement[0].Section != "194J" {
		t.Errorf("a saved statement line changed: %+v", r.Statement[0])
	}

	old := r.Outdated()
	text := strings.Join(old.Figures, " ")
	if len(old.Figures) != 1 || !strings.Contains(text, "31 March 2025") {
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

// Section text the advocate typed is kept, and the bill says where it is wrong.
func TestASectionTypedByHandIsKeptAndWarnedAbout(t *testing.T) {
	r := New()
	r.Params.TDSSection = "194J(1)(a)"
	r.Normalise()
	c := ComputeInvoice(practice(IndividualAdvocate), bigBusiness(), r.Params, feeBill("2026-04-01", Rupees(60_000)), 0)
	if c.TDS.Section != "194J(1)(a)" || !strings.Contains(strings.Join(c.Warnings, " "), "code 1027") {
		t.Errorf("section %q, warnings %v", c.TDS.Section, c.Warnings)
	}
	if old := r.Outdated(); len(old.Figures) != 1 || !strings.Contains(old.Figures[0], "from 1 April 2026") {
		t.Errorf("figures = %v", old.Figures)
	}
}

// The turnover test is last year's, so April's answer must not rewrite the
// bills of the years before it.
func TestNewAnswersLeaveEarlierYearsAlone(t *testing.T) {
	r, _, _ := book(t)
	client, err := r.PutClient(Client{Name: "Sharma Traders", Kind: BusinessEntity, Payer: PayerLarge, PrevFYTurnover: Rupees(1_20_00_000)})
	if err != nil {
		t.Fatal(err)
	}
	for _, date := range []string{"2024-06-01", "2025-06-01"} {
		if _, err := r.PutInvoice(Invoice{Date: date, ClientID: client.ID, Lines: []Line{{Kind: LineFee, Amount: Rupees(1_00_000)}}}); err != nil {
			t.Fatal(err)
		}
	}
	expect := func(when string, want ...Paise) {
		t.Helper()
		for i, c := range r.Priced() {
			if c.TDS.Amount != want[i] {
				t.Errorf("%s, %s: deduction %s, want %s", when, c.Number, c.TDS.Amount, want[i])
			}
		}
	}

	small := client
	small.Payer, small.DeductsTDS, small.PrevFYTurnover = PayerSmall, false, Rupees(15_00_000)
	if _, err := r.PutClient(small); err == nil || !strings.Contains(err.Error(), "SR/2024-25/001") || !strings.Contains(err.Error(), "SR/2025-26/001") {
		t.Fatalf("earlier bills were changed without a word: %v", err)
	}
	expect("after the refusal", Rupees(10_000), Rupees(10_000))
	if _, err := r.PutClientFrom(small, "April"); err == nil {
		t.Error("a year of April was accepted")
	}

	if _, err := r.PutClientFrom(small, "2026-27"); err != nil {
		t.Fatal(err)
	}
	expect("from 2026-27", Rupees(10_000), Rupees(10_000))
	if got := r.Priced()[1].Treatment.Charge; got != RCM {
		t.Errorf("last year's bill moved to %q", got)
	}
	if got := r.Reconcile("2025-26").Clients[0].Duty; got != DutyBound {
		t.Errorf("last year's duty = %q", got)
	}
	bill, err := r.PutInvoice(Invoice{Date: "2026-04-01", ClientID: client.ID, Lines: []Line{{Kind: LineFee, Amount: Rupees(1_00_000)}}})
	if err != nil {
		t.Fatal(err)
	}
	if c, _ := r.PricedInvoice(bill.ID); c.TDS.Amount != 0 || c.Treatment.Charge != Exempt {
		t.Errorf("this year's bill: deduction %s, %s", c.TDS.Amount, c.Treatment.Charge)
	}

	// The answer turns out to hold a year earlier: the year before that stays.
	if _, err := r.PutClientFrom(small, "2025-26"); err != nil {
		t.Fatal(err)
	}
	expect("from 2025-26", Rupees(10_000), 0, 0)
	// An edit that touches none of the answers keeps the history.
	small.Note = "call before noon"
	saved, err := r.PutClient(small)
	if err != nil || len(saved.Earlier) != 1 {
		t.Errorf("earlier = %+v, err %v", saved.Earlier, err)
	}
	expect("after a note", Rupees(10_000), 0, 0)
	if _, err := r.PutClientFrom(small, EveryYear); err != nil {
		t.Fatal(err)
	}
	expect("for every year", 0, 0, 0)
}

func TestATurnoverBelowBothLimitsContradictsALargePayer(t *testing.T) {
	client := bigBusiness()
	client.Payer = PayerLarge
	for turnover, want := range map[Paise]int{Rupees(50_00_000): 1, Rupees(50_00_001): 0, 0: 0} {
		client.PrevFYTurnover = turnover
		c := ComputeInvoice(practice(IndividualAdvocate), client, DefaultParams(), feeBill("2026-11-10", Rupees(1_00_000)), 0)
		if len(c.TDS.Warnings) != want {
			t.Errorf("turnover %s: warnings %v", turnover, c.TDS.Warnings)
		}
	}
}

// The limit went up on 1 April 2025, so a fee between the two limits may or may
// not have carried tax when it was billed one side of that day and paid the other.
func TestABillPaidAcrossTheChangeOfLimitIsNamed(t *testing.T) {
	for _, c := range []struct {
		billed, paid string
		fee, tds     Paise
		want         bool
	}{
		{"2025-03-28", "2025-04-20", Rupees(40_000), 0, true},
		{"2025-04-03", "2025-03-28", Rupees(40_000), Rupees(4_000), true},
		{"2025-03-28", "2025-04-20", Rupees(50_001), Rupees(5_000), false},
		{"2025-03-28", "2025-03-31", Rupees(40_000), 0, false},
	} {
		r := New()
		r.Clients = []Client{bigBusiness()}
		r.Invoices = []Invoice{feeBill(c.billed, c.fee)}
		r.Receipts = []Receipt{{ID: "r1", ClientID: "c1", InvoiceID: "i1", Date: c.paid, Amount: c.fee - c.tds, TDSWithheld: c.tds}}
		if got := strings.Contains(findingText(r.Bills()[0].Diagnosis), "The first money came"); got != c.want {
			t.Errorf("%s paid %s, %s: noted = %v", c.billed, c.paid, c.fee, got)
		}
	}
}

func TestAnUnpaidBillWithoutTDSQuotesNoDeduction(t *testing.T) {
	r := New()
	client := bigBusiness()
	client.Payer, client.DeductsTDS, client.PrevFYTurnover, client.AboveThreshold = PayerSmall, false, 0, true
	r.Clients = []Client{client}
	r.Invoices = []Invoice{feeBill("2026-11-10", Rupees(1_00_000))}
	if text := r.Bills()[0].Diagnosis[0].Text; strings.Contains(text, "393") || !strings.Contains(text, "the whole bill, ₹1,00,000.00") {
		t.Errorf("diagnosis = %q", text)
	}
}

// A society with no business is not an individual paying for a personal matter.
func TestADeductingClientWithoutABusinessIsNotToldItNeedNot(t *testing.T) {
	c := ComputeInvoice(practice(IndividualAdvocate), Client{ID: "c1", Name: "Lake View Society", Kind: PrivatePerson, DeductsTDS: true},
		DefaultParams(), feeBill("2026-11-10", Rupees(1_00_000)), 0)
	if text := strings.Join(c.TDS.Warnings, " "); c.TDS.Amount != Rupees(10_000) || !strings.Contains(text, "a society") {
		t.Errorf("deduction %s, warnings %s", c.TDS.Amount, text)
	}
}

// Form 168 and the AIS report the same deduction: adding both would hide a gap.
func TestTheSameYearFromTwoStatementsIsNamed(t *testing.T) {
	r := New()
	r.Clients = []Client{bigBusiness()}
	r.Statement = []StatementRow{
		{ID: "a", Source: "26AS", FY: "2026-27", DeductorTAN: "BLRA12345B", TaxDeducted: Rupees(12_000)},
		{ID: "b", Source: "AIS", FY: "2026-27", DeductorTAN: "BLRA12345B", TaxDeducted: Rupees(12_000)},
	}
	if text := findingText(r.Reconcile("2026-27").Clients[0].Findings); !strings.Contains(text, "counted twice") {
		t.Errorf("findings = %s", text)
	}
	r.Statement = r.Statement[:1]
	if text := findingText(r.Reconcile("2026-27").Clients[0].Findings); strings.Contains(text, "counted twice") {
		t.Errorf("one source flagged: %s", text)
	}
}

func TestTheCutRateOf2020IsNamed(t *testing.T) {
	for date, want := range map[string]bool{"2020-05-13": false, "2020-05-14": true, "2021-03-31": true, "2021-04-01": false} {
		c := ComputeInvoice(practice(IndividualAdvocate), bigBusiness(), DefaultParams(), feeBill(date, Rupees(1_00_000)), 0)
		if got := strings.Contains(strings.Join(c.TDS.Warnings, " "), "7.5%"); got != want {
			t.Errorf("%s: named = %v", date, got)
		}
	}
}
