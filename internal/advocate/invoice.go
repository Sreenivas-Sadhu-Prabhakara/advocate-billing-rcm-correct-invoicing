package advocate

import (
	"fmt"
	"strings"
	"time"
)

// LineKind separates the three things that can appear on an advocate's bill,
// because GST and TDS treat them differently.
type LineKind string

const (
	// LineFee — professional fees for legal services: drafting, advice,
	// appearance, conference. This is the supply the notifications are about.
	LineFee LineKind = "fee"
	// LineOther — something else billed on the same note, which is not a
	// legal service supplied as an advocate.
	LineOther LineKind = "other"
	// LineDisbursement — money paid on the client's behalf and recovered at
	// cost: court fee, stamp paper, filing fee, process fee, a courier. Under
	// the pure-agent rule this is outside the value of the supply.
	LineDisbursement LineKind = "disbursement"
)

// ParseLineKind reads a line type.
func ParseLineKind(raw string) (LineKind, error) {
	switch LineKind(strings.ToLower(strings.TrimSpace(raw))) {
	case LineFee, "":
		return LineFee, nil
	case LineOther:
		return LineOther, nil
	case LineDisbursement:
		return LineDisbursement, nil
	}
	return "", fmt.Errorf("%q is not a line type: use fee, other or disbursement", raw)
}

// Label describes a LineKind in the words the interface uses.
func (k LineKind) Label() string {
	switch k {
	case LineOther:
		return "other supply (not legal services as an advocate)"
	case LineDisbursement:
		return "disbursement recovered at cost"
	default:
		return "professional fees"
	}
}

// Line is one line of a bill.
type Line struct {
	Kind        LineKind `json:"kind"`
	Description string   `json:"description"`
	Amount      Paise    `json:"amount"`
}

// Invoice is one bill in the book.
type Invoice struct {
	ID       string `json:"id"`
	Number   string `json:"number"`
	Date     string `json:"date"` // YYYY-MM-DD
	ClientID string `json:"clientId"`
	Matter   string `json:"matter"`
	Lines    []Line `json:"lines"`
	// ChargeOverride forces the GST treatment for this one bill — for a client
	// whose circumstances changed mid-matter, or an unsettled case the adviser
	// has now answered. Empty means "work it out from the client".
	ChargeOverride Charge `json:"chargeOverride"`
	Note           string `json:"note"`
}

// Fees totals the professional-fee lines.
func (i Invoice) Fees() Paise { return i.total(LineFee) }

// OtherSupplies totals the lines that are not legal services.
func (i Invoice) OtherSupplies() Paise { return i.total(LineOther) }

// Disbursements totals the money recovered at cost.
func (i Invoice) Disbursements() Paise { return i.total(LineDisbursement) }

func (i Invoice) total(kind LineKind) Paise {
	var sum Paise
	for _, line := range i.Lines {
		if line.Kind == kind {
			sum += line.Amount
		}
	}
	return sum
}

// Normalise tidies a bill and fills the defaults.
func (i *Invoice) Normalise() {
	i.Number = strings.TrimSpace(i.Number)
	i.Date = strings.TrimSpace(i.Date)
	i.Matter = strings.TrimSpace(i.Matter)
	i.Note = strings.TrimSpace(i.Note)
	i.ClientID = strings.TrimSpace(i.ClientID)
	for n := range i.Lines {
		i.Lines[n].Description = strings.TrimSpace(i.Lines[n].Description)
		if kind, err := ParseLineKind(string(i.Lines[n].Kind)); err == nil {
			i.Lines[n].Kind = kind
		} else {
			i.Lines[n].Kind = LineFee
		}
	}
	if i.Lines == nil {
		i.Lines = []Line{}
	}
	switch i.ChargeOverride {
	case RCM, Exempt, Forward, Unsettled:
	default:
		i.ChargeOverride = ""
	}
}

// Validate refuses a bill the tool cannot price.
func (i Invoice) Validate() error {
	if strings.TrimSpace(i.ClientID) == "" {
		return fmt.Errorf("a bill needs a client")
	}
	if _, err := ParseDate(i.Date); err != nil {
		return err
	}
	if len(i.Lines) == 0 {
		return fmt.Errorf("a bill needs at least one line")
	}
	if len(i.Lines) > 100 {
		return fmt.Errorf("%d lines is more than this tool will put on one bill", len(i.Lines))
	}
	var total Paise
	for n, line := range i.Lines {
		if _, err := ParseLineKind(string(line.Kind)); err != nil {
			return fmt.Errorf("line %d: %w", n+1, err)
		}
		if line.Amount < 0 {
			return errNegative
		}
		if line.Amount > MaxEntry {
			return fmt.Errorf("line %d: %s is larger than this tool handles", n+1, line.Amount)
		}
		total += line.Amount
	}
	if total <= 0 {
		return fmt.Errorf("a bill of nothing cannot be issued — put an amount on at least one line")
	}
	return nil
}

// ParseDate accepts YYYY-MM-DD and nothing else, and refuses a date that does
// not exist.
func ParseDate(raw string) (time.Time, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}, fmt.Errorf("a date is needed, as YYYY-MM-DD")
	}
	parsed, err := time.Parse("2006-01-02", s)
	if err != nil {
		return time.Time{}, fmt.Errorf("%q is not a date — write it as YYYY-MM-DD", raw)
	}
	if parsed.Year() < 2000 || parsed.Year() > 2200 {
		return time.Time{}, fmt.Errorf("%q is outside the years this tool works with", raw)
	}
	return parsed, nil
}

// FinancialYear is the Indian financial year a date falls in, written
// "2026-27". April to March.
func FinancialYear(raw string) (string, error) {
	d, err := ParseDate(raw)
	if err != nil {
		return "", err
	}
	start := d.Year()
	if d.Month() < time.April {
		start--
	}
	return fmt.Sprintf("%d-%02d", start, (start+1)%100), nil
}

// Quarter is the income-tax quarter a date falls in, written "Q3", counting
// from April. TDS statements and certificates are quarterly, so the
// reconciliation needs it.
func Quarter(raw string) (string, error) {
	d, err := ParseDate(raw)
	if err != nil {
		return "", err
	}
	q := (int(d.Month()) - int(time.April) + 12) % 12 / 3
	return fmt.Sprintf("Q%d", q+1), nil
}

// TDSResult is the deduction the client should make on a bill, and why.
type TDSResult struct {
	Applies bool `json:"applies"`
	// Section is what the bill quotes: the law's for the bill's date, or the
	// advocate's own text where one is saved in Params.
	Section string `json:"section"`
	// Duty is whether the law obliges this client to deduct at all.
	Duty TDSDuty `json:"duty"`
	// NoPANAmount is the deduction where the advocate's PAN has not reached
	// the client. Zero where nothing is due.
	NoPANAmount Paise `json:"noPanAmount"`
	// Warnings are about the deduction only; they are repeated on the bill.
	Warnings []string `json:"warnings"`
	RateBps  int      `json:"rateBps"`
	// Base is the amount the deduction is computed on for this bill. Where
	// the threshold is crossed by this bill, it is the whole aggregate paid in
	// the year so far, not just this bill.
	Base   Paise `json:"base"`
	Amount Paise `json:"amount"`
	// FeesThisBill is the part of this bill that is fees for professional
	// services, before the aggregate test.
	FeesThisBill     Paise   `json:"feesThisBill"`
	CumulativeBefore Paise   `json:"cumulativeBefore"`
	CumulativeAfter  Paise   `json:"cumulativeAfter"`
	Threshold        Paise   `json:"threshold"`
	CrossesHere      bool    `json:"crossesHere"`
	Reason           string  `json:"reason"`
	Basis            []Basis `json:"basis"`
}

// Computed is a bill with every figure worked out: who pays the GST, what the
// bill says, what the client should deduct, and what should actually arrive.
type Computed struct {
	InvoiceID  string    `json:"invoiceId"`
	Number     string    `json:"number"`
	Date       string    `json:"date"`
	FY         string    `json:"fy"`
	Quarter    string    `json:"quarter"`
	ClientID   string    `json:"clientId"`
	ClientName string    `json:"clientName"`
	Matter     string    `json:"matter"`
	Lines      []Line    `json:"lines"`
	Treatment  Treatment `json:"treatment"`
	// Overridden is true where this bill's treatment came from the bill rather
	// than from the client.
	Overridden bool `json:"overridden"`

	Fees          Paise `json:"fees"`
	OtherSupplies Paise `json:"otherSupplies"`
	Disbursements Paise `json:"disbursements"`
	// Taxable is the value of the supply: fees plus other supplies. A
	// disbursement recovered at cost as a pure agent is not part of it.
	Taxable Paise `json:"taxable"`
	// GSTCharged is the GST on the face of your bill. Under reverse charge and
	// under an exemption it is zero, and that is the whole point of the tool.
	GSTCharged  Paise `json:"gstCharged"`
	CGSTCharged Paise `json:"cgstCharged"`
	SGSTCharged Paise `json:"sgstCharged"`
	// GSTClientPays is what the client pays the government itself under
	// reverse charge. It never reaches your bank account and is shown so the
	// client can be told the figure.
	GSTClientPays Paise `json:"gstClientPays"`
	// InvoiceTotal is the amount on the face of the bill.
	InvoiceTotal Paise `json:"invoiceTotal"`
	// NetReceivable is the invoice total less the TDS the client should
	// deduct: the amount that should actually arrive.
	NetReceivable Paise `json:"netReceivable"`

	TDS      TDSResult `json:"tds"`
	Warnings []string  `json:"warnings"`
}

// ComputeInvoice prices one bill. priorFees is the aggregate of fees already
// credited or paid to this client earlier in the same financial year, which is
// what the TDS threshold is tested against; the register works it out
// and passes it in, so this stays a pure function.
func ComputeInvoice(practice Practice, client Client, p Params, inv Invoice, priorFees Paise) Computed {
	c := Computed{
		InvoiceID:  inv.ID,
		Number:     inv.Number,
		Date:       inv.Date,
		ClientID:   inv.ClientID,
		ClientName: client.Name,
		Matter:     inv.Matter,
		Lines:      inv.Lines,
		Warnings:   []string{},
	}
	if c.Lines == nil {
		c.Lines = []Line{}
	}
	c.FY, _ = FinancialYear(inv.Date)
	c.Quarter, _ = Quarter(inv.Date)
	client = client.InYear(c.FY)

	c.Treatment = Determine(practice, client, p)
	if inv.ChargeOverride != "" && inv.ChargeOverride != c.Treatment.Charge {
		c.Overridden = true
		c.Treatment = overrideCharge(c.Treatment, inv.ChargeOverride, practice, client, p)
	}

	c.Fees = inv.Fees()
	c.OtherSupplies = inv.OtherSupplies()
	c.Disbursements = inv.Disbursements()
	c.Taxable = c.Fees + c.OtherSupplies

	switch c.Treatment.Charge {
	case Forward:
		c.GSTCharged = TaxAt(c.Taxable, c.Treatment.RateBps)
		c.CGSTCharged, c.SGSTCharged = Halves(c.GSTCharged)
	case RCM:
		c.GSTClientPays = TaxAt(c.Taxable, c.Treatment.RateBps)
	}
	c.InvoiceTotal = c.Taxable + c.GSTCharged + c.Disbursements

	c.TDS = computeTDS(practice, client, p, c, priorFees)
	c.Warnings = append(c.Warnings, c.TDS.Warnings...)
	c.NetReceivable = c.InvoiceTotal - c.TDS.Amount

	if c.OtherSupplies > 0 {
		c.Warnings = append(c.Warnings, "This bill has a line that is not legal services supplied as an advocate. Reverse charge under Notification 13/2017 covers legal services only, so that line may be taxable in your own hands. The tool has treated the whole bill the same way; split it on to its own bill if the treatments differ.")
	}
	if c.Disbursements > 0 {
		c.Warnings = append(c.Warnings, "Disbursements are kept out of the value of the supply on the pure-agent footing: recovered at cost, in the client's name, and shown separately on the bill. If you add a mark-up or bill a round sum, it stops being a pure-agent recovery and becomes part of your fee.")
	}
	return c
}

// overrideCharge replaces the treatment for one bill, keeping the paperwork
// consistent with the charge the advocate has chosen and saying plainly that
// the choice was theirs.
func overrideCharge(t Treatment, charge Charge, practice Practice, client Client, p Params) Treatment {
	was := t.Charge
	out := Treatment{RateBps: p.GSTRateBps, Basis: t.Basis, Warnings: t.Warnings, Settled: false}
	switch charge {
	case Exempt:
		out.exempt()
		out.Settled = false
		out.Headline = "Set on this bill to exempt"
	case RCM:
		out.reverseCharge(p)
		out.Settled = false
		out.Headline = "Set on this bill to reverse charge: your client pays the GST, your bill shows none"
	case Forward:
		out.Charge, out.AdvocateChargesGST = Forward, true
		out.WhoPays = "you — set on this bill to forward charge"
		out.Headline = "Set on this bill to forward charge"
	default:
		out.Charge = Unsettled
		out.WhoPays = "not decided"
		out.Headline = "The GST treatment of this bill is marked unsettled"
	}
	out.document(practice, client)
	out.Warnings = append(out.Warnings, fmt.Sprintf("The treatment of this bill was set by hand to %s. Left to the client's details, the tool would have said %s. Keep a note of why on the bill.", charge.Label(), was.Label()))
	return out
}

// computeTDS works out what the client should deduct on this bill.
func computeTDS(practice Practice, client Client, p Params, c Computed, priorFees Paise) TDSResult {
	law := LawOn(c.Date)
	t := TDSResult{
		Section:          law.Quote(),
		Duty:             client.Duty(),
		Threshold:        law.Threshold,
		CumulativeBefore: priorFees,
		Basis:            []Basis{},
		Warnings:         []string{},
	}
	if p.TDSSection != "" {
		t.Section = p.TDSSection
		if !law.sameSection(p.TDSSection) {
			t.Warnings = append(t.Warnings, fmt.Sprintf("This bill quotes section %s because that is saved under Rates & rules. For a bill of this date the section is %s of the %s.", p.TDSSection, law.Quote(), law.Act))
		}
	}
	if p.TDS194JThreshold > 0 {
		t.Threshold = p.TDS194JThreshold
		if t.Threshold != law.Threshold {
			t.Warnings = append(t.Warnings, fmt.Sprintf("The yearly TDS limit used here is %s because that is saved under Rates & rules. For a bill of this date the limit is %s.", t.Threshold, law.Threshold))
		}
	}
	rule := law.Rule(law.Section)

	// The base excludes GST shown separately on the bill, and excludes a
	// pure-agent recovery unless the advocate has said their client deducts on
	// the gross anyway.
	t.FeesThisBill = c.Fees + c.OtherSupplies
	if p.TDSOnDisbursements {
		t.FeesThisBill += c.Disbursements
	}
	t.CumulativeAfter = priorFees + t.FeesThisBill

	// The turnover recorded for GST answers the payer question too, wherever it
	// is above the higher limit or not above the lower one.
	switch {
	case client.Payer == PayerSmall && client.PrevFYTurnover > Rupees(1_00_00_000):
		t.Warnings = append(t.Warnings, fmt.Sprintf("Last year's turnover for this client is recorded as %s, yet it is also recorded as not above %s. If the turnover is right, it has to deduct. Check the client's details.", client.PrevFYTurnover, smallPayerLimits))
	case client.Payer == PayerLarge && client.PrevFYTurnover > 0 && client.PrevFYTurnover <= Rupees(50_00_000):
		t.Warnings = append(t.Warnings, fmt.Sprintf("Last year's turnover for this client is recorded as %s, yet it is also recorded as above %s. If the turnover is right, it does not have to deduct. Check the client's details.", client.PrevFYTurnover, smallPayerLimits))
	}

	if !client.DeductsTDS {
		t.Reason = "This client is recorded as one that does not deduct tax at source."
		text := "The obligation to deduct falls on the person paying the fees. If this client does deduct, turn it on in the client's details."
		if t.Duty == DutyNone {
			if client.Kind == PrivatePerson {
				t.Reason += " An individual or a Hindu undivided family paying for a personal matter is not required to deduct."
			} else {
				t.Reason += fmt.Sprintf(" An individual or a Hindu undivided family is not required to deduct where last year's turnover was not above %s.", smallPayerLimits)
				rule = law.Rule(law.Section) + "; s. " + law.PayerRule
			}
			text += fmt.Sprintf(" Where such a client pays you more than ₹50 lakh in the year, section %s has a deduction of its own, which this tool does not work out.", law.SmallPayerSection)
		}
		if t.Duty == DutyBound {
			t.Warnings = append(t.Warnings, "This client is recorded as one that has to deduct, yet deduction is turned off in its details. Check which is right.")
		}
		t.Basis = append(t.Basis, Basis{rule, text})
		return t
	}

	if t.CumulativeAfter <= t.Threshold {
		t.Reason = fmt.Sprintf("No deduction yet: fees to this client in %s come to %s, which is not above the %s limit for the year.", c.FY, t.CumulativeAfter, t.Threshold)
		t.Basis = append(t.Basis, Basis{
			rule,
			fmt.Sprintf("No deduction is required where the aggregate of fees credited or paid to the payee in the financial year does not exceed the limit. The tool uses %s for this bill, and you can set your own figure under Rates & rules. Check current rules.", t.Threshold),
		})
		return t
	}

	t.Applies = true
	t.CrossesHere = priorFees <= t.Threshold
	t.RateBps = p.TDSRateBps
	if client.TDSRateBps > 0 {
		t.RateBps = client.TDSRateBps
	}

	// The threshold is on the aggregate for the year, so the bill that crosses
	// it carries the deduction on everything paid so far.
	t.Base = t.FeesThisBill
	if t.CrossesHere {
		t.Base = t.CumulativeAfter
		t.Reason = fmt.Sprintf("This bill takes fees for %s past %s, so the deduction is on the whole %s credited in the year, not only on this bill.", c.FY, t.Threshold, t.CumulativeAfter)
	} else {
		t.Reason = fmt.Sprintf("Fees to this client in %s were already past %s, so the deduction is on this bill's %s.", c.FY, t.Threshold, t.FeesThisBill)
	}

	// https://taxguru.in/income-tax/revised-tds-tcs-rate-applicable-wef-14-05-2020.html
	if c.Date >= "2020-05-14" && c.Date <= "2021-03-31" && t.RateBps == 1000 {
		t.Warnings = append(t.Warnings, "From 14 May 2020 to 31 March 2021 the rate was cut from 10% to 7.5%. The tool has used 10% here, so a client that deducted 7.5% then was right.")
	}

	noPANRate := max(t.RateBps, p.TDSNoPANRateBps)
	t.Amount = TaxAt(t.Base, t.RateBps)
	t.NoPANAmount = TaxAt(t.Base, noPANRate)
	if p.RoundTDSToRupee {
		t.Amount = RoundToRupee(t.Amount)
		t.NoPANAmount = RoundToRupee(t.NoPANAmount)
	}

	// The rate turns on the payee's PAN, which is the advocate's. A blank here
	// only says the tool was not told it, so the client's normal deduction
	// stays the expected one and the higher figure is stated beside it.
	if strings.TrimSpace(practice.PAN) == "" {
		t.Warnings = append(t.Warnings, fmt.Sprintf("Your own PAN is not recorded under Your practice. If this client does not have it either, it must deduct %s at %s instead of %s, and only %s would arrive.", t.NoPANAmount, pct(noPANRate), t.Amount, c.InvoiceTotal-t.NoPANAmount))
		t.Basis = append(t.Basis, Basis{
			law.Rule(law.NoPANSection),
			fmt.Sprintf("Where the person being paid does not give a PAN, tax is deducted at the higher of the rate otherwise applicable and %s.", pct(p.TDSNoPANRateBps)),
		})
	}
	switch t.Duty {
	case DutyUnknown:
		if client.asksPayer() {
			t.Warnings = append(t.Warnings, fmt.Sprintf("The tool has assumed this client has to deduct, because nobody has recorded who pays. An individual, proprietor or HUF with last year's turnover not above %s does not: then nothing is due and %s should arrive. Edit the client to settle it.", smallPayerLimits, c.InvoiceTotal))
		}
	case DutyNone:
		text := "This client is recorded as deducting, although an individual or HUF below the turnover limits does not have to. The deduction shown follows what it does."
		if client.Kind == PrivatePerson {
			text = "This client is recorded as deducting. An individual or HUF paying for a personal matter does not have to; a society, a trust or any other body does, even without a business. The deduction shown follows what it does."
		}
		t.Warnings = append(t.Warnings, text)
	}

	t.Basis = append(t.Basis,
		Basis{
			rule,
			fmt.Sprintf("Fees for professional services are liable to deduction at %s. Legal services are professional services for this purpose.", pct(t.RateBps)),
		},
		Basis{
			"CBDT Circular No. 23/2017 (issued under the 1961 Act)",
			"Tax is deducted on the amount excluding the GST on services where GST is shown separately. Under reverse charge no GST is on your bill at all, so the deduction falls on the whole fee.",
		},
	)
	if c.Disbursements > 0 && !p.TDSOnDisbursements {
		t.Basis = append(t.Basis, Basis{
			"CGST Rules 2017, r. 33; " + rule,
			fmt.Sprintf("%s of court fees and other disbursements recovered at cost is not fees for professional services, so it is left out of the deduction. If your client deducts on the gross anyway, turn that on under Rates and rules so the expected figure matches what you actually receive.", c.Disbursements),
		})
	}
	return t
}

// Finding is one thing right or wrong with a bill somebody already issued.
type Finding struct {
	Level string `json:"level"` // "bad", "warn" or "ok"
	Text  string `json:"text"`
	Rule  string `json:"rule"`
}

// CheckInput is a bill as it was actually drawn, typed in to be checked.
type CheckInput struct {
	ClientID      string `json:"clientId"`
	Date          string `json:"date"`
	Fees          Paise  `json:"fees"`
	Disbursements Paise  `json:"disbursements"`
	GSTShown      Paise  `json:"gstShown"`
	TDSShown      Paise  `json:"tdsShown"`
	Received      Paise  `json:"received"`
	PriorFees     Paise  `json:"priorFees"`
}

// CheckVerdict is what the tool makes of it.
type CheckVerdict struct {
	OK          bool      `json:"ok"`
	Treatment   Treatment `json:"treatment"`
	ExpectedGST Paise     `json:"expectedGst"`
	ExpectedTDS Paise     `json:"expectedTds"`
	ExpectedNet Paise     `json:"expectedNet"`
	Findings    []Finding `json:"findings"`
}

// CheckBill recomputes a bill from the client's details and says where what
// was charged differs from what should have been. This is the audit of last
// year's billing: the error it is looking for is GST charged on a bill that
// was under reverse charge, which leaves the advocate holding tax they
// collected and owe.
func CheckBill(practice Practice, client Client, p Params, in CheckInput) CheckVerdict {
	v := CheckVerdict{Findings: []Finding{}}

	inv := Invoice{Date: in.Date, ClientID: client.ID, Lines: []Line{{Kind: LineFee, Amount: in.Fees}}}
	if in.Disbursements > 0 {
		inv.Lines = append(inv.Lines, Line{Kind: LineDisbursement, Amount: in.Disbursements})
	}
	computed := ComputeInvoice(practice, client, p, inv, in.PriorFees)

	v.Treatment = computed.Treatment
	v.ExpectedGST = computed.GSTCharged
	v.ExpectedTDS = computed.TDS.Amount
	v.ExpectedNet = computed.NetReceivable

	switch {
	case in.GSTShown > 0 && !computed.Treatment.AdvocateChargesGST && computed.Treatment.Charge == RCM:
		v.Findings = append(v.Findings, Finding{"bad",
			fmt.Sprintf("%s of GST was charged on a bill that was under reverse charge. The client should have paid that tax to the government itself. You collected tax you were not entitled to collect and now owe it: tax collected is payable to the government whether or not it was properly collected. Issue a credit note and tell the client, which also lets it claim the credit properly.", in.GSTShown),
			"Notification No. 13/2017-Central Tax (Rate), Sl. No. 2; CGST Act 2017, s. 76"})
	case in.GSTShown > 0 && computed.Treatment.Charge == Exempt:
		v.Findings = append(v.Findings, Finding{"bad",
			fmt.Sprintf("%s of GST was charged on an exempt bill. No GST was payable by anyone. Issue a credit note and refund it.", in.GSTShown),
			"Notification No. 12/2017-Central Tax (Rate), Sl. No. 45; CGST Act 2017, s. 76"})
	case in.GSTShown == 0 && computed.Treatment.Charge == Forward:
		v.Findings = append(v.Findings, Finding{"bad",
			fmt.Sprintf("No GST was charged, but this bill is set to forward charge, where you charge the %s and pay it. %s is missing from the bill and is still your liability.", pct(computed.Treatment.RateBps), computed.GSTCharged),
			"CGST Act 2017, s. 9(1)"})
	case in.GSTShown != computed.GSTCharged:
		v.Findings = append(v.Findings, Finding{"bad",
			fmt.Sprintf("The bill shows %s of GST; the treatment gives %s.", in.GSTShown, computed.GSTCharged),
			"Notification No. 12/2017 and 13/2017-Central Tax (Rate)"})
	default:
		v.Findings = append(v.Findings, Finding{"ok",
			fmt.Sprintf("The GST on the bill is right: %s. Who pays: %s.", in.GSTShown, computed.Treatment.WhoPays),
			SummariseBasis(computed.Treatment.Basis)})
	}

	if computed.Treatment.Charge == RCM {
		v.Findings = append(v.Findings, Finding{"warn",
			fmt.Sprintf("The client's own liability on this bill is %s, which it pays to the government direct. Make sure the bill said so in words: without the statement the client's accounts team may not know to pay it, and may not claim the credit.", computed.GSTClientPays),
			"CGST Rules 2017, r. 46"})
	}

	law := LawOn(in.Date)
	tdsRule := law.Rule(law.Section)
	for _, text := range computed.TDS.Warnings {
		v.Findings = append(v.Findings, Finding{"warn", text, ""})
	}
	switch {
	case in.TDSShown == 0 && computed.TDS.Amount > 0 && computed.TDS.Duty != DutyBound:
		v.Findings = append(v.Findings, Finding{"warn",
			fmt.Sprintf("No tax was deducted. The tool expected %s only because of how this client is recorded: if it does not have to deduct, it did nothing wrong. Either way nothing will appear in your %s for this bill and the tax on the fee is yours to pay as advance tax.", computed.TDS.Amount, law.Statement),
			law.Rule(law.PayerRule)})
	case in.TDSShown == 0 && computed.TDS.Amount > 0:
		v.Findings = append(v.Findings, Finding{"warn",
			fmt.Sprintf("No tax was deducted, but %s was due under section %s on this bill. Either the client paid you gross — in which case the tax is yours to pay as advance tax, and nothing will appear in your %s — or it deducted later. Check what arrived.", computed.TDS.Amount, computed.TDS.Section, law.Statement),
			tdsRule})
	case in.TDSShown > 0 && in.TDSShown == computed.TDS.NoPANAmount && in.TDSShown != computed.TDS.Amount:
		v.Findings = append(v.Findings, Finding{"warn",
			fmt.Sprintf("The deduction was %s, which is what a client deducts when it does not have your PAN; with it, %s was due. Send the client your PAN and ask it to correct its return, or the credit will not reach you.", in.TDSShown, computed.TDS.Amount),
			law.Rule(law.NoPANSection)})
	case in.TDSShown > 0 && computed.TDS.Amount == 0:
		v.Findings = append(v.Findings, Finding{"warn",
			fmt.Sprintf("%s was deducted, but on the tool's reading nothing was due: %s", in.TDSShown, computed.TDS.Reason),
			tdsRule})
	case (in.TDSShown - computed.TDS.Amount).Abs() > Rupees(1):
		v.Findings = append(v.Findings, Finding{"warn",
			fmt.Sprintf("The deduction was %s; the tool expected %s at %s. A lower-deduction certificate, a different view of the year's aggregate, or a deduction on the gross including disbursements would explain it.", in.TDSShown, computed.TDS.Amount, pct(computed.TDS.RateBps)),
			tdsRule})
	case computed.TDS.Amount > 0:
		v.Findings = append(v.Findings, Finding{"ok",
			fmt.Sprintf("The deduction of %s matches section %s at %s.", in.TDSShown, computed.TDS.Section, pct(computed.TDS.RateBps)),
			tdsRule})
	}

	if in.Received > 0 {
		expected := in.Fees + in.Disbursements + in.GSTShown - in.TDSShown
		switch {
		case in.Received == expected:
			v.Findings = append(v.Findings, Finding{"ok",
				fmt.Sprintf("%s arrived, which is exactly the bill less the deduction.", in.Received), ""})
		case in.Received < expected:
			v.Findings = append(v.Findings, Finding{"warn",
				fmt.Sprintf("%s arrived against %s expected after the deduction: %s short. Look for a further deduction the client did not tell you about, a bank charge, or a part payment.", in.Received, expected, expected-in.Received), ""})
		default:
			v.Findings = append(v.Findings, Finding{"warn",
				fmt.Sprintf("%s arrived against %s expected: %s more. If the client paid the GST to you as well, it is tax you now owe; if it paid without deducting, the tax is yours to pay.", in.Received, expected, in.Received-expected), ""})
		}
	}

	v.OK = true
	for _, f := range v.Findings {
		if f.Level == "bad" {
			v.OK = false
		}
	}
	return v
}
