package advocate

import (
	"strings"
	"testing"
)

func practice(standing Standing) Practice {
	return Practice{Name: "S. Rao", Standing: standing, PAN: "ABCPR1234K", InvoicePrefix: "SR"}
}

func bigBusiness() Client {
	return Client{
		ID: "c1", Name: "Acme Industries Private Limited", Kind: BusinessEntity,
		PrevFYTurnover: Rupees(5_00_00_000), PAN: "AACCA1234C", TAN: "BLRA12345B",
		GSTIN: "", Payer: PayerEntity, DeductsTDS: true,
	}
}

// The direction of the charge is the whole point of the tool, so it gets the
// first and longest test: a business client above the threshold pays the GST
// itself, and the advocate's bill must show none.
func TestBusinessClientAboveThresholdIsReverseCharge(t *testing.T) {
	for _, standing := range []Standing{IndividualAdvocate, SeniorAdvocate, FirmOfAdvocates} {
		tr := Determine(practice(standing), bigBusiness(), DefaultParams())
		if tr.Charge != RCM {
			t.Fatalf("%s to a large business entity: charge = %q, want rcm", standing, tr.Charge)
		}
		if tr.AdvocateChargesGST {
			t.Errorf("%s: the advocate was told to charge GST on a reverse-charge supply", standing)
		}
		if !tr.Settled {
			t.Errorf("%s: the plain reverse-charge case should not be marked unsettled", standing)
		}
		if !strings.Contains(strings.ToLower(tr.WhoPays), "client") {
			t.Errorf("%s: whoPays = %q, should name the client", standing, tr.WhoPays)
		}
		if !strings.Contains(tr.InvoiceDeclaration, "reverse charge") {
			t.Errorf("%s: the invoice declaration does not mention reverse charge: %q", standing, tr.InvoiceDeclaration)
		}
		if SummariseBasis(tr.Basis) == "" {
			t.Errorf("%s: no rule was cited", standing)
		}
		if !strings.Contains(SummariseBasis(tr.Basis), "13/2017") {
			t.Errorf("%s: the reverse-charge notification is not cited: %s", standing, SummariseBasis(tr.Basis))
		}
	}
}

func TestPrivateClientIsExemptNotReverseCharge(t *testing.T) {
	client := Client{ID: "c2", Name: "Mrs Kamala", Kind: PrivatePerson, PAN: "ABCPK1234L"}
	tr := Determine(practice(IndividualAdvocate), client, DefaultParams())
	if tr.Charge != Exempt {
		t.Fatalf("charge = %q, want exempt", tr.Charge)
	}
	if tr.AdvocateChargesGST {
		t.Error("GST was charged on an exempt supply")
	}
	if !tr.Settled {
		t.Error("a private client is a settled case")
	}
	if !strings.Contains(SummariseBasis(tr.Basis), "12/2017") {
		t.Errorf("the exemption notification is not cited: %s", SummariseBasis(tr.Basis))
	}
	// The tool should say explicitly that the client has nothing to pay
	// either, because a client told "reverse charge" often pays anyway.
	if !strings.Contains(strings.ToLower(strings.Join(basisTexts(tr.Basis), " ")), "business entity") {
		t.Error("the reason does not explain that reverse charge needs a business entity")
	}
}

func basisTexts(basis []Basis) []string {
	out := make([]string, 0, len(basis))
	for _, b := range basis {
		out = append(out, b.Text)
	}
	return out
}

func TestSmallBusinessClientIsExempt(t *testing.T) {
	p := DefaultParams()
	client := bigBusiness()
	client.PrevFYTurnover = Rupees(12_00_000) // below ₹20 lakh
	tr := Determine(practice(IndividualAdvocate), client, p)
	if tr.Charge != Exempt {
		t.Fatalf("charge = %q, want exempt for a small business entity", tr.Charge)
	}
	if !tr.Settled {
		t.Error("a business entity below the threshold is a settled case")
	}

	// Exactly at the threshold is still "up to", so still exempt.
	client.PrevFYTurnover = p.SmallBusinessThreshold
	if got := Determine(practice(IndividualAdvocate), client, p); got.Charge != Exempt {
		t.Errorf("turnover exactly at the threshold gave %q, want exempt", got.Charge)
	}

	// One paisa over, and the charge moves to the client.
	client.PrevFYTurnover = p.SmallBusinessThreshold + 1
	if got := Determine(practice(IndividualAdvocate), client, p); got.Charge != RCM {
		t.Errorf("turnover a paisa over the threshold gave %q, want rcm", got.Charge)
	}
}

func TestBusinessClientWithNoTurnoverFigureIsWarnedAbout(t *testing.T) {
	client := bigBusiness()
	client.PrevFYTurnover = 0
	tr := Determine(practice(IndividualAdvocate), client, DefaultParams())
	if tr.Charge != Exempt {
		t.Fatalf("charge = %q", tr.Charge)
	}
	if len(tr.Warnings) == 0 {
		t.Fatal("treating an unknown turnover as small deserves a warning")
	}
	if !strings.Contains(strings.Join(tr.Warnings, " "), "turnover") {
		t.Errorf("the warning does not ask for the turnover: %v", tr.Warnings)
	}
}

func TestAboveThresholdFlagIsEnoughWithoutAFigure(t *testing.T) {
	client := bigBusiness()
	client.PrevFYTurnover = 0
	client.AboveThreshold = true
	if got := Determine(practice(IndividualAdvocate), client, DefaultParams()); got.Charge != RCM {
		t.Errorf("charge = %q, want rcm when the client has confirmed it is above", got.Charge)
	}
}

func TestLegalServiceToAnotherAdvocateIsExempt(t *testing.T) {
	client := Client{ID: "c3", Name: "Mehta & Mehta", Kind: AdvocateClient, TAN: "MUMM54321C", DeductsTDS: true}
	tr := Determine(practice(FirmOfAdvocates), client, DefaultParams())
	if tr.Charge != Exempt {
		t.Fatalf("firm of advocates to an advocate: charge = %q, want exempt", tr.Charge)
	}
	if !tr.Settled {
		t.Error("this limb of the exemption is settled for a non-senior supplier")
	}
}

func TestSeniorAdvocateToAnAdvocateIsLeftToTheAdvocate(t *testing.T) {
	client := Client{ID: "c3", Name: "Mehta & Mehta", Kind: AdvocateClient}
	p := DefaultParams()

	tr := Determine(practice(SeniorAdvocate), client, p)
	if tr.Settled {
		t.Error("a senior advocate briefed by an advocate is not a settled case")
	}
	if tr.Charge != Unsettled {
		t.Errorf("with the setting left on ask, charge = %q, want unsettled", tr.Charge)
	}
	if len(tr.Warnings) == 0 {
		t.Error("an unsettled case must warn")
	}

	p.SeniorToAdvocate = OptionRCM
	tr = Determine(practice(SeniorAdvocate), client, p)
	if tr.Charge != RCM {
		t.Errorf("setting rcm gave %q", tr.Charge)
	}
	if tr.AdvocateChargesGST {
		t.Error("reverse charge still means the senior advocate charges no GST")
	}
	if tr.Settled {
		t.Error("following the advocate's own setting does not make the rule settled")
	}

	p.SeniorToAdvocate = OptionExempt
	if got := Determine(practice(SeniorAdvocate), client, p); got.Charge != Exempt {
		t.Errorf("setting exempt gave %q", got.Charge)
	}
}

func TestGovernmentAndForeignClientsAreNeverGuessedAt(t *testing.T) {
	p := DefaultParams()
	for _, kind := range []ClientKind{GovernmentBody, ForeignClient} {
		client := Client{ID: "c4", Name: "A body", Kind: kind}
		tr := Determine(practice(IndividualAdvocate), client, p)
		if tr.Settled {
			t.Errorf("%s: marked settled", kind)
		}
		if tr.Charge != Unsettled {
			t.Errorf("%s: charge = %q, want unsettled while the setting is ask", kind, tr.Charge)
		}
		if !strings.Contains(strings.Join(tr.Warnings, " "), "adviser") {
			t.Errorf("%s: the warning should send them to their adviser: %v", kind, tr.Warnings)
		}
		// And nothing invented: no serial number is quoted for the
		// government entry.
		for _, b := range tr.Basis {
			if strings.Contains(b.Rule, "Sl. No.") && kind == GovernmentBody {
				t.Errorf("a serial number was quoted for the government entry: %q", b.Rule)
			}
		}
	}
}

func TestForwardChargeWithoutARegistrationIsRefusedInWords(t *testing.T) {
	p := DefaultParams()
	p.ForeignClient = OptionForward
	client := Client{ID: "c5", Name: "Overseas Co", Kind: ForeignClient}
	tr := Determine(practice(IndividualAdvocate), client, p)
	if !tr.AdvocateChargesGST {
		t.Fatal("forward charge means the advocate charges the GST")
	}
	if !strings.Contains(strings.Join(tr.Warnings, " "), "GSTIN") {
		t.Errorf("charging GST without a GSTIN should be called out: %v", tr.Warnings)
	}
}

func TestDocumentFollowsTheCharge(t *testing.T) {
	p := DefaultParams()

	// Unregistered advocate, registered business client: the client raises its
	// own invoice under s. 31(3)(f).
	client := bigBusiness()
	client.GSTIN = "29AACCA1234C1ZA"
	tr := Determine(practice(IndividualAdvocate), client, p)
	if !tr.SelfInvoice {
		t.Error("a registered client paying under reverse charge on an unregistered advocate's bill issues its own invoice")
	}
	if !strings.Contains(strings.Join(basisTexts(tr.Basis), " "), "issues an invoice itself") {
		t.Errorf("s. 31(3)(f) is not explained: %v", basisTexts(tr.Basis))
	}

	// A registered advocate issues a tax invoice marked reverse charge.
	reg := practice(IndividualAdvocate)
	reg.GSTIN = "29ABCPR1234K1ZJ"
	tr = Determine(reg, bigBusiness(), p)
	if tr.Document != "tax invoice" {
		t.Errorf("document = %q, want a tax invoice", tr.Document)
	}
	if tr.SelfInvoice {
		t.Error("a registered advocate issues the invoice, not the client")
	}

	// A registered advocate billing an exempt supply issues a bill of supply.
	tr = Determine(reg, Client{ID: "c6", Name: "Mr Iyer", Kind: PrivatePerson}, p)
	if tr.Document != "bill of supply" {
		t.Errorf("document = %q, want a bill of supply", tr.Document)
	}
}

func TestRegistrationIsNotNeededForAPurelyReverseChargePractice(t *testing.T) {
	p := DefaultParams()
	r := NeedRegistration(practice(IndividualAdvocate), p)
	if r.Required {
		t.Fatal("an advocate whose whole output is exempt or reverse charge need not register")
	}
	if !strings.Contains(SummariseBasis(r.Basis), "5/2017") {
		t.Errorf("the registration-exemption notification is not cited: %s", SummariseBasis(r.Basis))
	}
	if len(r.Watchouts) == 0 {
		t.Error("the aggregate-turnover trap deserves a watchout")
	}

	other := practice(IndividualAdvocate)
	other.ForwardChargeTurnover = Rupees(25_00_000)
	r = NeedRegistration(other, p)
	if !r.Required {
		t.Fatal("forward-charge receipts above the threshold make registration due")
	}
	if !strings.Contains(SummariseBasis(r.Basis), "s. 22") {
		t.Errorf("section 22 is not cited: %s", SummariseBasis(r.Basis))
	}
}

func TestParamsValidate(t *testing.T) {
	p := DefaultParams()
	if err := p.Validate(); err != nil {
		t.Fatalf("the shipped defaults do not validate: %v", err)
	}
	if p.Settled() {
		t.Error("the shipped defaults leave the three unsettled questions open, and should say so")
	}
	p.GovernmentClient, p.SeniorToAdvocate, p.ForeignClient = OptionExempt, OptionRCM, OptionForward
	if !p.Settled() {
		t.Error("once all three are set the params are settled")
	}

	bad := DefaultParams()
	bad.GSTRateBps = 1801 // would not halve into whole basis points
	if err := bad.Validate(); err == nil {
		t.Error("an odd GST rate should be refused")
	}
	bad = DefaultParams()
	bad.TDS194JThreshold = -1
	if err := bad.Validate(); err == nil {
		t.Error("a negative TDS limit should be refused")
	}
	bad = DefaultParams()
	bad.SmallBusinessThreshold = 0
	if err := bad.Validate(); err == nil {
		t.Error("a zero small-business threshold should be refused")
	}
}

func TestParamsNormaliseRepairsAnOlderFile(t *testing.T) {
	var p Params // everything zero, as an older data file would load
	p.Normalise()
	if err := p.Validate(); err != nil {
		t.Fatalf("a normalised zero Params does not validate: %v", err)
	}
	if p.GSTRateBps != 1800 || p.TDSRateBps != 1000 || p.TDSSection != "" || p.TDS194JThreshold != 0 {
		t.Errorf("Normalise did not fill the defaults: %+v", p)
	}
	if p.GovernmentClient != OptionAsk {
		t.Errorf("an unset question should come back as ask, got %q", p.GovernmentClient)
	}
}
