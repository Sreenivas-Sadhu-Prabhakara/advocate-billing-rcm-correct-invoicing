package advocate

import (
	"strings"
	"testing"
)

// book builds a register with one large business client and one private
// client, which is the shape most advocates' books have.
func book(t *testing.T) (*Register, Client, Client) {
	t.Helper()
	r := New()
	r.Practice = practice(IndividualAdvocate)

	acme, err := r.PutClient(Client{
		Name: "Acme Industries Private Limited", Kind: BusinessEntity,
		Payer: PayerEntity, PrevFYTurnover: Rupees(5_00_00_000), PAN: "AACCA1234C", TAN: "BLRA12345B",
	})
	if err != nil {
		t.Fatalf("PutClient: %v", err)
	}
	kamala, err := r.PutClient(Client{Name: "Mrs Kamala", Kind: PrivatePerson, PAN: "ABCPK1234L"})
	if err != nil {
		t.Fatalf("PutClient: %v", err)
	}
	return r, acme, kamala
}

func TestPutClientFillsTheDeductionDefaultAndRefusesADuplicateName(t *testing.T) {
	r, acme, kamala := book(t)
	if !acme.DeductsTDS {
		t.Error("a business entity should default to deducting")
	}
	if kamala.DeductsTDS {
		t.Error("a private client should default to not deducting")
	}
	if _, err := r.PutClient(Client{Name: "acme industries private limited", Kind: BusinessEntity, Payer: PayerEntity}); err == nil {
		t.Error("a second client with the same name was accepted — the reconciliation would confuse them")
	}
}

func TestInvoiceNumberingRunsPerFinancialYear(t *testing.T) {
	r, acme, _ := book(t)
	first, err := r.PutInvoice(Invoice{Date: "2026-05-02", ClientID: acme.ID,
		Lines: []Line{{Kind: LineFee, Amount: Rupees(40_000)}}})
	if err != nil {
		t.Fatalf("PutInvoice: %v", err)
	}
	if first.Number != "SR/2026-27/001" {
		t.Errorf("first number = %q", first.Number)
	}
	second, err := r.PutInvoice(Invoice{Date: "2026-06-02", ClientID: acme.ID,
		Lines: []Line{{Kind: LineFee, Amount: Rupees(40_000)}}})
	if err != nil {
		t.Fatalf("PutInvoice: %v", err)
	}
	if second.Number != "SR/2026-27/002" {
		t.Errorf("second number = %q", second.Number)
	}
	// A new financial year starts a new series.
	next, err := r.PutInvoice(Invoice{Date: "2027-04-02", ClientID: acme.ID,
		Lines: []Line{{Kind: LineFee, Amount: Rupees(40_000)}}})
	if err != nil {
		t.Fatalf("PutInvoice: %v", err)
	}
	if next.Number != "SR/2027-28/001" {
		t.Errorf("new year's number = %q", next.Number)
	}
	// The same number twice is refused.
	if _, err := r.PutInvoice(Invoice{Date: "2026-07-02", ClientID: acme.ID, Number: "SR/2026-27/001",
		Lines: []Line{{Kind: LineFee, Amount: Rupees(10)}}}); err == nil {
		t.Error("a duplicate serial number was accepted")
	}
	// A bill for a client who does not exist.
	if _, err := r.PutInvoice(Invoice{Date: "2026-07-02", ClientID: "nobody",
		Lines: []Line{{Kind: LineFee, Amount: Rupees(10)}}}); err == nil {
		t.Error("a bill for an unknown client was accepted")
	}
}

// Priced must take the year's aggregate in date order whatever order the bills
// were typed in, because that is what decides which bill carries the TDS.
func TestPricedTakesTheAggregateInDateOrder(t *testing.T) {
	r, acme, _ := book(t)
	// Typed out of order on purpose.
	for _, date := range []string{"2026-09-01", "2026-05-01", "2026-07-01"} {
		if _, err := r.PutInvoice(Invoice{Date: date, ClientID: acme.ID,
			Lines: []Line{{Kind: LineFee, Amount: Rupees(25_000)}}}); err != nil {
			t.Fatalf("PutInvoice(%s): %v", date, err)
		}
	}
	priced := r.Priced()
	if len(priced) != 3 {
		t.Fatalf("priced %d bills", len(priced))
	}
	if priced[0].Date != "2026-05-01" || priced[2].Date != "2026-09-01" {
		t.Fatalf("priced out of order: %s, %s, %s", priced[0].Date, priced[1].Date, priced[2].Date)
	}
	// ₹25,000, then ₹50,000 cumulative (not past ₹50,000), then ₹75,000 —
	// which crosses, carrying the deduction on the whole ₹75,000.
	if priced[0].TDS.Amount != 0 || priced[1].TDS.Amount != 0 {
		t.Errorf("the first two bills should carry no deduction: %s, %s", priced[0].TDS.Amount, priced[1].TDS.Amount)
	}
	if !priced[2].TDS.CrossesHere || priced[2].TDS.Amount != Rupees(7_500) {
		t.Errorf("the third bill = %s at crossing %v, want ₹7,500", priced[2].TDS.Amount, priced[2].TDS.CrossesHere)
	}
	if priced[2].NetReceivable != Rupees(17_500) {
		t.Errorf("net on the crossing bill = %s, want ₹17,500", priced[2].NetReceivable)
	}
}

func TestExemptClientNeverCrossesIntoGST(t *testing.T) {
	r, _, kamala := book(t)
	if _, err := r.PutInvoice(Invoice{Date: "2026-05-01", ClientID: kamala.ID,
		Lines: []Line{{Kind: LineFee, Amount: Rupees(5_00_000)}}}); err != nil {
		t.Fatalf("PutInvoice: %v", err)
	}
	priced := r.Priced()
	if priced[0].GSTCharged != 0 || priced[0].GSTClientPays != 0 {
		t.Errorf("a ₹5 lakh bill to a private client produced GST: charged %s, client %s",
			priced[0].GSTCharged, priced[0].GSTClientPays)
	}
	if priced[0].TDS.Amount != 0 {
		t.Errorf("a private client does not deduct, got %s", priced[0].TDS.Amount)
	}
}

// The headline feature: TDS deducted but never credited in the 26AS.
func TestReconcileFindsTDSDeductedButNotCredited(t *testing.T) {
	r, acme, _ := book(t)
	inv, err := r.PutInvoice(Invoice{Date: "2026-11-10", ClientID: acme.ID, Matter: "Writ petition",
		Lines: []Line{{Kind: LineFee, Amount: Rupees(2_00_000)}}})
	if err != nil {
		t.Fatalf("PutInvoice: %v", err)
	}
	// The client paid ₹1,80,000 and said it deducted ₹20,000.
	if _, err := r.PutReceipt(Receipt{InvoiceID: inv.ID, ClientID: acme.ID, Date: "2026-11-25",
		Amount: Rupees(1_80_000), TDSWithheld: Rupees(20_000), Mode: "NEFT"}); err != nil {
		t.Fatalf("PutReceipt: %v", err)
	}
	// But only ₹12,000 shows in the 26AS.
	if _, err := r.PutStatementRow(StatementRow{Source: "26AS", FY: "2026-27", Quarter: "Q3",
		DeductorTAN: "BLRA12345B", DeductorName: "Acme Industries Private Limited", Section: "1027",
		AmountPaid: Rupees(2_00_000), TaxDeducted: Rupees(12_000)}); err != nil {
		t.Fatalf("PutStatementRow: %v", err)
	}

	rec := r.Reconcile("2026-27")
	if len(rec.Clients) != 1 {
		t.Fatalf("reconciled %d clients", len(rec.Clients))
	}
	row := rec.Clients[0]
	if row.WithheldTDS != Rupees(20_000) || row.StatementTDS != Rupees(12_000) {
		t.Fatalf("withheld %s, in 26AS %s", row.WithheldTDS, row.StatementTDS)
	}
	if row.MissingCredit != Rupees(8_000) {
		t.Errorf("missing credit = %s, want ₹8,000", row.MissingCredit)
	}
	if row.StatementRows != 1 {
		t.Errorf("the statement line was not matched by TAN: %d rows", row.StatementRows)
	}
	joined := findingText(row.Findings)
	if !strings.Contains(joined, "missing") {
		t.Errorf("the gap is not explained: %s", joined)
	}
	// And the whole-year note should be a hard one.
	var bad bool
	for _, n := range rec.Notes {
		if n.Level == "bad" && strings.Contains(n.Text, "Form 168") {
			bad = true
		}
	}
	if !bad {
		t.Errorf("the year should carry a bad note about the missing credit: %+v", rec.Notes)
	}
	// The reverse-charge GST is the client's, and the note should say so.
	if rec.Totals.GSTClientPays != Rupees(36_000) {
		t.Errorf("the client's own GST = %s, want ₹36,000", rec.Totals.GSTClientPays)
	}
	if !strings.Contains(findingText(rec.Notes), "you owe none of it") {
		t.Errorf("the reverse-charge note is missing: %s", findingText(rec.Notes))
	}
}

func TestReconcileMatchesADeductorByNameWhereNoTANIsRecorded(t *testing.T) {
	r := New()
	r.Practice = practice(IndividualAdvocate)
	client, err := r.PutClient(Client{Name: "Zenith Textiles Ltd", Kind: BusinessEntity, Payer: PayerEntity, AboveThreshold: true})
	if err != nil {
		t.Fatalf("PutClient: %v", err)
	}
	inv, err := r.PutInvoice(Invoice{Date: "2026-11-10", ClientID: client.ID,
		Lines: []Line{{Kind: LineFee, Amount: Rupees(1_00_000)}}})
	if err != nil {
		t.Fatalf("PutInvoice: %v", err)
	}
	if _, err := r.PutReceipt(Receipt{InvoiceID: inv.ID, Date: "2026-11-20",
		Amount: Rupees(90_000), TDSWithheld: Rupees(10_000)}); err != nil {
		t.Fatalf("PutReceipt: %v", err)
	}
	// The 26AS spells it differently, as 26AS always does.
	if _, err := r.PutStatementRow(StatementRow{FY: "2026-27", DeductorName: "ZENITH TEXTILES PRIVATE LIMITED",
		AmountPaid: Rupees(1_00_000), TaxDeducted: Rupees(10_000)}); err != nil {
		t.Fatalf("PutStatementRow: %v", err)
	}
	rec := r.Reconcile("2026-27")
	if len(rec.Unmatched) != 0 {
		t.Fatalf("the line should have matched by name: %+v", rec.Unmatched)
	}
	if rec.Clients[0].MissingCredit != 0 {
		t.Errorf("nothing is missing here, got %s", rec.Clients[0].MissingCredit)
	}
	if !strings.Contains(findingText(rec.Clients[0].Findings), "No TAN is recorded") {
		t.Errorf("it should still ask for the TAN: %s", findingText(rec.Clients[0].Findings))
	}
}

func TestReconcileReportsAStatementLineThatMatchesNobody(t *testing.T) {
	r, _, _ := book(t)
	if _, err := r.PutStatementRow(StatementRow{FY: "2026-27", DeductorTAN: "DELX99999Z",
		DeductorName: "Someone Else Holdings", AmountPaid: Rupees(3_00_000), TaxDeducted: Rupees(30_000)}); err != nil {
		t.Fatalf("PutStatementRow: %v", err)
	}
	rec := r.Reconcile("2026-27")
	if len(rec.Unmatched) != 1 {
		t.Fatalf("unmatched = %d, want 1", len(rec.Unmatched))
	}
	if !strings.Contains(findingText(rec.Notes), "matches no client") {
		t.Errorf("the unmatched line is not called out: %s", findingText(rec.Notes))
	}
}

func TestBillsNoticeAClientThatPaidGross(t *testing.T) {
	r, acme, _ := book(t)
	inv, err := r.PutInvoice(Invoice{Date: "2026-11-10", ClientID: acme.ID,
		Lines: []Line{{Kind: LineFee, Amount: Rupees(2_00_000)}}})
	if err != nil {
		t.Fatalf("PutInvoice: %v", err)
	}
	if _, err := r.PutReceipt(Receipt{InvoiceID: inv.ID, Date: "2026-11-25", Amount: Rupees(2_00_000)}); err != nil {
		t.Fatalf("PutReceipt: %v", err)
	}
	bills := r.Bills()
	if len(bills) != 1 {
		t.Fatalf("%d bills", len(bills))
	}
	if !bills[0].PaidGross {
		t.Fatal("a bill paid in full with no deduction should be flagged")
	}
	if !strings.Contains(findingText(bills[0].Diagnosis), "advance tax") {
		t.Errorf("the consequence is not explained: %s", findingText(bills[0].Diagnosis))
	}
	if !strings.Contains(findingText(bills[0].Diagnosis), "reverse charge") {
		t.Errorf("the client's own GST liability should be restated on the bill: %s", findingText(bills[0].Diagnosis))
	}
}

func TestBillsShowWhatIsStillOutstanding(t *testing.T) {
	r, acme, _ := book(t)
	inv, _ := r.PutInvoice(Invoice{Date: "2026-11-10", ClientID: acme.ID,
		Lines: []Line{{Kind: LineFee, Amount: Rupees(2_00_000)}}})
	if _, err := r.PutReceipt(Receipt{InvoiceID: inv.ID, Date: "2026-11-25",
		Amount: Rupees(1_00_000), TDSWithheld: Rupees(20_000)}); err != nil {
		t.Fatalf("PutReceipt: %v", err)
	}
	bills := r.Bills()
	if bills[0].Balance != Rupees(80_000) {
		t.Errorf("balance = %s, want ₹80,000 (₹2,00,000 less ₹20,000 deducted less ₹1,00,000 paid)", bills[0].Balance)
	}
	if bills[0].Settled {
		t.Error("a part-paid bill is not settled")
	}
}

func TestReceiptValidation(t *testing.T) {
	r, acme, _ := book(t)
	cases := map[string]Receipt{
		"no client":    {Date: "2026-11-01", Amount: Rupees(100)},
		"bad date":     {ClientID: acme.ID, Date: "01-11-2026", Amount: Rupees(100)},
		"nothing":      {ClientID: acme.ID, Date: "2026-11-01"},
		"negative":     {ClientID: acme.ID, Date: "2026-11-01", Amount: -1},
		"unknown bill": {InvoiceID: "nope", Date: "2026-11-01", Amount: Rupees(100)},
		"absurd":       {ClientID: acme.ID, Date: "2026-11-01", Amount: MaxEntry + 1},
	}
	for name, rec := range cases {
		if _, err := r.PutReceipt(rec); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	// A receipt against a bill takes the bill's client, whatever was typed.
	inv, _ := r.PutInvoice(Invoice{Date: "2026-11-10", ClientID: acme.ID,
		Lines: []Line{{Kind: LineFee, Amount: Rupees(1_000)}}})
	saved, err := r.PutReceipt(Receipt{InvoiceID: inv.ID, ClientID: "someone-else",
		Date: "2026-11-11", Amount: Rupees(900), TDSWithheld: Rupees(100)})
	if err != nil {
		t.Fatalf("PutReceipt: %v", err)
	}
	if saved.ClientID != acme.ID {
		t.Errorf("the receipt kept the wrong client: %q", saved.ClientID)
	}
}

func TestStatementValidation(t *testing.T) {
	r, _, _ := book(t)
	cases := map[string]StatementRow{
		"bad fy":        {FY: "2026", DeductorTAN: "BLRA12345B", TaxDeducted: Rupees(10)},
		"impossible fy": {FY: "2026-29", DeductorTAN: "BLRA12345B", TaxDeducted: Rupees(10)},
		"bad quarter":   {FY: "2026-27", Quarter: "Q5", DeductorTAN: "BLRA12345B"},
		"bad tan":       {FY: "2026-27", DeductorTAN: "BLRA1234B"},
		"anonymous":     {FY: "2026-27", TaxDeducted: Rupees(10)},
		"tax over paid": {FY: "2026-27", DeductorTAN: "BLRA12345B", AmountPaid: Rupees(100), TaxDeducted: Rupees(200)},
		"negative":      {FY: "2026-27", DeductorTAN: "BLRA12345B", TaxDeducted: -1},
	}
	for name, row := range cases {
		if _, err := r.PutStatementRow(row); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	good, err := r.PutStatementRow(StatementRow{FY: "2026-27", DeductorTAN: "blra12345b",
		DeductorName: "Acme", AmountPaid: Rupees(1_000), TaxDeducted: Rupees(100)})
	if err != nil {
		t.Fatalf("a good line was refused: %v", err)
	}
	if good.Source != "26AS" || good.DeductorTAN != "BLRA12345B" {
		t.Errorf("the line was not normalised: %+v", good)
	}
}

func TestRemoveRefusesWhileThingsPointAtTheClient(t *testing.T) {
	r, acme, _ := book(t)
	inv, _ := r.PutInvoice(Invoice{Date: "2026-11-10", ClientID: acme.ID,
		Lines: []Line{{Kind: LineFee, Amount: Rupees(1_000)}}})
	if err := r.RemoveClient(acme.ID); err == nil {
		t.Error("a client with bills was deleted")
	}
	// Deleting a bill keeps the money that arrived, unlinked.
	if _, err := r.PutReceipt(Receipt{InvoiceID: inv.ID, Date: "2026-11-12", Amount: Rupees(900)}); err != nil {
		t.Fatalf("PutReceipt: %v", err)
	}
	if err := r.RemoveInvoice(inv.ID); err != nil {
		t.Fatalf("RemoveInvoice: %v", err)
	}
	if len(r.Receipts) != 1 || r.Receipts[0].InvoiceID != "" {
		t.Errorf("the receipt should survive with no bill: %+v", r.Receipts)
	}
	if err := r.RemoveClient(acme.ID); err == nil {
		t.Error("a client with receipts was deleted")
	}
	if err := r.RemoveReceipt(r.Receipts[0].ID); err != nil {
		t.Fatalf("RemoveReceipt: %v", err)
	}
	if err := r.RemoveClient(acme.ID); err != nil {
		t.Fatalf("RemoveClient: %v", err)
	}
	for _, err := range []error{r.RemoveClient("nope"), r.RemoveInvoice("nope"), r.RemoveReceipt("nope"), r.RemoveStatementRow("nope")} {
		if err == nil {
			t.Error("deleting something that is not there should fail")
		}
	}
}

func TestSimplifyNameIgnoresTheWordsThatCarryNoIdentity(t *testing.T) {
	cases := map[string]string{
		"Acme Industries Private Limited": "acme industries",
		"ACME INDUSTRIES PVT LTD":         "acme industries",
		"Acme Industries":                 "acme industries",
		"Zenith Textiles Ltd":             "zenith textiles",
		"Mehta & Mehta LLP":               "mehta and mehta",
		"The India Co":                    "",
	}
	for raw, want := range cases {
		if got := simplifyName(raw); got != want {
			t.Errorf("simplifyName(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestNormaliseRepairsAFileWithMissingIDs(t *testing.T) {
	r := &Register{
		Clients:  []Client{{Name: "Acme", Kind: BusinessEntity}},
		Invoices: []Invoice{{Date: "2026-11-10", Lines: []Line{{Amount: Rupees(100)}}}},
		Receipts: []Receipt{{Date: "2026-11-11", Amount: Rupees(90)}},
	}
	r.Normalise()
	if r.Clients[0].ID == "" || r.Invoices[0].ID == "" || r.Receipts[0].ID == "" {
		t.Error("Normalise did not give every row an id")
	}
	if r.Statement == nil || r.Params.GSTRateBps == 0 {
		t.Errorf("Normalise did not fill the blanks: %+v", r.Params)
	}
	if r.Invoices[0].Lines[0].Kind != LineFee {
		t.Error("a line with no type should become a fee line")
	}
}

func TestFinancialYearsAndPriorFees(t *testing.T) {
	r, acme, _ := book(t)
	for _, date := range []string{"2026-05-01", "2026-07-01", "2027-05-01"} {
		if _, err := r.PutInvoice(Invoice{Date: date, ClientID: acme.ID,
			Lines: []Line{{Kind: LineFee, Amount: Rupees(60_000)}}}); err != nil {
			t.Fatalf("PutInvoice(%s): %v", date, err)
		}
	}
	years := r.FinancialYears()
	if len(years) != 2 || years[0] != "2027-28" || years[1] != "2026-27" {
		t.Errorf("years = %v, want 2027-28 then 2026-27", years)
	}
	// Prior fees for a bill dated after both 2026-27 bills.
	if got := r.PriorFees(acme.ID, "2026-09-01"); got != Rupees(1_20_000) {
		t.Errorf("PriorFees = %s, want ₹1,20,000", got)
	}
	// A different year starts again.
	if got := r.PriorFees(acme.ID, "2027-06-01"); got != Rupees(60_000) {
		t.Errorf("PriorFees in the next year = %s, want ₹60,000", got)
	}
	if got := r.PriorFees(acme.ID, "not-a-date"); got != 0 {
		t.Errorf("PriorFees on a bad date = %s, want 0", got)
	}
}

func TestReplaceStatementSwapsTheWholeDownload(t *testing.T) {
	r, _, _ := book(t)
	if _, err := r.PutStatementRow(StatementRow{FY: "2026-27", DeductorTAN: "BLRA12345B", TaxDeducted: Rupees(100)}); err != nil {
		t.Fatalf("PutStatementRow: %v", err)
	}
	if err := r.ReplaceStatement([]StatementRow{
		{FY: "2026-27", DeductorTAN: "BLRA12345B", TaxDeducted: Rupees(500)},
		{FY: "2026-27", DeductorTAN: "DELX99999Z", TaxDeducted: Rupees(700)},
	}); err != nil {
		t.Fatalf("ReplaceStatement: %v", err)
	}
	if len(r.Statement) != 2 {
		t.Fatalf("%d lines after replacing", len(r.Statement))
	}
	if r.Statement[0].ID == "" {
		t.Error("a replaced line has no id")
	}
	// A bad line fails the whole replacement rather than half-applying it.
	before := len(r.Statement)
	if err := r.ReplaceStatement([]StatementRow{{FY: "nope", TaxDeducted: Rupees(1)}}); err == nil {
		t.Error("a bad line was accepted")
	}
	if len(r.Statement) != before {
		t.Error("a failed replacement changed the statement")
	}
}
