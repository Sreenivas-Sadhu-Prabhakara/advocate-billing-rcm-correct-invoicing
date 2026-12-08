package advocate

import "testing"

func TestParseRupeesAcceptsTheWayPeopleType(t *testing.T) {
	cases := map[string]Paise{
		"":             0,
		"99":           9900,
		"1,25,000":     1_25_000_00,
		"₹ 2,500.50":   2_500_50,
		"Rs. 99":       9900,
		"Rs 1,000.05":  1_000_05,
		"INR 10":       1000,
		"0.01":         1,
		"1234567.89":   1234567_89,
		" 2,00,000.00": 2_00_000_00,
	}
	for raw, want := range cases {
		got, err := ParseRupees(raw)
		if err != nil {
			t.Errorf("ParseRupees(%q): %v", raw, err)
			continue
		}
		if got != want {
			t.Errorf("ParseRupees(%q) = %d paise, want %d", raw, got, want)
		}
	}
}

func TestParseRupeesRefusesNonsense(t *testing.T) {
	for _, raw := range []string{"abc", "1.234", "-500", "1,00,000.", "5e3", "1 000 x"} {
		if got, err := ParseRupees(raw); err == nil {
			t.Errorf("ParseRupees(%q) = %d, want an error", raw, got)
		}
	}
	// A lone currency symbol is an empty field, not a bad one.
	if got, err := ParseRupees("₹"); err != nil || got != 0 {
		t.Errorf("ParseRupees(\"₹\") = %d, %v; want 0 and no error", got, err)
	}
}

func TestStringGroupsTheIndianWay(t *testing.T) {
	cases := map[Paise]string{
		0:              "₹0.00",
		1:              "₹0.01",
		9900:           "₹99.00",
		1_25_000_00:    "₹1,25,000.00",
		12_34_56_789_0: "₹1,23,45,678.90",
		-2_500_50:      "-₹2,500.50",
	}
	for amount, want := range cases {
		if got := amount.String(); got != want {
			t.Errorf("%d paise printed %q, want %q", int64(amount), got, want)
		}
	}
}

func TestPlainHasNoSymbolOrGrouping(t *testing.T) {
	if got := Paise(12_34_56_789_0).Plain(); got != "12345678.90" {
		t.Errorf("Plain() = %q", got)
	}
	if got := Paise(5).Plain(); got != "0.05" {
		t.Errorf("Plain() = %q", got)
	}
}

func TestTaxAtRoundsHalfUpAndNeverLosesAPaisa(t *testing.T) {
	// 18% of ₹100.05 is ₹18.009, which rounds to ₹18.01.
	if got := TaxAt(Rupees(100)+5, 1800); got != 1801 {
		t.Errorf("18%% of ₹100.05 = %d paise, want 1801", got)
	}
	// 10% of ₹25,000 is exactly ₹2,500.
	if got := TaxAt(Rupees(25_000), 1000); got != Rupees(2_500) {
		t.Errorf("10%% of ₹25,000 = %s", got)
	}
	// A rate of zero is zero, not a rounding artefact.
	if got := TaxAt(Rupees(99_999), 0); got != 0 {
		t.Errorf("0%% = %s", got)
	}
}

func TestBackOutAlwaysAddsBackToTheGross(t *testing.T) {
	for _, gross := range []Paise{1, 99, 11800, 1_18_000_00, 7_77_777_77} {
		taxable, tax := BackOut(gross, 1800)
		if taxable+tax != gross {
			t.Errorf("BackOut(%s): %s + %s != %s", gross, taxable, tax, gross)
		}
	}
	taxable, tax := BackOut(Rupees(11_800), 1800)
	if taxable != Rupees(10_000) || tax != Rupees(1_800) {
		t.Errorf("BackOut(₹11,800, 18%%) = %s + %s", taxable, tax)
	}
}

func TestHalvesAlwaysSumToTheTax(t *testing.T) {
	for _, tax := range []Paise{0, 1, 3, 1801, 25_000_01} {
		cgst, sgst := Halves(tax)
		if cgst+sgst != tax {
			t.Errorf("Halves(%s) = %s + %s", tax, cgst, sgst)
		}
		if cgst < sgst && tax%2 == 1 {
			t.Errorf("Halves(%s) gave the odd paisa to SGST", tax)
		}
	}
}

func TestRoundToRupee(t *testing.T) {
	cases := map[Paise]Paise{
		0: 0, 49: 0, 50: 100, 149: 100, 150: 200,
		25_000_49: 25_000_00, 25_000_50: 25_001_00, -150: -200,
	}
	for in, want := range cases {
		if got := RoundToRupee(in); got != want {
			t.Errorf("RoundToRupee(%d) = %d, want %d", in, got, want)
		}
	}
}

func TestPctReadsBackAsPeopleWriteIt(t *testing.T) {
	cases := map[int]string{0: "0%", 1000: "10%", 1800: "18%", 250: "2.5%", 2000: "20%", 25: "0.25%"}
	for bps, want := range cases {
		if got := pct(bps); got != want {
			t.Errorf("pct(%d) = %q, want %q", bps, got, want)
		}
	}
}
