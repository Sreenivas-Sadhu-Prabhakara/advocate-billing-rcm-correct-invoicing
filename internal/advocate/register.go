package advocate

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Receipt is money that actually arrived against a bill, with what the client
// said it deducted. The two figures together are what the reconciliation
// needs: the bank credit, and the deduction the client claims to have made.
type Receipt struct {
	ID       string `json:"id"`
	ClientID string `json:"clientId"`
	// InvoiceID may be empty for a payment on account, which the tool counts
	// towards the client but against no one bill.
	InvoiceID string `json:"invoiceId"`
	Date      string `json:"date"`
	// Amount is the credit in the bank.
	Amount Paise `json:"amount"`
	// TDSWithheld is what the client says it deducted, from its advice or its
	// TDS certificate. It is not the same thing as the credit in your annual
	// tax statement, which is what it deposited.
	TDSWithheld Paise  `json:"tdsWithheld"`
	Mode        string `json:"mode"`
	Note        string `json:"note"`
}

// StatementRow is one line out of the annual tax statement (Form 168; Form
// 26AS for years up to 2025-26) or the Annual Information Statement, typed in
// or imported from a CSV. These are the only figures in the tool that come
// from outside it.
type StatementRow struct {
	ID string `json:"id"`
	// Source is where the line came from: AIS, or 26AS, which stands for the
	// annual tax statement under either form number.
	Source       string `json:"source"`
	FY           string `json:"fy"`
	Quarter      string `json:"quarter"`
	DeductorTAN  string `json:"deductorTan"`
	DeductorName string `json:"deductorName"`
	Section      string `json:"section"`
	AmountPaid   Paise  `json:"amountPaid"`
	TaxDeducted  Paise  `json:"taxDeducted"`
	Note         string `json:"note"`
}

// Register is everything in the data file.
type Register struct {
	Practice  Practice       `json:"practice"`
	Params    Params         `json:"params"`
	Clients   []Client       `json:"clients"`
	Invoices  []Invoice      `json:"invoices"`
	Receipts  []Receipt      `json:"receipts"`
	Statement []StatementRow `json:"statement"`
}

// New starts an empty book with the shipped defaults.
func New() *Register {
	return &Register{
		Practice:  Practice{Standing: IndividualAdvocate, InvoicePrefix: "ADV"},
		Params:    DefaultParams(),
		Clients:   []Client{},
		Invoices:  []Invoice{},
		Receipts:  []Receipt{},
		Statement: []StatementRow{},
	}
}

// Normalise tidies everything loaded from the file and fills what an older
// version left out, so a file written by an earlier release still opens.
func (r *Register) Normalise() {
	r.Practice.Normalise()
	r.Params.Normalise()
	if r.Clients == nil {
		r.Clients = []Client{}
	}
	if r.Invoices == nil {
		r.Invoices = []Invoice{}
	}
	if r.Receipts == nil {
		r.Receipts = []Receipt{}
	}
	if r.Statement == nil {
		r.Statement = []StatementRow{}
	}
	for i := range r.Clients {
		r.Clients[i].Normalise()
		if r.Clients[i].ID == "" {
			r.Clients[i].ID = newID()
		}
	}
	for i := range r.Invoices {
		r.Invoices[i].Normalise()
		if r.Invoices[i].ID == "" {
			r.Invoices[i].ID = newID()
		}
	}
	for i := range r.Receipts {
		r.Receipts[i].normalise()
		if r.Receipts[i].ID == "" {
			r.Receipts[i].ID = newID()
		}
	}
	for i := range r.Statement {
		r.Statement[i].normalise()
		if r.Statement[i].ID == "" {
			r.Statement[i].ID = newID()
		}
	}
	r.sort()
}

func (r *Register) sort() {
	slices.SortStableFunc(r.Clients, func(a, b Client) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	slices.SortStableFunc(r.Invoices, func(a, b Invoice) int { return compareInvoices(a, b) })
	slices.SortStableFunc(r.Receipts, func(a, b Receipt) int {
		if n := strings.Compare(a.Date, b.Date); n != 0 {
			return n
		}
		return strings.Compare(a.ID, b.ID)
	})
	slices.SortStableFunc(r.Statement, func(a, b StatementRow) int {
		if n := strings.Compare(a.FY, b.FY); n != 0 {
			return n
		}
		if n := strings.Compare(a.Quarter, b.Quarter); n != 0 {
			return n
		}
		return strings.Compare(a.DeductorTAN, b.DeductorTAN)
	})
}

// compareInvoices orders bills the way the year's TDS aggregate has to be
// taken: by date, and within a date by the serial number the advocate gave
// them, so the running total is stable whatever order they were typed in.
func compareInvoices(a, b Invoice) int {
	if n := strings.Compare(a.Date, b.Date); n != 0 {
		return n
	}
	if n := strings.Compare(a.Number, b.Number); n != 0 {
		return n
	}
	return strings.Compare(a.ID, b.ID)
}

func (c *Receipt) normalise() {
	c.Date = strings.TrimSpace(c.Date)
	c.Mode = strings.TrimSpace(c.Mode)
	c.Note = strings.TrimSpace(c.Note)
	c.ClientID = strings.TrimSpace(c.ClientID)
	c.InvoiceID = strings.TrimSpace(c.InvoiceID)
}

func (s *StatementRow) normalise() {
	s.Source = strings.ToUpper(strings.TrimSpace(s.Source))
	if s.Source != "AIS" {
		s.Source = "26AS"
	}
	s.FY = strings.TrimSpace(s.FY)
	s.Quarter = strings.ToUpper(strings.TrimSpace(s.Quarter))
	s.DeductorTAN = strings.ToUpper(strings.TrimSpace(s.DeductorTAN))
	s.DeductorName = strings.TrimSpace(s.DeductorName)
	s.Section = strings.TrimSpace(s.Section)
	s.Note = strings.TrimSpace(s.Note)
}

// ---------- clients ----------

// Client finds one client by id.
func (r *Register) Client(id string) (Client, bool) {
	for _, c := range r.Clients {
		if c.ID == id {
			return c, true
		}
	}
	return Client{}, false
}

// PutClient adds a client or replaces one by id, after validating it.
func (r *Register) PutClient(in Client) (Client, error) { return r.PutClientFrom(in, "") }

// EveryYear is the answer to "from when?" of an advocate correcting a mistake.
const EveryYear = "all"

// PutClientFrom is PutClient where the yearly answers hold from a financial
// year on, or for EveryYear. Blank is refused where new answers would change
// what a bill of an earlier year came to.
func (r *Register) PutClientFrom(in Client, since string) (Client, error) {
	in.Normalise()
	since = strings.TrimSpace(since)
	if since != "" && since != EveryYear && !fyShape(since) {
		return Client{}, fmt.Errorf("%q is not a financial year — write it as 2026-27", since)
	}
	in.Earlier = nil
	if in.ID == "" {
		in.Kind, _ = ParseClientKind(string(in.Kind))
		if !in.DeductsTDS {
			in.DeductsTDS = DefaultDeductsTDS(in.Kind, in.Payer)
		}
	}
	if err := in.Validate(); err != nil {
		return Client{}, err
	}
	if in.asksPayer() && in.Payer == PayerUnknown {
		return Client{}, fmt.Errorf("%s: say who pays for TDS — an individual, proprietor or HUF with last year's turnover not above %s does not have to deduct, everybody else does", in.Name, smallPayerLimits)
	}
	for _, existing := range r.Clients {
		if existing.ID != in.ID && strings.EqualFold(existing.Name, in.Name) {
			return Client{}, fmt.Errorf("there is already a client called %q — give this one a distinguishing name so the two never get confused in a reconciliation", in.Name)
		}
	}
	if in.ID == "" {
		in.ID = newID()
		r.Clients = append(r.Clients, in)
		r.sort()
		return in, nil
	}
	for i := range r.Clients {
		if r.Clients[i].ID == in.ID {
			switch since {
			case EveryYear:
			case "":
				in.Earlier = r.Clients[i].Earlier
				if bills := r.earlierBillsChanged(i, in); len(bills) > 0 {
					return Client{}, fmt.Errorf("%s: these answers would change what earlier bills come to (%s). Say from which year they hold, or that they hold for every year", in.Name, strings.Join(bills, ", "))
				}
			default:
				in.Earlier = r.Clients[i].answersFrom(since)
			}
			r.Clients[i] = in
			r.sort()
			return in, nil
		}
	}
	return Client{}, fmt.Errorf("no client has the id %q", in.ID)
}

// earlierBillsChanged names the bills of past financial years that would come
// to something else if the client at i were replaced.
func (r *Register) earlierBillsChanged(i int, in Client) []string {
	trial := *r
	trial.Clients = slices.Clone(r.Clients)
	trial.Clients[i] = in
	before, after := r.Priced(), trial.Priced()
	names := []string{}
	for n, b := range before {
		a := after[n]
		if b.FY < CurrentFY() && (b.TDS.Amount != a.TDS.Amount || b.Treatment.Charge != a.Treatment.Charge) {
			names = append(names, b.Number)
		}
	}
	return names
}

// RemoveClient deletes a client, refusing while bills or receipts point at it.
func (r *Register) RemoveClient(id string) error {
	for _, inv := range r.Invoices {
		if inv.ClientID == id {
			return fmt.Errorf("this client still has bills on the book — delete or reassign them first")
		}
	}
	for _, rec := range r.Receipts {
		if rec.ClientID == id {
			return fmt.Errorf("this client still has receipts on the book — delete them first")
		}
	}
	for i := range r.Clients {
		if r.Clients[i].ID == id {
			r.Clients = slices.Delete(r.Clients, i, i+1)
			return nil
		}
	}
	return fmt.Errorf("no client has the id %q", id)
}

// ---------- bills ----------

// Invoice finds one bill by id.
func (r *Register) Invoice(id string) (Invoice, bool) {
	for _, inv := range r.Invoices {
		if inv.ID == id {
			return inv, true
		}
	}
	return Invoice{}, false
}

// PutInvoice adds a bill or replaces one by id, after validating it. A bill
// with no number is given the next one in the series.
func (r *Register) PutInvoice(in Invoice) (Invoice, error) {
	in.Normalise()
	if err := in.Validate(); err != nil {
		return Invoice{}, err
	}
	if _, ok := r.Client(in.ClientID); !ok {
		return Invoice{}, fmt.Errorf("no client has the id %q — add the client first", in.ClientID)
	}
	if in.Number == "" {
		next, err := r.NextInvoiceNumber(in.Date)
		if err != nil {
			return Invoice{}, err
		}
		in.Number = next
	}
	for _, existing := range r.Invoices {
		if existing.ID != in.ID && existing.Number != "" && strings.EqualFold(existing.Number, in.Number) {
			return Invoice{}, fmt.Errorf("bill number %q is already used — rule 46 wants a serial number unique for the financial year", in.Number)
		}
	}
	if in.ID == "" {
		in.ID = newID()
		r.Invoices = append(r.Invoices, in)
		r.sort()
		return in, nil
	}
	for i := range r.Invoices {
		if r.Invoices[i].ID == in.ID {
			r.Invoices[i] = in
			r.sort()
			return in, nil
		}
	}
	return Invoice{}, fmt.Errorf("no bill has the id %q", in.ID)
}

// RemoveInvoice deletes a bill, and any receipt that pointed at it loses its
// link but keeps its money, because the money did arrive.
func (r *Register) RemoveInvoice(id string) error {
	for i := range r.Invoices {
		if r.Invoices[i].ID == id {
			r.Invoices = slices.Delete(r.Invoices, i, i+1)
			for j := range r.Receipts {
				if r.Receipts[j].InvoiceID == id {
					r.Receipts[j].InvoiceID = ""
				}
			}
			return nil
		}
	}
	return fmt.Errorf("no bill has the id %q", id)
}

// NextInvoiceNumber is the next serial in the series for the financial year
// the date falls in: prefix, financial year, then a three-digit serial.
func (r *Register) NextInvoiceNumber(date string) (string, error) {
	fy, err := FinancialYear(date)
	if err != nil {
		return "", err
	}
	prefix := r.Practice.InvoicePrefix
	if prefix == "" {
		prefix = "ADV"
	}
	stem := prefix + "/" + fy + "/"
	highest := 0
	for _, inv := range r.Invoices {
		if !strings.HasPrefix(inv.Number, stem) {
			continue
		}
		if n, err := strconv.Atoi(strings.TrimPrefix(inv.Number, stem)); err == nil && n > highest {
			highest = n
		}
	}
	return fmt.Sprintf("%s%03d", stem, highest+1), nil
}

// ---------- receipts ----------

// PutReceipt adds a receipt or replaces one by id.
func (r *Register) PutReceipt(in Receipt) (Receipt, error) {
	in.normalise()
	if _, err := ParseDate(in.Date); err != nil {
		return Receipt{}, err
	}
	if in.Amount < 0 || in.TDSWithheld < 0 {
		return Receipt{}, errNegative
	}
	if in.Amount > MaxEntry || in.TDSWithheld > MaxEntry {
		return Receipt{}, fmt.Errorf("that is larger than this tool handles")
	}
	if in.Amount == 0 && in.TDSWithheld == 0 {
		return Receipt{}, fmt.Errorf("a receipt of nothing says nothing — enter what arrived, or what was deducted, or both")
	}
	if in.InvoiceID != "" {
		inv, ok := r.Invoice(in.InvoiceID)
		if !ok {
			return Receipt{}, fmt.Errorf("no bill has the id %q", in.InvoiceID)
		}
		// A receipt belongs to the bill's client, whatever was typed.
		in.ClientID = inv.ClientID
	}
	if _, ok := r.Client(in.ClientID); !ok {
		return Receipt{}, fmt.Errorf("a receipt needs a client (or a bill, which names one)")
	}
	if in.ID == "" {
		in.ID = newID()
		r.Receipts = append(r.Receipts, in)
		r.sort()
		return in, nil
	}
	for i := range r.Receipts {
		if r.Receipts[i].ID == in.ID {
			r.Receipts[i] = in
			r.sort()
			return in, nil
		}
	}
	return Receipt{}, fmt.Errorf("no receipt has the id %q", in.ID)
}

// RemoveReceipt deletes a receipt.
func (r *Register) RemoveReceipt(id string) error {
	for i := range r.Receipts {
		if r.Receipts[i].ID == id {
			r.Receipts = slices.Delete(r.Receipts, i, i+1)
			return nil
		}
	}
	return fmt.Errorf("no receipt has the id %q", id)
}

// ---------- the annual tax statement ----------

// PutStatementRow adds a statement line or replaces one by id.
func (r *Register) PutStatementRow(in StatementRow) (StatementRow, error) {
	in.normalise()
	if err := in.validate(); err != nil {
		return StatementRow{}, err
	}
	if in.ID == "" {
		in.ID = newID()
		r.Statement = append(r.Statement, in)
		r.sort()
		return in, nil
	}
	for i := range r.Statement {
		if r.Statement[i].ID == in.ID {
			r.Statement[i] = in
			r.sort()
			return in, nil
		}
	}
	return StatementRow{}, fmt.Errorf("no statement line has the id %q", in.ID)
}

func (s StatementRow) validate() error {
	if !fyShape(s.FY) {
		return fmt.Errorf("%q is not a financial year — write it as 2026-27", s.FY)
	}
	if s.Quarter != "" && !slices.Contains([]string{"Q1", "Q2", "Q3", "Q4"}, s.Quarter) {
		return fmt.Errorf("%q is not a quarter — use Q1 to Q4, or leave it blank for a whole year", s.Quarter)
	}
	if _, err := CheckTAN(s.DeductorTAN); err != nil {
		return err
	}
	if s.DeductorTAN == "" && s.DeductorName == "" {
		return fmt.Errorf("a statement line needs the deductor's TAN or at least its name, or it cannot be matched to a client")
	}
	if s.AmountPaid < 0 || s.TaxDeducted < 0 {
		return errNegative
	}
	if s.AmountPaid > MaxEntry || s.TaxDeducted > MaxEntry {
		return fmt.Errorf("that is larger than this tool handles")
	}
	if s.TaxDeducted > s.AmountPaid && s.AmountPaid > 0 {
		return fmt.Errorf("the tax deducted (%s) is more than the amount paid (%s) — check which column you read", s.TaxDeducted, s.AmountPaid)
	}
	return nil
}

func fyShape(fy string) bool {
	if len(fy) != 7 || fy[4] != '-' {
		return false
	}
	start, err := strconv.Atoi(fy[:4])
	if err != nil || start < 2000 || start > 2199 {
		return false
	}
	end, err := strconv.Atoi(fy[5:])
	if err != nil {
		return false
	}
	return end == (start+1)%100
}

// RemoveStatementRow deletes a statement line.
func (r *Register) RemoveStatementRow(id string) error {
	for i := range r.Statement {
		if r.Statement[i].ID == id {
			r.Statement = slices.Delete(r.Statement, i, i+1)
			return nil
		}
	}
	return fmt.Errorf("no statement line has the id %q", id)
}

// ReplaceStatement swaps the whole statement for a fresh download, which is
// the normal way of using it: the statement is reissued, not edited.
func (r *Register) ReplaceStatement(rows []StatementRow) error {
	fresh := make([]StatementRow, 0, len(rows))
	for i := range rows {
		rows[i].normalise()
		if err := rows[i].validate(); err != nil {
			return err
		}
		if rows[i].ID == "" {
			rows[i].ID = newID()
		}
		fresh = append(fresh, rows[i])
	}
	r.Statement = fresh
	r.sort()
	return nil
}

// ---------- the priced book ----------

// Priced is every bill with its figures worked out, in the order the
// year's TDS aggregate has to be taken.
func (r *Register) Priced() []Computed {
	out := make([]Computed, 0, len(r.Invoices))
	// Running aggregate of fees per client per financial year, which is what
	// the threshold is tested against.
	cumulative := map[string]Paise{}
	for _, inv := range r.Invoices {
		client, ok := r.Client(inv.ClientID)
		if !ok {
			client = Client{ID: inv.ClientID, Name: "(deleted client)"}
		}
		fy, _ := FinancialYear(inv.Date)
		key := inv.ClientID + "\n" + fy
		computed := ComputeInvoice(r.Practice, client, r.Params, inv, cumulative[key])
		cumulative[key] = computed.TDS.CumulativeAfter
		out = append(out, computed)
	}
	return out
}

// PricedInvoice is one bill with its figures, priced in the context of the
// whole book so its place in the year's aggregate is right.
func (r *Register) PricedInvoice(id string) (Computed, bool) {
	for _, computed := range r.Priced() {
		if computed.InvoiceID == id {
			return computed, true
		}
	}
	return Computed{}, false
}

// PriorFees is the aggregate of fees to a client earlier in the financial year
// a date falls in, used by the bill checker so a one-off check sits in the
// right place in the year.
func (r *Register) PriorFees(clientID, date string) Paise {
	fy, err := FinancialYear(date)
	if err != nil {
		return 0
	}
	var sum Paise
	for _, computed := range r.Priced() {
		if computed.ClientID != clientID || computed.FY != fy {
			continue
		}
		if computed.Date >= date {
			continue
		}
		sum += computed.TDS.FeesThisBill
	}
	return sum
}

// FinancialYears is every financial year the book has a bill, receipt or
// statement line in, newest first, for the year picker.
func (r *Register) FinancialYears() []string {
	seen := map[string]bool{}
	for _, inv := range r.Invoices {
		if fy, err := FinancialYear(inv.Date); err == nil {
			seen[fy] = true
		}
	}
	for _, rec := range r.Receipts {
		if fy, err := FinancialYear(rec.Date); err == nil {
			seen[fy] = true
		}
	}
	for _, row := range r.Statement {
		if fyShape(row.FY) {
			seen[row.FY] = true
		}
	}
	if len(seen) == 0 {
		if fy, err := FinancialYear(time.Now().Format("2006-01-02")); err == nil {
			seen[fy] = true
		}
	}
	out := make([]string, 0, len(seen))
	for fy := range seen {
		out = append(out, fy)
	}
	slices.Sort(out)
	slices.Reverse(out)
	return out
}

// CurrentFY is the financial year today falls in.
func CurrentFY() string {
	fy, _ := FinancialYear(time.Now().Format("2006-01-02"))
	return fy
}

// Today is today, as the tool writes dates.
func Today() string { return time.Now().Format("2006-01-02") }

// newID makes an opaque id for a row. Random rather than sequential so two
// copies of the file merged by hand do not collide on "7".
func newID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		// crypto/rand does not fail in practice; a time-based fallback keeps
		// the tool usable rather than panicking on somebody's billing day.
		return strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	return hex.EncodeToString(b[:])
}
