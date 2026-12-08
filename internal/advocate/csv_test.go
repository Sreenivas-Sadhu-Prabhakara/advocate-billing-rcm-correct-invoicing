package advocate

import (
	"bytes"
	"strings"
	"testing"
)

func TestReadStatementCSVTakesTheColumnsInAnyOrder(t *testing.T) {
	raw := `tax_deducted,fy,deductor_name,deductor_tan,amount_paid,quarter,section
25000.00,2026-27,Acme Industries Private Limited,BLRA12345B,"2,50,000.00",Q3,194J
10000,2026-27,Zenith Textiles,DELZ54321C,100000,Q2,194J
`
	rows, warnings, err := ReadStatementCSV(strings.NewReader(raw))
	if err != nil {
		t.Fatalf("ReadStatementCSV: %v", err)
	}
	if len(warnings) != 0 {
		t.Errorf("unexpected warnings: %v", warnings)
	}
	if len(rows) != 2 {
		t.Fatalf("read %d rows", len(rows))
	}
	if rows[0].TaxDeducted != Rupees(25_000) || rows[0].AmountPaid != Rupees(2_50_000) {
		t.Errorf("row 1 = %s on %s", rows[0].TaxDeducted, rows[0].AmountPaid)
	}
	if rows[0].DeductorTAN != "BLRA12345B" || rows[0].Source != "26AS" {
		t.Errorf("row 1 = %+v", rows[0])
	}
}

func TestReadStatementCSVSkipsABadLineAndNamesIt(t *testing.T) {
	raw := `fy,deductor_tan,deductor_name,amount_paid,tax_deducted
2026-27,BLRA12345B,Acme,250000,25000

2026-27,BLRA12345B,Acme,250000,twenty thousand
2026,BLRA12345B,Acme,250000,25000
2026-27,,,250000,25000
`
	rows, warnings, err := ReadStatementCSV(strings.NewReader(raw))
	if err != nil {
		t.Fatalf("ReadStatementCSV: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("read %d rows, want 1", len(rows))
	}
	if len(warnings) != 3 {
		t.Fatalf("warnings = %v, want three", warnings)
	}
	for _, want := range []string{"line 4", "line 5", "line 6"} {
		if !strings.Contains(strings.Join(warnings, " "), want) {
			t.Errorf("%s was not named: %v", want, warnings)
		}
	}
}

func TestReadStatementCSVRefusesAFileWithoutTheColumnsItNeeds(t *testing.T) {
	for _, raw := range []string{
		"", "deductor,amount\nAcme,100\n", "fy,deductor_tan\n2026-27,BLRA12345B\n",
	} {
		if _, _, err := ReadStatementCSV(strings.NewReader(raw)); err == nil {
			t.Errorf("%q was accepted", raw)
		}
	}
	// A file whose header is right but whose every line is unreadable.
	if _, _, err := ReadStatementCSV(strings.NewReader("fy,tax_deducted\n2026,x\n")); err == nil {
		t.Error("a file with no readable line was accepted")
	}
}

func TestNormaliseFYTextAcceptsTheUsualSpellings(t *testing.T) {
	for raw, want := range map[string]string{
		"2026-27": "2026-27", "2026-2027": "2026-27", "2026/27": "2026-27",
		"FY 2026-27": "2026-27", " fy2026-2027 ": "2026-27", "2099-00": "2099-00",
	} {
		if got := normaliseFYText(raw); got != want {
			t.Errorf("normaliseFYText(%q) = %q, want %q", raw, got, want)
		}
	}
	// Something it cannot read comes back untouched, to be refused by
	// validation with the user's own text in the message.
	if got := normaliseFYText("last year"); got != "last year" {
		t.Errorf("normaliseFYText(\"last year\") = %q", got)
	}
}

func TestTemplateCSVRoundTripsThroughTheReader(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteStatementTemplateCSV(&buf); err != nil {
		t.Fatalf("WriteStatementTemplateCSV: %v", err)
	}
	rows, warnings, err := ReadStatementCSV(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatalf("the template does not read back: %v", err)
	}
	if len(warnings) != 0 || len(rows) != 1 {
		t.Fatalf("%d rows, warnings %v", len(rows), warnings)
	}
	if rows[0].TaxDeducted != Rupees(25_000) {
		t.Errorf("the example line read back as %s", rows[0].TaxDeducted)
	}
}

func TestWriteBillsCSVStatesWhoPaysTheGST(t *testing.T) {
	r, acme, kamala := book(t)
	if _, err := r.PutInvoice(Invoice{Date: "2026-11-10", ClientID: acme.ID, Matter: "Writ petition",
		Lines: []Line{{Kind: LineFee, Amount: Rupees(2_00_000)},
			{Kind: LineDisbursement, Description: "Court fee", Amount: Rupees(5_000)}}}); err != nil {
		t.Fatalf("PutInvoice: %v", err)
	}
	if _, err := r.PutInvoice(Invoice{Date: "2026-11-11", ClientID: kamala.ID, Matter: "Partition suit",
		Lines: []Line{{Kind: LineFee, Amount: Rupees(50_000)}}}); err != nil {
		t.Fatalf("PutInvoice: %v", err)
	}

	var buf bytes.Buffer
	if err := WriteBillsCSV(&buf, r.Bills()); err != nil {
		t.Fatalf("WriteBillsCSV: %v", err)
	}
	out := buf.String()
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("%d lines:\n%s", len(lines), out)
	}
	if !strings.Contains(lines[0], "gst_payable_by_client") || !strings.Contains(lines[0], "gst_charged_by_you") {
		t.Errorf("the header does not separate the two GST columns: %q", lines[0])
	}
	// The business bill: nothing charged, ₹36,000 for the client to pay.
	if !strings.Contains(lines[1], ",0.00,36000.00,") {
		t.Errorf("the reverse-charge line does not show 0 charged and 36000 payable by the client: %q", lines[1])
	}
	if !strings.Contains(lines[1], "rcm") {
		t.Errorf("the treatment is not named: %q", lines[1])
	}
	// The private bill: nothing either way.
	if !strings.Contains(lines[2], "exempt") {
		t.Errorf("the exempt line is not named: %q", lines[2])
	}
}

func TestWriteReconCSVEndsWithATotalAndListsUnmatchedLines(t *testing.T) {
	r, acme, _ := book(t)
	inv, _ := r.PutInvoice(Invoice{Date: "2026-11-10", ClientID: acme.ID,
		Lines: []Line{{Kind: LineFee, Amount: Rupees(2_00_000)}}})
	if _, err := r.PutReceipt(Receipt{InvoiceID: inv.ID, Date: "2026-11-20",
		Amount: Rupees(1_80_000), TDSWithheld: Rupees(20_000)}); err != nil {
		t.Fatalf("PutReceipt: %v", err)
	}
	if _, err := r.PutStatementRow(StatementRow{FY: "2026-27", DeductorTAN: "BLRA12345B",
		AmountPaid: Rupees(2_00_000), TaxDeducted: Rupees(12_000)}); err != nil {
		t.Fatalf("PutStatementRow: %v", err)
	}
	if _, err := r.PutStatementRow(StatementRow{FY: "2026-27", DeductorTAN: "DELX99999Z",
		DeductorName: "Someone Else", AmountPaid: Rupees(1_000), TaxDeducted: Rupees(100)}); err != nil {
		t.Fatalf("PutStatementRow: %v", err)
	}

	var buf bytes.Buffer
	if err := WriteReconCSV(&buf, r.Reconcile("2026-27")); err != nil {
		t.Fatalf("WriteReconCSV: %v", err)
	}
	out := buf.String()
	if !strings.Contains(out, "missing_credit") {
		t.Errorf("no missing_credit column:\n%s", out)
	}
	if !strings.Contains(out, "All clients") {
		t.Errorf("no total line:\n%s", out)
	}
	if !strings.Contains(out, "8000.00") {
		t.Errorf("the ₹8,000 gap is not in the file:\n%s", out)
	}
	if !strings.Contains(out, "unmatched deductor") {
		t.Errorf("the unmatched line is not in the file:\n%s", out)
	}
}
