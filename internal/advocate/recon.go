package advocate

import (
	"fmt"
	"slices"
	"strings"
)

// BillStatus is one bill with the money that actually arrived against it.
type BillStatus struct {
	Computed
	Received    Paise `json:"received"`
	TDSWithheld Paise `json:"tdsWithheld"`
	// Balance is what should still arrive: the net receivable less what came
	// in. Negative means more arrived than the bill called for.
	Balance Paise `json:"balance"`
	Settled bool  `json:"settled"`
	// PaidGross is true where the client paid the whole bill without
	// deducting anything, although a deduction was due. The tax is then the
	// advocate's own to pay, and nothing will ever appear in the tax statement.
	PaidGross bool      `json:"paidGross"`
	Diagnosis []Finding `json:"diagnosis"`
}

// Bills pairs every priced bill with its receipts and says where each one
// stands.
func (r *Register) Bills() []BillStatus {
	received := map[string]Paise{}
	withheld := map[string]Paise{}
	firstPaid := map[string]string{}
	for _, rec := range r.Receipts {
		if rec.InvoiceID == "" {
			continue
		}
		received[rec.InvoiceID] += rec.Amount
		withheld[rec.InvoiceID] += rec.TDSWithheld
		if first, ok := firstPaid[rec.InvoiceID]; !ok || rec.Date < first {
			firstPaid[rec.InvoiceID] = rec.Date
		}
	}

	priced := r.Priced()
	out := make([]BillStatus, 0, len(priced))
	for _, computed := range priced {
		b := BillStatus{
			Computed:    computed,
			Received:    received[computed.InvoiceID],
			TDSWithheld: withheld[computed.InvoiceID],
			Diagnosis:   []Finding{},
		}
		law := LawOn(computed.Date)
		b.Balance = computed.NetReceivable - b.Received
		// A client that deducted more or less than expected changes what
		// should arrive, so the balance follows what it actually withheld once
		// it has told us.
		if b.TDSWithheld > 0 {
			b.Balance = computed.InvoiceTotal - b.TDSWithheld - b.Received
		}
		b.Settled = b.Balance <= 0 && b.Received > 0
		b.PaidGross = b.Received >= computed.InvoiceTotal && computed.TDS.Amount > 0

		switch {
		case b.Received == 0 && computed.TDS.Amount == 0:
			b.Diagnosis = append(b.Diagnosis, Finding{"warn",
				fmt.Sprintf("Nothing received yet. Expect the whole bill, %s: no tax is due to be deducted from it.", computed.InvoiceTotal), ""})
		case b.Received == 0:
			b.Diagnosis = append(b.Diagnosis, Finding{"warn",
				fmt.Sprintf("Nothing received yet. Expect %s: the bill of %s less %s deducted under section %s.",
					computed.NetReceivable, computed.InvoiceTotal, computed.TDS.Amount, computed.TDS.Section), ""})
		case b.PaidGross && computed.TDS.Duty != DutyBound:
			b.Diagnosis = append(b.Diagnosis, Finding{"warn",
				fmt.Sprintf("Paid gross: %s arrived against a bill of %s, with no deduction. No credit will appear in your %s for this bill, so the tax is yours to pay as advance tax. An individual, proprietor or HUF with last year's turnover not above %s does not have to deduct, and has done nothing wrong. Record who pays in the client's details before you raise it with the client.", b.Received, computed.InvoiceTotal, law.Statement, smallPayerLimits),
				law.Rule(law.PayerRule)})
		case b.PaidGross:
			b.Diagnosis = append(b.Diagnosis, Finding{"warn",
				fmt.Sprintf("Paid gross: %s arrived against a bill of %s, with no deduction, although %s was due. No credit will appear in your %s for this bill, so the tax is yours to pay as advance tax. Tell the client — it has a liability of its own for failing to deduct.", b.Received, computed.InvoiceTotal, computed.TDS.Amount, law.Statement),
				law.Rule(law.Section) + "; s. " + law.DefaultSection})
		case b.Balance > 0:
			b.Diagnosis = append(b.Diagnosis, Finding{"warn",
				fmt.Sprintf("%s still outstanding against this bill.", b.Balance), ""})
		case b.Balance < 0:
			b.Diagnosis = append(b.Diagnosis, Finding{"warn",
				fmt.Sprintf("%s more than the bill called for has arrived. If the client paid you an amount of GST as well, that is tax you now owe to the government.", -b.Balance),
				"CGST Act 2017, s. 76"})
		default:
			b.Diagnosis = append(b.Diagnosis, Finding{"ok", "Settled in full.", ""})
		}

		if b.TDSWithheld > 0 && (b.TDSWithheld-computed.TDS.Amount).Abs() > Rupees(1) {
			b.Diagnosis = append(b.Diagnosis, Finding{"warn",
				fmt.Sprintf("The client withheld %s; the tool expected %s. Ask for the %s: whatever was withheld has to show up in your %s, and only the figure actually deposited is a credit you can claim.", b.TDSWithheld, computed.TDS.Amount, law.Certificate, law.Statement),
				law.Rule(law.CertificateSection)})
		}
		if paidOn, ok := firstPaid[computed.InvoiceID]; ok && (computed.TDS.Applies || b.TDSWithheld > 0) {
			if note, crossed := lawCrossing(computed.Date, paidOn, computed.TDS.FeesThisBill); crossed {
				b.Diagnosis = append(b.Diagnosis, note)
			}
		}
		if computed.GSTClientPays > 0 {
			b.Diagnosis = append(b.Diagnosis, Finding{"ok",
				fmt.Sprintf("%s of GST on this bill is the client's to pay to the government under reverse charge. It is not money that comes to you, and you owe nothing on it.", computed.GSTClientPays),
				"Notification No. 13/2017-Central Tax (Rate), Sl. No. 2"})
		}
		out = append(out, b)
	}
	return out
}

// lawCrossing warns where the bill and the first money against it fall either
// side of a change in the law. What governs is the law in force at the earlier
// of credit in the client's books and payment, and the tool only knows the bill
// date and the payment date.
func lawCrossing(billed, paid string, fees Paise) (Finding, bool) {
	at, first := LawOn(billed), LawOn(paid)
	if at.Act == first.Act {
		// Only the yearly limit moved, so a fee above both is due either way.
		if at.Threshold == first.Threshold || fees > max(at.Threshold, first.Threshold) {
			return Finding{}, false
		}
		text := fmt.Sprintf("This bill is dated %s, and the tool has used the yearly limit of that date, %s. The first money came on %s, when the limit was %s. ", longDate(billed), at.Threshold, longDate(paid), first.Threshold)
		if paid < billed {
			text += "The payment came first, so its own year and limit decide whether tax was due."
		} else {
			text += "If the client had not credited your fee in its books before then, the later year and limit decide, and nothing may have been due. Ask before you say it should have deducted."
		}
		return Finding{"warn", text, first.Rule(first.Section)}, true
	}
	text := fmt.Sprintf("This bill is dated %s, and the tool has used the law of that date. The first money came on %s, under the %s. ", longDate(billed), longDate(paid), first.Act)
	if paid < billed {
		text += fmt.Sprintf("The payment came first, so the client should have deducted under section %s, with %s as the certificate and the credit in %s.", first.Quote(), first.Certificate, first.Statement)
	} else {
		text += fmt.Sprintf("If the client had not credited your fee in its books before then, the deduction belongs under section %s, with %s as the certificate and the credit in %s for the later year.", first.Quote(), first.Certificate, first.Statement)
	}
	return Finding{"warn", text, first.Rule(first.Section)}, true
}

// ClientYear is one client's year: what was billed, what arrived, what was
// deducted, and what the income-tax department has actually been told.
type ClientYear struct {
	ClientID   string `json:"clientId"`
	ClientName string `json:"clientName"`
	Kind       string `json:"kind"`
	FY         string `json:"fy"`
	TAN        string `json:"tan"`
	Bills      int    `json:"bills"`
	// Billed is the total on the face of the bills.
	Billed Paise `json:"billed"`
	// Fees is the part of it that is fees for professional services: the base
	// the deduction is computed on.
	Fees Paise `json:"fees"`
	// GSTClientPays is the GST this client owes the government under reverse
	// charge on your bills. It never passes through your hands.
	GSTClientPays Paise `json:"gstClientPays"`
	Received      Paise `json:"received"`
	// ExpectedTDS is what the law calls for on the year's fees, and Duty
	// whether it obliges this client at all.
	ExpectedTDS Paise   `json:"expectedTds"`
	Duty        TDSDuty `json:"duty"`
	// WithheldTDS is what the client told you it deducted, from your receipts.
	WithheldTDS Paise `json:"withheldTds"`
	// StatementTDS is the credit that has actually reached your tax statement or AIS.
	StatementTDS Paise `json:"statementTds"`
	// StatementPaid is the amount the statement says this deductor paid you.
	StatementPaid Paise `json:"statementPaid"`
	// Outstanding is what should still arrive on the year's bills.
	Outstanding Paise `json:"outstanding"`
	// MissingCredit is tax withheld that has not turned up as a credit: the
	// figure worth a phone call.
	MissingCredit Paise     `json:"missingCredit"`
	StatementRows int       `json:"statementRows"`
	Findings      []Finding `json:"findings"`
}

// Reconciliation is a financial year, client by client, with the statement
// lines that could not be matched to anybody.
type Reconciliation struct {
	FY string `json:"fy"`
	// StatementForm is the form number of the annual tax statement that year.
	StatementForm string       `json:"statementForm"`
	Clients       []ClientYear `json:"clients"`
	// Unmatched are statement lines whose deductor matches no client. Each one
	// is income somebody reported paying you.
	Unmatched []StatementRow `json:"unmatched"`
	Totals    ClientYear     `json:"totals"`
	Notes     []Finding      `json:"notes"`
}

// Reconcile builds the year's reconciliation: the books against the receipts
// against the annual tax statement.
func (r *Register) Reconcile(fy string) Reconciliation {
	law := LawForFY(fy)
	out := Reconciliation{FY: fy, StatementForm: law.Statement, Clients: []ClientYear{}, Unmatched: []StatementRow{}, Notes: []Finding{}}
	out.Totals.FY = fy
	out.Totals.ClientName = "All clients"

	byClient := map[string]*ClientYear{}
	order := []string{}
	get := func(id string) *ClientYear {
		if row, ok := byClient[id]; ok {
			return row
		}
		client, found := r.Client(id)
		name := client.Name
		if !found {
			name = "(deleted client)"
		}
		row := &ClientYear{
			ClientID: id, ClientName: name, Kind: string(client.Kind), FY: fy,
			TAN: client.TAN, Duty: client.InYear(fy).Duty(), Findings: []Finding{},
		}
		byClient[id] = row
		order = append(order, id)
		return row
	}

	for _, bill := range r.Bills() {
		if bill.FY != fy {
			continue
		}
		row := get(bill.ClientID)
		row.Bills++
		row.Billed += bill.InvoiceTotal
		row.Fees += bill.TDS.FeesThisBill
		row.GSTClientPays += bill.GSTClientPays
		row.Received += bill.Received
		row.ExpectedTDS += bill.TDS.Amount
		row.WithheldTDS += bill.TDSWithheld
		if bill.Balance > 0 {
			row.Outstanding += bill.Balance
		}
	}

	// Receipts on account belong to the client's year even where no bill was
	// named, because the money and the deduction are real.
	for _, rec := range r.Receipts {
		if rec.InvoiceID != "" {
			continue
		}
		recFY, err := FinancialYear(rec.Date)
		if err != nil || recFY != fy {
			continue
		}
		row := get(rec.ClientID)
		row.Received += rec.Amount
		row.WithheldTDS += rec.TDSWithheld
		row.Findings = append(row.Findings, Finding{"warn",
			fmt.Sprintf("%s arrived on account, against no particular bill. Link it to one so the bill shows as settled.", rec.Amount), ""})
	}

	// The statement: match each line to a client by TAN, then by name.
	sources := map[string]string{}
	for _, line := range r.Statement {
		if line.FY != fy {
			continue
		}
		id, ok := r.matchDeductor(line)
		if !ok {
			out.Unmatched = append(out.Unmatched, line)
			continue
		}
		row := get(id)
		row.StatementRows++
		if had, ok := sources[id]; ok && had != line.Source {
			row.Findings = append(row.Findings, Finding{"warn",
				fmt.Sprintf("The lines for this client come partly from %s and partly from the AIS. Both report the same deductions, so a deduction may be counted twice here and hide a missing credit. Keep one of the two.", law.Statement), ""})
		}
		sources[id] = line.Source
		row.StatementTDS += line.TaxDeducted
		row.StatementPaid += line.AmountPaid
	}

	for _, id := range order {
		row := byClient[id]
		row.MissingCredit = row.WithheldTDS - row.StatementTDS
		if row.MissingCredit < 0 {
			row.MissingCredit = 0
		}
		diagnose(row, law)
		out.Clients = append(out.Clients, *row)

		out.Totals.Bills += row.Bills
		out.Totals.Billed += row.Billed
		out.Totals.Fees += row.Fees
		out.Totals.GSTClientPays += row.GSTClientPays
		out.Totals.Received += row.Received
		out.Totals.ExpectedTDS += row.ExpectedTDS
		out.Totals.WithheldTDS += row.WithheldTDS
		out.Totals.StatementTDS += row.StatementTDS
		out.Totals.StatementPaid += row.StatementPaid
		out.Totals.Outstanding += row.Outstanding
		out.Totals.MissingCredit += row.MissingCredit
		out.Totals.StatementRows += row.StatementRows
	}
	slices.SortStableFunc(out.Clients, func(a, b ClientYear) int {
		if a.MissingCredit != b.MissingCredit {
			return int(b.MissingCredit - a.MissingCredit)
		}
		return strings.Compare(strings.ToLower(a.ClientName), strings.ToLower(b.ClientName))
	})

	out.Totals.Findings = []Finding{}
	if out.Totals.GSTClientPays > 0 {
		out.Notes = append(out.Notes, Finding{"ok",
			fmt.Sprintf("%s of GST on your %s bills is payable by your clients under reverse charge. You charged none of it and you owe none of it. Each client pays its own share direct, and claims the credit for it.", out.Totals.GSTClientPays, fy),
			"Notification No. 13/2017-Central Tax (Rate), Sl. No. 2; CGST Act 2017, s. 9(3)"})
	}
	if out.Totals.MissingCredit > 0 {
		out.Notes = append(out.Notes, Finding{"bad",
			fmt.Sprintf("%s was deducted from your fees in %s but has not appeared as a credit in your %s or AIS. Until it does you cannot claim it against your own tax. Chase each client below for its %s and the challan details.", out.Totals.MissingCredit, fy, law.Statement, law.Certificate),
			law.Act + ", " + law.CreditRule + "; s. " + law.CertificateSection})
	}
	if len(out.Unmatched) > 0 {
		var sum Paise
		for _, line := range out.Unmatched {
			sum += line.AmountPaid
		}
		out.Notes = append(out.Notes, Finding{"warn",
			fmt.Sprintf("%d statement line(s) totalling %s come from a deductor that matches no client in your book. Either a client's TAN is not recorded, or somebody has reported paying you money you have not billed. Both need looking at before you file.", len(out.Unmatched), sum), ""})
	}
	if out.Totals.Outstanding > 0 {
		out.Notes = append(out.Notes, Finding{"warn",
			fmt.Sprintf("%s of %s billing is still outstanding.", out.Totals.Outstanding, fy), ""})
	}
	return out
}

// matchDeductor finds the client a statement line belongs to: by TAN where the
// client's TAN is recorded, otherwise by name. Name matching is deliberately
// cautious — it needs one name to contain the other after punctuation and the
// usual company words are taken out — because a wrong match hides a real gap.
func (r *Register) matchDeductor(line StatementRow) (string, bool) {
	if line.DeductorTAN != "" {
		for _, c := range r.Clients {
			if c.TAN != "" && c.TAN == line.DeductorTAN {
				return c.ID, true
			}
		}
	}
	want := simplifyName(line.DeductorName)
	if want == "" {
		return "", false
	}
	matches := []string{}
	for _, c := range r.Clients {
		// A client with its own TAN recorded is matched by TAN only: if the
		// TAN did not match, this is not that client.
		if c.TAN != "" && line.DeductorTAN != "" {
			continue
		}
		have := simplifyName(c.Name)
		if have == "" {
			continue
		}
		if have == want || strings.Contains(have, want) || strings.Contains(want, have) {
			matches = append(matches, c.ID)
		}
	}
	if len(matches) == 1 {
		return matches[0], true
	}
	return "", false
}

var nameNoise = []string{
	"private limited", "pvt ltd", "pvt limited", "private ltd", "limited", "ltd",
	"llp", "llc", "and company", "and co", "co", "india", "the",
}

// simplifyName reduces a party name to something two spellings of the same
// company agree on: lower case, letters and digits only, and without the words
// that carry no identity.
func simplifyName(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.ReplaceAll(s, "&", " and ")
	var b strings.Builder
	for _, ch := range s {
		switch {
		case ch >= 'a' && ch <= 'z', ch >= '0' && ch <= '9':
			b.WriteRune(ch)
		default:
			b.WriteByte(' ')
		}
	}
	words := strings.Fields(b.String())
	kept := make([]string, 0, len(words))
	for i := 0; i < len(words); i++ {
		dropped := false
		for _, noise := range nameNoise {
			parts := strings.Fields(noise)
			if len(parts) > len(words)-i {
				continue
			}
			if slices.Equal(words[i:i+len(parts)], parts) {
				i += len(parts) - 1
				dropped = true
				break
			}
		}
		if !dropped {
			kept = append(kept, words[i])
		}
	}
	return strings.Join(kept, " ")
}

// diagnose writes the findings for one client's year. The order matters: the
// first thing an advocate should read is the money that is missing.
func diagnose(row *ClientYear, law TDSLaw) {
	if row.MissingCredit > 0 {
		switch {
		case row.StatementRows == 0:
			row.Findings = append(row.Findings, Finding{"bad",
				fmt.Sprintf("%s was deducted from your fees and nothing at all appears in your %s for this client. Either the statement has not been filed for the quarter yet, or your PAN was quoted wrongly. Ask for the %s: it carries the challan number and the PAN the client used.", row.WithheldTDS, law.Statement, law.Certificate),
				law.Rule(law.CertificateSection)})
		default:
			row.Findings = append(row.Findings, Finding{"bad",
				fmt.Sprintf("Deducted %s, credited %s: %s is missing. Tax deducted but not deposited is not a credit you can claim, so this is money out of your pocket until the client fixes it.", row.WithheldTDS, row.StatementTDS, row.MissingCredit),
				law.Act + ", " + law.CreditRule + "; s. " + law.DefaultSection})
		}
	}
	if row.StatementTDS > row.WithheldTDS {
		row.Findings = append(row.Findings, Finding{"warn",
			fmt.Sprintf("Your %s shows %s of credit from this client against the %s your receipts record. Either a payment is not in your book, or the client has reported a deduction on money it has not paid you. Reconcile before you claim the extra.", law.Statement, row.StatementTDS, row.WithheldTDS), ""})
	}
	if row.ExpectedTDS > 0 && row.WithheldTDS == 0 && row.Received > 0 {
		text := fmt.Sprintf("%s should have been deducted on the year's fees but your receipts record no deduction at all. If the client paid you gross, the tax is yours to pay as advance tax and no credit will appear.", row.ExpectedTDS)
		if row.Duty != DutyBound {
			text = fmt.Sprintf("The tool expected %s to be deducted, but your receipts record no deduction at all. An individual, proprietor or HUF with last year's turnover not above %s does not have to deduct: record who pays in the client's details. If nothing was deducted, the tax is yours to pay as advance tax.", row.ExpectedTDS, smallPayerLimits)
		}
		row.Findings = append(row.Findings, Finding{"warn", text, law.Rule(law.Section)})
	}
	if row.WithheldTDS > 0 && (row.WithheldTDS-row.ExpectedTDS).Abs() > Rupees(10) {
		row.Findings = append(row.Findings, Finding{"warn",
			fmt.Sprintf("The year's deductions come to %s against %s expected under the section. Check whether the client deducted on the gross bill including disbursements, or at a rate of its own.", row.WithheldTDS, row.ExpectedTDS),
			law.Rule(law.Section)})
	}
	if row.StatementPaid > 0 && (row.StatementPaid-row.Fees).Abs() > Rupees(100) {
		row.Findings = append(row.Findings, Finding{"warn",
			fmt.Sprintf("The statement says this client paid you %s; your bills to it come to %s of fees. A gap either way is worth explaining before you file: unbilled work, a bill in the wrong year, or the client reporting the gross including disbursements.", row.StatementPaid, row.Fees), ""})
	}
	if row.Outstanding > 0 {
		row.Findings = append(row.Findings, Finding{"warn",
			fmt.Sprintf("%s of this year's bills to this client is still unpaid.", row.Outstanding), ""})
	}
	if row.TAN == "" && row.ExpectedTDS > 0 {
		row.Findings = append(row.Findings, Finding{"warn",
			fmt.Sprintf("No TAN is recorded for this client, so its %s lines can only be matched by name. Ask for the TAN: it is on every %s and it makes the reconciliation exact.", law.Statement, law.Certificate), ""})
	}
	if len(row.Findings) == 0 {
		row.Findings = append(row.Findings, Finding{"ok", "Books, receipts and " + law.Statement + " agree.", ""})
	}
}
