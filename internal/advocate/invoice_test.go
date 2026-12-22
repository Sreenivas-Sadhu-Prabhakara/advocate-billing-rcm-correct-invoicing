package advocate

import (
	"strings"
	"testing"
)

func feeBill(date string, fees Paise) Invoice {
	return Invoice{
		ID: "i1", Number: "SR/2026-27/001", Date: date, ClientID: "c1", Matter: "Writ petition",
		Lines: []Line{{Kind: LineFee, Description: "Drafting and appearance", Amount: fees}},
	}
}

// The central arithmetic: under reverse charge the bill carries no GST, the
// client's own liability is shown separately, and the net is the fee less TDS.
func TestReverseChargeBillChargesNoGST(t *testing.T) {
	p := DefaultParams()
	c := ComputeInvoice(practice(IndividualAdvocate), bigBusiness(), p, feeBill("2026-11-10", Rupees(1_00_000)), 0)

	if c.Treatment.Charge != RCM {
		t.Fatalf("charge = %q", c.Treatment.Charge)
	}
	if c.GSTCharged != 0 || c.CGSTCharged != 0 || c.SGSTCharged != 0 {
		t.Errorf("GST of %s was put on a reverse-charge bill", c.GSTCharged)
	}
	if c.GSTClientPays != Rupees(18_000) {
		t.Errorf("the client's own liability = %s, want ₹18,000", c.GSTClientPays)
	}
	if c.InvoiceTotal != Rupees(1_00_000) {
		t.Errorf("invoice total = %s, want ₹1,00,000 — the GST is not part of the bill", c.InvoiceTotal)
	}
	if c.TDS.Amount != Rupees(10_000) {
		t.Errorf("TDS = %s, want ₹10,000 at 10%%", c.TDS.Amount)
	}
	if c.NetReceivable != Rupees(90_000) {
		t.Errorf("net receivable = %s, want ₹90,000", c.NetReceivable)
	}
	if c.FY != "2026-27" || c.Quarter != "Q3" {
		t.Errorf("fy/quarter = %q/%q, want 2026-27/Q3", c.FY, c.Quarter)
	}
}

func TestExemptBillChargesNothingAndTheClientOwesNothing(t *testing.T) {
	client := Client{ID: "c2", Name: "Mrs Kamala", Kind: PrivatePerson}
	c := ComputeInvoice(practice(IndividualAdvocate), client, DefaultParams(), feeBill("2026-07-01", Rupees(40_000)), 0)
	if c.GSTCharged != 0 {
		t.Errorf("GST charged on an exempt bill: %s", c.GSTCharged)
	}
	if c.GSTClientPays != 0 {
		t.Errorf("an exempt bill left the client with %s to pay", c.GSTClientPays)
	}
	if c.TDS.Applies {
		t.Error("a private client is not required to deduct")
	}
	if c.NetReceivable != Rupees(40_000) {
		t.Errorf("net receivable = %s, want the whole fee", c.NetReceivable)
	}
}

func TestForwardChargeBillCarriesTheGSTAndTDSIgnoresIt(t *testing.T) {
	p := DefaultParams()
	p.ForeignClient = OptionForward
	reg := practice(IndividualAdvocate)
	reg.GSTIN = "29ABCPR1234K1ZJ"
	client := Client{ID: "c5", Name: "Overseas Co", Kind: ForeignClient, PAN: "AACCO1234D", DeductsTDS: true}

	c := ComputeInvoice(reg, client, p, feeBill("2026-11-10", Rupees(1_00_000)), 0)
	if c.GSTCharged != Rupees(18_000) {
		t.Fatalf("GST charged = %s, want ₹18,000", c.GSTCharged)
	}
	if c.CGSTCharged+c.SGSTCharged != c.GSTCharged {
		t.Errorf("CGST %s + SGST %s != %s", c.CGSTCharged, c.SGSTCharged, c.GSTCharged)
	}
	if c.InvoiceTotal != Rupees(1_18_000) {
		t.Errorf("invoice total = %s, want ₹1,18,000", c.InvoiceTotal)
	}
	// The deduction is on the fee, not on the GST.
	if c.TDS.Base != Rupees(1_00_000) {
		t.Errorf("TDS base = %s, want the fee without the GST", c.TDS.Base)
	}
	if c.TDS.Amount != Rupees(10_000) {
		t.Errorf("TDS = %s", c.TDS.Amount)
	}
	if c.NetReceivable != Rupees(1_08_000) {
		t.Errorf("net receivable = %s, want ₹1,08,000", c.NetReceivable)
	}
}

func TestDisbursementsAreOutsideTheSupplyAndOutsideTheDeduction(t *testing.T) {
	p := DefaultParams()
	inv := feeBill("2026-11-10", Rupees(1_00_000))
	inv.Lines = append(inv.Lines, Line{Kind: LineDisbursement, Description: "Court fee", Amount: Rupees(5_000)})

	c := ComputeInvoice(practice(IndividualAdvocate), bigBusiness(), p, inv, 0)
	if c.Taxable != Rupees(1_00_000) {
		t.Errorf("taxable = %s: a pure-agent recovery is not part of the value of supply", c.Taxable)
	}
	if c.GSTClientPays != Rupees(18_000) {
		t.Errorf("the client's GST = %s, should not be charged on the court fee", c.GSTClientPays)
	}
	if c.InvoiceTotal != Rupees(1_05_000) {
		t.Errorf("invoice total = %s, want ₹1,05,000", c.InvoiceTotal)
	}
	if c.TDS.Amount != Rupees(10_000) {
		t.Errorf("TDS = %s, should be on the fee only", c.TDS.Amount)
	}
	if c.NetReceivable != Rupees(95_000) {
		t.Errorf("net receivable = %s, want ₹95,000", c.NetReceivable)
	}

	// A client that deducts on the gross anyway.
	p.TDSOnDisbursements = true
	c = ComputeInvoice(practice(IndividualAdvocate), bigBusiness(), p, inv, 0)
	if c.TDS.Amount != Rupees(10_500) {
		t.Errorf("with gross deduction turned on, TDS = %s, want ₹10,500", c.TDS.Amount)
	}
}

// The threshold is on the year's aggregate, so the bill that crosses it
// carries the deduction on everything credited so far.
func TestTDSThresholdIsOnTheYearsAggregate(t *testing.T) {
	p := DefaultParams() // ₹50,000
	client := bigBusiness()

	below := ComputeInvoice(practice(IndividualAdvocate), client, p, feeBill("2026-05-01", Rupees(20_000)), 0)
	if below.TDS.Applies || below.TDS.Amount != 0 {
		t.Fatalf("₹20,000 is below the limit but TDS of %s was expected", below.TDS.Amount)
	}
	if !strings.Contains(below.TDS.Reason, "not above") {
		t.Errorf("reason = %q", below.TDS.Reason)
	}

	// Exactly at the limit: still nothing.
	at := ComputeInvoice(practice(IndividualAdvocate), client, p, feeBill("2026-06-01", Rupees(30_000)), Rupees(20_000))
	if at.TDS.Applies {
		t.Errorf("at exactly ₹50,000 the section does not bite yet, got %s", at.TDS.Amount)
	}

	// The bill that crosses: deduction on the whole ₹60,000, not on ₹10,000.
	crossing := ComputeInvoice(practice(IndividualAdvocate), client, p, feeBill("2026-07-01", Rupees(10_000)), Rupees(50_000))
	if !crossing.TDS.Applies || !crossing.TDS.CrossesHere {
		t.Fatalf("the crossing bill was not treated as crossing: %+v", crossing.TDS)
	}
	if crossing.TDS.Base != Rupees(60_000) {
		t.Errorf("base = %s, want the whole ₹60,000 aggregate", crossing.TDS.Base)
	}
	if crossing.TDS.Amount != Rupees(6_000) {
		t.Errorf("TDS = %s, want ₹6,000", crossing.TDS.Amount)
	}
	// The whole deduction comes out of this one bill, which is why it matters.
	if crossing.NetReceivable != Rupees(4_000) {
		t.Errorf("net receivable = %s, want ₹4,000", crossing.NetReceivable)
	}

	// The next bill: deduction on itself only.
	after := ComputeInvoice(practice(IndividualAdvocate), client, p, feeBill("2026-08-01", Rupees(25_000)), Rupees(60_000))
	if after.TDS.CrossesHere {
		t.Error("the threshold was already crossed")
	}
	if after.TDS.Base != Rupees(25_000) || after.TDS.Amount != Rupees(2_500) {
		t.Errorf("base %s, TDS %s; want ₹25,000 and ₹2,500", after.TDS.Base, after.TDS.Amount)
	}
}

// The no-PAN rate turns on the advocate's PAN, never on the client's.
func TestNoPANGoesByTheAdvocatesPANAndTheClientRateIsHonoured(t *testing.T) {
	p := DefaultParams()
	client := bigBusiness()
	client.PAN = ""
	bill := feeBill("2026-11-10", Rupees(1_00_000))
	c := ComputeInvoice(practice(IndividualAdvocate), client, p, bill, 0)
	if text := SummariseBasis(c.TDS.Basis) + strings.Join(c.TDS.Warnings, " "); strings.Contains(text, "397(2)") || strings.Contains(text, "PAN") {
		t.Errorf("a blank client PAN has nothing to do with the rate: %s", text)
	}

	mine := practice(IndividualAdvocate)
	mine.PAN = ""
	c = ComputeInvoice(mine, bigBusiness(), p, bill, 0)
	if c.TDS.Amount != Rupees(10_000) || c.TDS.NoPANAmount != Rupees(20_000) {
		t.Errorf("expected %s, without the PAN %s; want ₹10,000 and ₹20,000", c.TDS.Amount, c.TDS.NoPANAmount)
	}
	if text := strings.Join(c.Warnings, " "); !strings.Contains(text, "₹20,000.00 at 20%") || !strings.Contains(text, "₹80,000.00") {
		t.Errorf("the bill does not say what arrives without the PAN: %s", text)
	}
	if !strings.Contains(SummariseBasis(c.TDS.Basis), "397(2)") {
		t.Errorf("section 397(2) is not cited: %s", SummariseBasis(c.TDS.Basis))
	}
	c = ComputeInvoice(mine, bigBusiness(), p, feeBill("2026-03-31", Rupees(1_00_000)), 0)
	if !strings.Contains(SummariseBasis(c.TDS.Basis), "206AA") {
		t.Errorf("section 206AA is not cited for a bill under the old Act: %s", SummariseBasis(c.TDS.Basis))
	}

	// A 20% deduction on a past bill is recognised for what it is.
	v := CheckBill(practice(IndividualAdvocate), bigBusiness(), p, CheckInput{
		Date: "2026-11-10", Fees: Rupees(1_00_000), TDSShown: Rupees(20_000), Received: Rupees(80_000)})
	if !strings.Contains(findingText(v.Findings), "does not have your PAN") {
		t.Errorf("a no-PAN deduction is not recognised: %s", findingText(v.Findings))
	}

	// A lower-deduction certificate.
	client = bigBusiness()
	client.TDSRateBps = 200
	c = ComputeInvoice(practice(IndividualAdvocate), client, p, bill, 0)
	if c.TDS.RateBps != 200 || c.TDS.Amount != Rupees(2_000) {
		t.Errorf("the client's own rate was not used: %s at %s", c.TDS.Amount, pct(c.TDS.RateBps))
	}
}

func TestTDSIsRoundedToTheRupeeByDefault(t *testing.T) {
	p := DefaultParams()
	// 10% of ₹1,00,005.55 is ₹10,000.555, which rounds to ₹10,001.
	c := ComputeInvoice(practice(IndividualAdvocate), bigBusiness(), p, feeBill("2026-11-10", Rupees(1_00_005)+55), 0)
	if c.TDS.Amount != Rupees(10_001) {
		t.Errorf("TDS = %s, want ₹10,001 rounded to the rupee", c.TDS.Amount)
	}
	p.RoundTDSToRupee = false
	c = ComputeInvoice(practice(IndividualAdvocate), bigBusiness(), p, feeBill("2026-11-10", Rupees(1_00_005)+55), 0)
	if c.TDS.Amount != Rupees(10_000)+56 {
		t.Errorf("unrounded TDS = %s, want ₹10,000.56", c.TDS.Amount)
	}
}

func TestOverrideChangesTheChargeAndSaysSo(t *testing.T) {
	inv := feeBill("2026-11-10", Rupees(1_00_000))
	inv.ChargeOverride = Exempt
	c := ComputeInvoice(practice(IndividualAdvocate), bigBusiness(), DefaultParams(), inv, 0)
	if c.Treatment.Charge != Exempt {
		t.Fatalf("charge = %q, want the override", c.Treatment.Charge)
	}
	if !c.Overridden {
		t.Error("the override was not flagged")
	}
	if c.GSTClientPays != 0 {
		t.Errorf("an exempt override left %s for the client to pay", c.GSTClientPays)
	}
	if !strings.Contains(strings.Join(c.Treatment.Warnings, " "), "set by hand") {
		t.Errorf("the override is not explained: %v", c.Treatment.Warnings)
	}
}

func TestInvoiceValidation(t *testing.T) {
	good := feeBill("2026-11-10", Rupees(1_000))
	if err := good.Validate(); err != nil {
		t.Fatalf("a plain bill does not validate: %v", err)
	}
	cases := map[string]Invoice{
		"no client":  {Date: "2026-11-10", Lines: good.Lines},
		"bad date":   {ClientID: "c1", Date: "10/11/2026", Lines: good.Lines},
		"no lines":   {ClientID: "c1", Date: "2026-11-10", Lines: []Line{}},
		"zero total": {ClientID: "c1", Date: "2026-11-10", Lines: []Line{{Kind: LineFee}}},
		"negative":   {ClientID: "c1", Date: "2026-11-10", Lines: []Line{{Kind: LineFee, Amount: -1}}},
		"absurd":     {ClientID: "c1", Date: "2026-11-10", Lines: []Line{{Kind: LineFee, Amount: MaxEntry + 1}}},
		"bad line kind": {ClientID: "c1", Date: "2026-11-10",
			Lines: []Line{{Kind: LineKind("profit"), Amount: Rupees(10)}}},
		"impossible date": {ClientID: "c1", Date: "2026-02-30", Lines: good.Lines},
	}
	for name, inv := range cases {
		if err := inv.Validate(); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestFinancialYearAndQuarter(t *testing.T) {
	cases := []struct{ date, fy, quarter string }{
		{"2026-04-01", "2026-27", "Q1"},
		{"2026-06-30", "2026-27", "Q1"},
		{"2026-07-01", "2026-27", "Q2"},
		{"2026-10-01", "2026-27", "Q3"},
		{"2026-12-31", "2026-27", "Q3"},
		{"2027-01-01", "2026-27", "Q4"},
		{"2027-03-31", "2026-27", "Q4"},
		{"2027-04-01", "2027-28", "Q1"},
		{"2099-12-01", "2099-00", "Q3"},
	}
	for _, c := range cases {
		fy, err := FinancialYear(c.date)
		if err != nil {
			t.Errorf("FinancialYear(%s): %v", c.date, err)
			continue
		}
		if fy != c.fy {
			t.Errorf("FinancialYear(%s) = %q, want %q", c.date, fy, c.fy)
		}
		q, _ := Quarter(c.date)
		if q != c.quarter {
			t.Errorf("Quarter(%s) = %q, want %q", c.date, q, c.quarter)
		}
	}
}

// The audit of last year's billing: the error that matters most is GST
// charged on a bill that was under reverse charge.
func TestCheckBillCatchesGSTChargedUnderReverseCharge(t *testing.T) {
	v := CheckBill(practice(IndividualAdvocate), bigBusiness(), DefaultParams(), CheckInput{
		Date: "2026-11-10", Fees: Rupees(1_00_000), GSTShown: Rupees(18_000),
		TDSShown: Rupees(10_000), Received: Rupees(1_08_000),
	})
	if v.OK {
		t.Fatal("GST charged on a reverse-charge bill should not be reported as fine")
	}
	var bad *Finding
	for i := range v.Findings {
		if v.Findings[i].Level == "bad" {
			bad = &v.Findings[i]
			break
		}
	}
	if bad == nil {
		t.Fatal("no bad finding was raised")
	}
	if !strings.Contains(bad.Text, "reverse charge") {
		t.Errorf("the finding does not explain the error: %q", bad.Text)
	}
	if !strings.Contains(bad.Rule, "13/2017") {
		t.Errorf("the finding does not cite the notification: %q", bad.Rule)
	}
}

func TestCheckBillApprovesACorrectReverseChargeBill(t *testing.T) {
	v := CheckBill(practice(IndividualAdvocate), bigBusiness(), DefaultParams(), CheckInput{
		Date: "2026-11-10", Fees: Rupees(1_00_000), GSTShown: 0,
		TDSShown: Rupees(10_000), Received: Rupees(90_000),
	})
	if !v.OK {
		t.Fatalf("a correct bill was marked wrong: %+v", v.Findings)
	}
	if v.ExpectedTDS != Rupees(10_000) || v.ExpectedNet != Rupees(90_000) {
		t.Errorf("expected TDS %s, net %s", v.ExpectedTDS, v.ExpectedNet)
	}
}

func TestCheckBillNoticesMoneyPaidGross(t *testing.T) {
	v := CheckBill(practice(IndividualAdvocate), bigBusiness(), DefaultParams(), CheckInput{
		Date: "2026-11-10", Fees: Rupees(1_00_000), TDSShown: 0, Received: Rupees(1_00_000),
	})
	joined := findingText(v.Findings)
	if !strings.Contains(joined, "advance tax") {
		t.Errorf("paying gross should warn about advance tax: %s", joined)
	}
}

func TestCheckBillCatchesGSTOnAnExemptBill(t *testing.T) {
	client := Client{ID: "c2", Name: "Mrs Kamala", Kind: PrivatePerson}
	v := CheckBill(practice(IndividualAdvocate), client, DefaultParams(), CheckInput{
		Date: "2026-11-10", Fees: Rupees(50_000), GSTShown: Rupees(9_000),
	})
	if v.OK {
		t.Fatal("GST on an exempt bill should not pass")
	}
	if !strings.Contains(findingText(v.Findings), "refund") {
		t.Errorf("the finding should say to refund it: %s", findingText(v.Findings))
	}
}

func findingText(findings []Finding) string {
	parts := make([]string, 0, len(findings))
	for _, f := range findings {
		parts = append(parts, f.Text)
	}
	return strings.Join(parts, " | ")
}
