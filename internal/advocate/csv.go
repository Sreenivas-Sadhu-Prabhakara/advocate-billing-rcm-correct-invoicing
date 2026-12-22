package advocate

import (
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// statementColumns are the columns of the tax statement / AIS import. Only the
// financial year, the deductor and the tax deducted really matter; the rest
// have sensible fallbacks.
var statementColumns = []string{
	"source", "fy", "quarter", "deductor_tan", "deductor_name", "section",
	"amount_paid", "tax_deducted", "note",
}

// WriteStatementTemplateCSV writes the import file with its header and one
// example line, so the columns can be filled in from a statement download or
// from a stack of TDS certificates without guessing the order.
func WriteStatementTemplateCSV(w io.Writer) error {
	out := csv.NewWriter(w)
	if err := out.Write(statementColumns); err != nil {
		return err
	}
	law := LawForFY(CurrentFY())
	if err := out.Write([]string{
		strings.TrimPrefix(law.Statement, "Form "), CurrentFY(), "Q3", "BLRA12345B", "Acme Industries Private Limited",
		law.Quote(), "250000.00", "25000.00", "from the " + law.Certificate,
	}); err != nil {
		return err
	}
	out.Flush()
	return out.Error()
}

// ReadStatementCSV reads a tax statement or AIS extract. A line the tool cannot read is
// skipped and named in the warnings rather than failing the whole import,
// because a download pasted into a spreadsheet always has a stray row.
func ReadStatementCSV(r io.Reader) ([]StatementRow, []string, error) {
	in := csv.NewReader(r)
	in.FieldsPerRecord = -1
	in.TrimLeadingSpace = true

	header, err := in.Read()
	if err == io.EOF {
		return nil, nil, fmt.Errorf("the file is empty")
	}
	if err != nil {
		return nil, nil, fmt.Errorf("that does not read as a CSV file: %w", err)
	}
	index, err := headerIndex(header, statementColumns, []string{"fy", "tax_deducted"})
	if err != nil {
		return nil, nil, err
	}

	rows := []StatementRow{}
	warnings := []string{}
	for {
		record, err := in.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, nil, fmt.Errorf("that does not read as a CSV file: %w", err)
		}
		// Read one record at a time so FieldPos gives the real line in the
		// file: a blank line, or a quoted field with a newline in it, would
		// otherwise shift every number in the warnings.
		line, _ := in.FieldPos(0)
		if blank(record) {
			continue
		}
		field := func(name string) string {
			at, ok := index[name]
			if !ok || at >= len(record) {
				return ""
			}
			return strings.TrimSpace(record[at])
		}

		row := StatementRow{
			Source:       field("source"),
			FY:           normaliseFYText(field("fy")),
			Quarter:      field("quarter"),
			DeductorTAN:  field("deductor_tan"),
			DeductorName: field("deductor_name"),
			Section:      field("section"),
			Note:         field("note"),
		}
		paid, err := ParseRupees(field("amount_paid"))
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("line %d skipped: amount paid — %v", line, err))
			continue
		}
		tax, err := ParseRupees(field("tax_deducted"))
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("line %d skipped: tax deducted — %v", line, err))
			continue
		}
		row.AmountPaid, row.TaxDeducted = paid, tax
		row.normalise()
		if row.Section == "" {
			row.Section = LawForFY(row.FY).Quote()
		}
		if err := row.validate(); err != nil {
			warnings = append(warnings, fmt.Sprintf("line %d skipped: %v", line, err))
			continue
		}
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		return nil, warnings, fmt.Errorf("no line in that file could be read as a statement entry")
	}
	return rows, warnings, nil
}

// normaliseFYText accepts the ways a financial year gets written — 2026-27,
// 2026-2027, 2026/27, FY 2026-27 — and returns the tool's own form.
func normaliseFYText(raw string) string {
	s := strings.ToUpper(strings.TrimSpace(raw))
	s = strings.TrimPrefix(s, "FY")
	s = strings.TrimPrefix(s, "A.Y.")
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, "/", "-")
	s = strings.ReplaceAll(s, " ", "")
	head, _, found := strings.Cut(s, "-")
	if !found || len(head) != 4 {
		return raw
	}
	start, err := strconv.Atoi(head)
	if err != nil {
		return raw
	}
	return fmt.Sprintf("%d-%02d", start, (start+1)%100)
}

// WriteBillsCSV writes the priced billing book: one line per bill, with who
// pays the GST, what was deducted and what is outstanding. This is the file to
// hand an accountant.
func WriteBillsCSV(w io.Writer, bills []BillStatus) error {
	out := csv.NewWriter(w)
	if err := out.Write([]string{
		"number", "date", "fy", "quarter", "client", "client_type", "matter",
		"gst_treatment", "settled_rule", "document",
		"fees", "other_supplies", "disbursements", "taxable",
		"gst_charged_by_you", "gst_payable_by_client", "invoice_total",
		"tds_section", "tds_rate_percent", "tds_expected", "net_receivable",
		"received", "tds_withheld", "balance",
	}); err != nil {
		return err
	}
	for _, b := range bills {
		settled := "settled rule"
		if !b.Treatment.Settled {
			settled = "your setting — check current rules"
		}
		if err := out.Write([]string{
			b.Number, b.Date, b.FY, b.Quarter, b.ClientName, clientKindText(b), b.Matter,
			string(b.Treatment.Charge), settled, b.Treatment.Document,
			b.Fees.Plain(), b.OtherSupplies.Plain(), b.Disbursements.Plain(), b.Taxable.Plain(),
			b.GSTCharged.Plain(), b.GSTClientPays.Plain(), b.InvoiceTotal.Plain(),
			b.TDS.Section, pct(b.TDS.RateBps), b.TDS.Amount.Plain(), b.NetReceivable.Plain(),
			b.Received.Plain(), b.TDSWithheld.Plain(), b.Balance.Plain(),
		}); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}

func clientKindText(b BillStatus) string {
	if b.Treatment.Charge == RCM {
		return "business entity above the threshold"
	}
	return ""
}

// WriteReconCSV writes the year's reconciliation: one line per client, with
// the gap between what was deducted and what reached the tax statement. The two
// statement columns are named after the form of the year.
func WriteReconCSV(w io.Writer, rec Reconciliation) error {
	out := csv.NewWriter(w)
	form := "26as"
	if LawForFY(rec.FY).Statement == "Form 168" {
		form = "form_168"
	}
	if err := out.Write([]string{
		"fy", "client", "client_type", "tan", "bills", "billed", "fees",
		"gst_payable_by_client", "received", "outstanding",
		"tds_expected", "tds_withheld", "tds_in_" + form, "missing_credit",
		"amount_paid_per_" + form, "finding",
	}); err != nil {
		return err
	}
	write := func(row ClientYear) error {
		first := ""
		for _, f := range row.Findings {
			if f.Level != "ok" {
				first = f.Text
				break
			}
		}
		if first == "" && len(row.Findings) > 0 {
			first = row.Findings[0].Text
		}
		return out.Write([]string{
			row.FY, row.ClientName, row.Kind, row.TAN, strconv.Itoa(row.Bills),
			row.Billed.Plain(), row.Fees.Plain(), row.GSTClientPays.Plain(),
			row.Received.Plain(), row.Outstanding.Plain(),
			row.ExpectedTDS.Plain(), row.WithheldTDS.Plain(), row.StatementTDS.Plain(),
			row.MissingCredit.Plain(), row.StatementPaid.Plain(), first,
		})
	}
	for _, row := range rec.Clients {
		if err := write(row); err != nil {
			return err
		}
	}
	if err := write(rec.Totals); err != nil {
		return err
	}
	for _, line := range rec.Unmatched {
		if err := out.Write([]string{
			line.FY, line.DeductorName, "unmatched deductor", line.DeductorTAN, "0",
			"0.00", "0.00", "0.00", "0.00", "0.00",
			"0.00", "0.00", line.TaxDeducted.Plain(), "0.00", line.AmountPaid.Plain(),
			"this statement line matches no client in your book",
		}); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}

// headerIndex maps the columns the file actually has to their position, by
// name, so the column order in the file does not matter. Required columns that
// are missing fail the import with a message naming them.
func headerIndex(header, known, required []string) (map[string]int, error) {
	index := map[string]int{}
	for at, raw := range header {
		name := strings.ToLower(strings.TrimSpace(raw))
		name = strings.ReplaceAll(name, " ", "_")
		name = strings.TrimPrefix(name, "\ufeff")
		for _, k := range known {
			if name == k {
				index[k] = at
			}
		}
	}
	missing := []string{}
	for _, name := range required {
		if _, ok := index[name]; !ok {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("the file has no %s column — the header must name its columns (%s)",
			strings.Join(missing, " or "), strings.Join(known, ", "))
	}
	return index, nil
}

func blank(record []string) bool {
	for _, field := range record {
		if strings.TrimSpace(field) != "" {
			return false
		}
	}
	return true
}

// StatementColumns names the columns of the tax statement / AIS import, for the
// interface to show beside the file picker.
func StatementColumns() []string { return append([]string(nil), statementColumns...) }
