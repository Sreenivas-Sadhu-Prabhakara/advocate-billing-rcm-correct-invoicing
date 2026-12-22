package advocate

import (
	"strings"
	"testing"
)

func TestCheckGSTINAcceptsAGoodOneAndRefusesABadCheckCharacter(t *testing.T) {
	good := "29AACCA1234C1ZA"
	got, err := CheckGSTIN(good)
	if err != nil {
		t.Fatalf("CheckGSTIN(%s): %v", good, err)
	}
	if got != good {
		t.Errorf("CheckGSTIN returned %q", got)
	}
	if got, err := CheckGSTIN("  29aacca1234c1za "); err != nil || got != good {
		t.Errorf("a lower-case GSTIN with spaces should be tidied, got %q, %v", got, err)
	}
	if _, err := CheckGSTIN(""); err != nil {
		t.Errorf("an empty GSTIN is allowed — most advocates have none: %v", err)
	}
	// Last character wrong.
	if _, err := CheckGSTIN("29AACCA1234C1ZV"); err == nil {
		t.Error("a wrong check character was accepted")
	}
	if _, err := CheckGSTIN("29AACCA1234C1Z"); err == nil {
		t.Error("a short GSTIN was accepted")
	}
}

func TestCheckPANAndTAN(t *testing.T) {
	if got, err := CheckPAN(" abcpr1234k "); err != nil || got != "ABCPR1234K" {
		t.Errorf("CheckPAN = %q, %v", got, err)
	}
	for _, bad := range []string{"ABCP1234K", "ABCPR1234", "ABCPR12345", "ABCPR1234KK"} {
		if _, err := CheckPAN(bad); err == nil {
			t.Errorf("CheckPAN(%q) was accepted", bad)
		}
	}
	if got, err := CheckTAN("blra12345b"); err != nil || got != "BLRA12345B" {
		t.Errorf("CheckTAN = %q, %v", got, err)
	}
	for _, bad := range []string{"BLR12345B", "BLRA1234B", "BLRA12345"} {
		if _, err := CheckTAN(bad); err == nil {
			t.Errorf("CheckTAN(%q) was accepted", bad)
		}
	}
	for _, empty := range []string{"", "  "} {
		if _, err := CheckPAN(empty); err != nil {
			t.Errorf("an empty PAN should be allowed: %v", err)
		}
		if _, err := CheckTAN(empty); err != nil {
			t.Errorf("an empty TAN should be allowed: %v", err)
		}
	}
}

func TestPANHintCatchesAClientTypedAsTheWrongThing(t *testing.T) {
	// A company PAN on a client recorded as a private person: that mistake
	// changes who pays the GST, so the hint has to be loud.
	hint := PANHint(Client{Name: "Acme", Kind: PrivatePerson, PAN: "AACCA1234C"})
	if !strings.Contains(hint, "company") || !strings.Contains(hint, "wrong") {
		t.Errorf("hint = %q", hint)
	}
	// An individual PAN on an individual: a plain statement, no alarm.
	hint = PANHint(Client{Name: "Mrs Kamala", Kind: PrivatePerson, PAN: "ABCPK1234L"})
	if strings.Contains(hint, "wrong") {
		t.Errorf("a matching PAN should not be flagged: %q", hint)
	}
	// A firm PAN on a business entity is fine.
	if got := PANHint(Client{Kind: BusinessEntity, PAN: "AAAFM1234G"}); strings.Contains(got, "wrong") {
		t.Errorf("a firm PAN on a business entity should not be flagged: %q", got)
	}
	// A proprietor has an individual's PAN and is still a business entity.
	if got := PANHint(Client{Kind: BusinessEntity, Payer: PayerSmall, PAN: "ABCPK1234L"}); strings.Contains(got, "wrong") {
		t.Errorf("a proprietor should not be flagged: %q", got)
	}
	// Nor before anybody has said who pays: the GST answer is right as it is.
	if got := PANHint(Client{Kind: BusinessEntity, PAN: "ABCPK1234L"}); strings.Contains(got, "wrong") || !strings.Contains(got, "choose who pays") {
		t.Errorf("hint for a proprietor not yet asked = %q", got)
	}
	// A trust with no business still has to deduct.
	if got := PANHint(Client{Kind: PrivatePerson, PAN: "AAATS1234K"}); !strings.Contains(got, "has to deduct") {
		t.Errorf("hint for a trust = %q", got)
	}
	// A company cannot be a proprietor below the turnover limits.
	if got := PANHint(Client{Kind: BusinessEntity, Payer: PayerSmall, PAN: "AACCA1234C"}); !strings.Contains(got, "wrong") {
		t.Errorf("a company recorded as a proprietor should be flagged: %q", got)
	}
	// No PAN, no hint.
	if got := PANHint(Client{Kind: BusinessEntity}); got != "" {
		t.Errorf("hint without a PAN = %q", got)
	}
	// An unknown fourth character gives no hint rather than a guess.
	if got := PANHint(Client{Kind: BusinessEntity, PAN: "AAAZM1234G"}); got != "" {
		t.Errorf("hint for an unknown PAN category = %q", got)
	}
}

func TestClientValidation(t *testing.T) {
	good := bigBusiness()
	if err := good.Validate(); err != nil {
		t.Fatalf("a plain client does not validate: %v", err)
	}
	cases := map[string]func(*Client){
		"no name":      func(c *Client) { c.Name = " " },
		"bad kind":     func(c *Client) { c.Kind = ClientKind("friend") },
		"bad gstin":    func(c *Client) { c.GSTIN = "29AACCA1234C1ZV" },
		"bad pan":      func(c *Client) { c.PAN = "AACC1234C" },
		"bad tan":      func(c *Client) { c.TAN = "BLRA1234B" },
		"negative":     func(c *Client) { c.PrevFYTurnover = -1 },
		"silly rate":   func(c *Client) { c.TDSRateBps = 9000 },
		"absurd money": func(c *Client) { c.PrevFYTurnover = MaxEntry*100 + 1 },
	}
	for name, mutate := range cases {
		client := bigBusiness()
		mutate(&client)
		if err := client.Validate(); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestDefaultDeductsTDSFollowsTheClientType(t *testing.T) {
	for _, c := range []struct {
		kind  ClientKind
		payer Payer
		want  bool
		duty  TDSDuty
	}{
		{BusinessEntity, PayerEntity, true, DutyBound},
		{BusinessEntity, PayerLarge, true, DutyBound},
		{BusinessEntity, PayerSmall, false, DutyNone},
		{BusinessEntity, PayerUnknown, true, DutyUnknown},
		{AdvocateClient, PayerEntity, true, DutyBound},
		{AdvocateClient, PayerSmall, false, DutyNone},
		{GovernmentBody, PayerUnknown, true, DutyBound},
		{PrivatePerson, PayerUnknown, false, DutyNone},
		{ForeignClient, PayerUnknown, false, DutyUnknown},
	} {
		if got := DefaultDeductsTDS(c.kind, c.payer); got != c.want {
			t.Errorf("DefaultDeductsTDS(%s, %q) = %v, want %v", c.kind, c.payer, got, c.want)
		}
		if got := (Client{Kind: c.kind, Payer: c.payer}).Duty(); got != c.duty {
			t.Errorf("Duty(%s, %q) = %q, want %q", c.kind, c.payer, got, c.duty)
		}
	}
}

func TestPracticeValidationGuardsTheInvoiceSeries(t *testing.T) {
	p := practice(IndividualAdvocate)
	if err := p.Validate(); err != nil {
		t.Fatalf("a plain practice does not validate: %v", err)
	}
	p.InvoicePrefix = "A B"
	if err := p.Validate(); err == nil {
		t.Error("a space in the invoice series was accepted")
	}
	p.InvoicePrefix = "ADV-2026/A"
	if err := p.Validate(); err != nil {
		t.Errorf("letters, digits, hyphen and slash are allowed: %v", err)
	}
	p.InvoicePrefix = "WAYTOOLONGPREFIX"
	if err := p.Validate(); err == nil {
		t.Error("an over-long prefix was accepted")
	}
}

func TestParseHelpersRefuseRubbish(t *testing.T) {
	if _, err := ParseStanding("junior"); err == nil {
		t.Error("ParseStanding accepted junior")
	}
	if _, err := ParseClientKind("friend"); err == nil {
		t.Error("ParseClientKind accepted friend")
	}
	if _, err := ParseLineKind("profit"); err == nil {
		t.Error("ParseLineKind accepted profit")
	}
	if _, err := ParseOption("maybe"); err == nil {
		t.Error("ParseOption accepted maybe")
	}
	// Empty means the sensible default in each case, not an error.
	if got, err := ParseStanding(""); err != nil || got != IndividualAdvocate {
		t.Errorf("ParseStanding(\"\") = %q, %v", got, err)
	}
	if got, err := ParseClientKind(""); err != nil || got != PrivatePerson {
		t.Errorf("ParseClientKind(\"\") = %q, %v", got, err)
	}
	if got, err := ParseOption(""); err != nil || got != OptionAsk {
		t.Errorf("ParseOption(\"\") = %q, %v", got, err)
	}
}

func TestLabelsAreWritten(t *testing.T) {
	for _, s := range []Standing{IndividualAdvocate, SeniorAdvocate, FirmOfAdvocates} {
		if s.Label() == "" {
			t.Errorf("Standing %q has no label", s)
		}
	}
	for _, k := range []ClientKind{PrivatePerson, BusinessEntity, AdvocateClient, GovernmentBody, ForeignClient} {
		if k.Label() == "" {
			t.Errorf("ClientKind %q has no label", k)
		}
	}
	for _, c := range []Charge{RCM, Exempt, Forward, Unsettled} {
		if c.Label() == "" {
			t.Errorf("Charge %q has no label", c)
		}
	}
	for _, o := range []Option{OptionExempt, OptionRCM, OptionForward, OptionAsk} {
		if o.Label() == "" {
			t.Errorf("Option %q has no label", o)
		}
	}
	for _, l := range []LineKind{LineFee, LineOther, LineDisbursement} {
		if l.Label() == "" {
			t.Errorf("LineKind %q has no label", l)
		}
	}
}
