package advocate

import (
	"fmt"
	"regexp"
	"strings"
)

// Standing is what the supplier of the legal service is. The reverse-charge
// entry covers an individual advocate, a senior advocate and a firm of
// advocates alike; the exemption entry treats a senior advocate separately,
// which is why the tool needs to know.
type Standing string

const (
	// IndividualAdvocate — an advocate practising on their own account.
	IndividualAdvocate Standing = "individual"
	// SeniorAdvocate — an advocate designated senior under the Advocates Act.
	SeniorAdvocate Standing = "senior"
	// FirmOfAdvocates — a partnership firm or LLP of advocates.
	FirmOfAdvocates Standing = "firm"
)

// ParseStanding reads the supplier's standing.
func ParseStanding(raw string) (Standing, error) {
	switch Standing(strings.ToLower(strings.TrimSpace(raw))) {
	case IndividualAdvocate, "":
		return IndividualAdvocate, nil
	case SeniorAdvocate:
		return SeniorAdvocate, nil
	case FirmOfAdvocates:
		return FirmOfAdvocates, nil
	}
	return "", fmt.Errorf("%q is not a standing: use individual, senior or firm", raw)
}

// Label describes a Standing in the words the interface uses.
func (s Standing) Label() string {
	switch s {
	case SeniorAdvocate:
		return "senior advocate"
	case FirmOfAdvocates:
		return "firm of advocates"
	default:
		return "individual advocate"
	}
}

// Practice is the advocate or firm issuing the invoices: the owner of the
// data file.
type Practice struct {
	Name     string   `json:"name"`
	Standing Standing `json:"standing"`
	PAN      string   `json:"pan"`
	// A GSTIN only if the practice is in fact registered. Most are not, and
	// do not need to be: see Registration below.
	GSTIN string `json:"gstin"`
	// Bar enrolment number, printed on the invoice as the advocate's own
	// reference. The tool neither checks nor uses it.
	Enrolment string `json:"enrolment"`
	State     string `json:"state"`
	Address   string `json:"address"`
	// Receipts in the year from supplies that are neither exempt nor under
	// reverse charge — training, writing, anything billed under forward
	// charge. This is what can put the practice over the registration
	// threshold.
	ForwardChargeTurnover Paise `json:"forwardChargeTurnover"`
	// Invoice numbering: a prefix and the next serial. Rule 46 wants a
	// consecutive serial number unique for the financial year.
	InvoicePrefix string `json:"invoicePrefix"`
}

// ClientKind is what the client is, which is what decides who pays the GST.
//
// "Business entity" is the phrase the notifications use: any person carrying
// out business. A person suing over a family property is not one; the same
// person's shop is.
type ClientKind string

const (
	// PrivatePerson — an individual or family in a personal matter: not a
	// business entity.
	PrivatePerson ClientKind = "private"
	// BusinessEntity — a company, firm, LLP, proprietorship, society or trust
	// carrying out business.
	BusinessEntity ClientKind = "business"
	// AdvocateClient — another advocate or a firm of advocates, instructing
	// you on a matter in their own practice.
	AdvocateClient ClientKind = "advocate"
	// GovernmentClient — the Government, a local authority or a governmental
	// authority.
	GovernmentBody ClientKind = "government"
	// ForeignClient — a client located outside India.
	ForeignClient ClientKind = "foreign"
)

// ParseClientKind reads what sort of client this is.
func ParseClientKind(raw string) (ClientKind, error) {
	switch ClientKind(strings.ToLower(strings.TrimSpace(raw))) {
	case PrivatePerson, "":
		return PrivatePerson, nil
	case BusinessEntity:
		return BusinessEntity, nil
	case AdvocateClient:
		return AdvocateClient, nil
	case GovernmentBody:
		return GovernmentBody, nil
	case ForeignClient:
		return ForeignClient, nil
	}
	return "", fmt.Errorf("%q is not a client type: use private, business, advocate, government or foreign", raw)
}

// Label describes a ClientKind in the words the interface uses.
func (k ClientKind) Label() string {
	switch k {
	case BusinessEntity:
		return "business entity"
	case AdvocateClient:
		return "advocate or firm of advocates"
	case GovernmentBody:
		return "Government, local authority or governmental authority"
	case ForeignClient:
		return "client outside India"
	default:
		return "private person (not a business entity)"
	}
}

// Payer is what the client is for income tax, which is a different question
// from what it is for GST: a small proprietor is a business entity, and yet
// has no duty to deduct.
type Payer string

const (
	// PayerUnknown — not recorded. Clients saved before the tool asked.
	PayerUnknown Payer = ""
	// PayerEntity — anybody but an individual or HUF: always deducts.
	PayerEntity Payer = "entity"
	// PayerLarge — an individual or HUF above the turnover limits: deducts.
	PayerLarge Payer = "large"
	// PayerSmall — an individual or HUF not above them: does not deduct.
	PayerSmall Payer = "small"
)

// ParsePayer reads what the client is for income tax.
func ParsePayer(raw string) (Payer, error) {
	switch p := Payer(strings.ToLower(strings.TrimSpace(raw))); p {
	case PayerUnknown, PayerEntity, PayerLarge, PayerSmall:
		return p, nil
	}
	return "", fmt.Errorf("%q is not a payer type: use entity, large or small", raw)
}

// Label describes a Payer in the words the interface uses.
func (p Payer) Label() string {
	switch p {
	case PayerEntity:
		return "company, firm, other body: deducts"
	case PayerLarge:
		return "individual or HUF above limit: deducts"
	case PayerSmall:
		return "individual or HUF below limit: no TDS"
	}
	return "not recorded — choose one"
}

// Client is one client in the book.
type Client struct {
	ID   string     `json:"id"`
	Name string     `json:"name"`
	Kind ClientKind `json:"kind"`
	// Aggregate turnover of the preceding financial year, as the client has
	// told you. It decides whether a business entity is above the
	// small-business threshold, which decides whether reverse charge applies
	// at all.
	PrevFYTurnover Paise `json:"prevFyTurnover"`
	// The client said its turnover is above the threshold without giving a
	// figure. Treated the same as a figure above it.
	AboveThreshold bool   `json:"aboveThreshold"`
	GSTIN          string `json:"gstin"`
	PAN            string `json:"pan"`
	// TAN of the deductor, as it appears in the annual tax statement. This is the key the
	// reconciliation matches on, so it is worth asking for.
	TAN string `json:"tan"`
	// Payer is asked of a business or an advocate, because an individual or HUF
	// has to deduct only above a turnover of its own.
	Payer Payer `json:"payer,omitempty"`
	// Does this client deduct TDS? The default follows the client type and the
	// payer type, and is editable per client.
	DeductsTDS bool `json:"deductsTds"`
	// The client has a lower-deduction certificate or deducts at a rate of its
	// own. Zero means use the rate in Params.
	TDSRateBps int    `json:"tdsRateBps"`
	Note       string `json:"note"`
	// Earlier are the answers that held before the ones above, oldest first.
	Earlier []YearlyAnswers `json:"earlier,omitempty"`
}

// YearlyAnswers are the facts the law tests afresh each financial year: a
// client below the turnover limit this year may have been above it last year,
// and last year's bills go by last year's answer.
type YearlyAnswers struct {
	// Until is the first financial year they no longer hold for, "2026-27".
	Until          string `json:"until"`
	Payer          Payer  `json:"payer"`
	DeductsTDS     bool   `json:"deductsTds"`
	TDSRateBps     int    `json:"tdsRateBps"`
	PrevFYTurnover Paise  `json:"prevFyTurnover"`
	AboveThreshold bool   `json:"aboveThreshold"`
}

func (c Client) yearly(until string) YearlyAnswers {
	return YearlyAnswers{until, c.Payer, c.DeductsTDS, c.TDSRateBps, c.PrevFYTurnover, c.AboveThreshold}
}

// InYear is the client with the answers that held in a financial year.
func (c Client) InYear(fy string) Client {
	for _, e := range c.Earlier {
		if fy < e.Until {
			c.Payer, c.DeductsTDS, c.TDSRateBps = e.Payer, e.DeductsTDS, e.TDSRateBps
			c.PrevFYTurnover, c.AboveThreshold = e.PrevFYTurnover, e.AboveThreshold
			break
		}
	}
	return c
}

// answersFrom is the history of a client whose answers change from a financial
// year on: the years before it keep what held then.
func (c Client) answersFrom(fy string) []YearlyAnswers {
	held, kept := c.yearly(fy), []YearlyAnswers{}
	for _, e := range c.Earlier {
		if e.Until >= fy {
			held = e
			held.Until = fy
			break
		}
		kept = append(kept, e)
	}
	return append(kept, held)
}

var (
	gstinShape = regexp.MustCompile(`^[0-9]{2}[A-Z]{5}[0-9]{4}[A-Z][1-9A-Z]Z[0-9A-Z]$`)
	panShape   = regexp.MustCompile(`^[A-Z]{5}[0-9]{4}[A-Z]$`)
	tanShape   = regexp.MustCompile(`^[A-Z]{4}[0-9]{5}[A-Z]$`)
)

const gstinAlphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ"

// CheckGSTIN accepts an empty value (unregistered, or not typed yet) or a
// fifteen-character GSTIN whose shape and check character are right. It does
// not, and cannot, say that the GSTIN is registered: this tool is offline.
func CheckGSTIN(raw string) (string, error) {
	g := strings.ToUpper(strings.TrimSpace(raw))
	if g == "" {
		return "", nil
	}
	if !gstinShape.MatchString(g) {
		return "", fmt.Errorf("%q is not shaped like a GSTIN (2-digit state code, 10-character PAN, entity number, Z, check character)", raw)
	}
	sum := 0
	for i := 0; i < 14; i++ {
		v := strings.IndexByte(gstinAlphabet, g[i])
		product := v * (1 + i%2)
		sum += product/36 + product%36
	}
	want := gstinAlphabet[(36-sum%36)%36]
	if g[14] != want {
		return "", fmt.Errorf("%q has the wrong check character — look for a mistyped letter or digit", raw)
	}
	return g, nil
}

// CheckPAN accepts an empty value or a ten-character PAN of the right shape.
// PAN has no published check digit, so the shape is all that can be verified
// offline — and a right-shaped PAN can still belong to nobody.
func CheckPAN(raw string) (string, error) {
	p := strings.ToUpper(strings.TrimSpace(raw))
	if p == "" {
		return "", nil
	}
	if !panShape.MatchString(p) {
		return "", fmt.Errorf("%q is not shaped like a PAN (five letters, four digits, one letter)", raw)
	}
	return p, nil
}

// CheckTAN accepts an empty value or a ten-character TAN of the right shape.
func CheckTAN(raw string) (string, error) {
	t := strings.ToUpper(strings.TrimSpace(raw))
	if t == "" {
		return "", nil
	}
	if !tanShape.MatchString(t) {
		return "", fmt.Errorf("%q is not shaped like a TAN (four letters, five digits, one letter)", raw)
	}
	return t, nil
}

// panHolderNames the kind of taxpayer the fourth character of a PAN stands
// for, where that character is one of the ones the tool recognises. It is a
// hint for the person filling in the form, never a decision: the tool asks
// what the client is and uses the answer.
func panHolderNames(pan string) (string, bool) {
	if len(pan) < 4 {
		return "", false
	}
	switch pan[3] {
	case 'P':
		return "an individual", true
	case 'C':
		return "a company", true
	case 'F':
		return "a firm or LLP", true
	case 'H':
		return "a Hindu undivided family", true
	case 'A':
		return "an association of persons", true
	case 'T':
		return "a trust", true
	case 'B':
		return "a body of individuals", true
	case 'L':
		return "a local authority", true
	case 'G':
		return "a government body", true
	case 'J':
		return "an artificial juridical person", true
	}
	return "", false
}

// PANHint reads the client's PAN and says, in a sentence, what the fourth
// character suggests the client is — and whether that sits oddly with the
// client type chosen. An empty PAN or an unrecognised character gives no hint.
func PANHint(c Client) string {
	pan, err := CheckPAN(c.PAN)
	if err != nil || pan == "" {
		return ""
	}
	what, known := panHolderNames(pan)
	if !known {
		return ""
	}
	person := pan[3] == 'P' || pan[3] == 'H'
	odd := c.Kind == PrivatePerson && !person
	if c.asksPayer() && ((c.Payer == PayerEntity && person) || ((c.Payer == PayerSmall || c.Payer == PayerLarge) && !person)) {
		return fmt.Sprintf("The PAN says %s, but for TDS this client is recorded as: %s. One of the two is wrong, and it changes whether tax is deducted.", what, c.Payer.Label())
	}
	if c.Kind == BusinessEntity && person && c.Payer == PayerUnknown {
		return fmt.Sprintf("The PAN says %s. A proprietor's or a family's business is still a business entity for GST, but for TDS it deducts only above a turnover limit: choose who pays in this client's details.", what)
	}
	if odd {
		return fmt.Sprintf("The PAN says %s, but this client is recorded as %s. If it carries on business, that is wrong and changes who pays the GST. With or without a business, it has to deduct tax: only an individual or HUF paying for a personal matter does not.", what, c.Kind.Label())
	}
	return fmt.Sprintf("The PAN says %s.", what)
}

// Normalise tidies a practice and fills the defaults.
func (p *Practice) Normalise() {
	p.Name = strings.TrimSpace(p.Name)
	p.Enrolment = strings.TrimSpace(p.Enrolment)
	p.State = strings.TrimSpace(p.State)
	p.Address = strings.TrimSpace(p.Address)
	p.PAN = strings.ToUpper(strings.TrimSpace(p.PAN))
	p.GSTIN = strings.ToUpper(strings.TrimSpace(p.GSTIN))
	p.InvoicePrefix = strings.TrimSpace(p.InvoicePrefix)
	if standing, err := ParseStanding(string(p.Standing)); err == nil {
		p.Standing = standing
	} else {
		p.Standing = IndividualAdvocate
	}
}

// Validate refuses a practice the rules cannot work with.
func (p Practice) Validate() error {
	if _, err := ParseStanding(string(p.Standing)); err != nil {
		return err
	}
	if _, err := CheckPAN(p.PAN); err != nil {
		return fmt.Errorf("your own PAN: %w", err)
	}
	if _, err := CheckGSTIN(p.GSTIN); err != nil {
		return fmt.Errorf("your own GSTIN: %w", err)
	}
	if p.ForwardChargeTurnover < 0 {
		return errNegative
	}
	if p.ForwardChargeTurnover > MaxEntry {
		return fmt.Errorf("%s is larger than this tool handles", p.ForwardChargeTurnover)
	}
	if len(p.InvoicePrefix) > 12 {
		return fmt.Errorf("an invoice prefix of %d characters is too long for an invoice number", len(p.InvoicePrefix))
	}
	for _, c := range p.InvoicePrefix {
		// Rule 46 allows letters, digits, hyphen and slash in a serial number.
		if !(c >= 'A' && c <= 'Z') && !(c >= 'a' && c <= 'z') && !(c >= '0' && c <= '9') && c != '-' && c != '/' {
			return fmt.Errorf("an invoice serial number may contain only letters, digits, hyphen and slash — %q is not allowed", string(c))
		}
	}
	return nil
}

// DefaultDeductsTDS is what the tool assumes for a new client. An individual
// or HUF is not required to deduct for a personal matter, nor where last
// year's turnover was not above smallPayerLimits; everybody else is.
func DefaultDeductsTDS(kind ClientKind, payer Payer) bool {
	switch kind {
	case BusinessEntity, AdvocateClient:
		return payer != PayerSmall
	case GovernmentBody:
		return true
	default:
		return false
	}
}

// asksPayer reports whether the payer type matters: a private person never
// has to deduct and a government body always does.
func (c Client) asksPayer() bool { return c.Kind == BusinessEntity || c.Kind == AdvocateClient }

// TDSDuty is whether the law obliges a client to deduct.
type TDSDuty string

const (
	DutyBound   TDSDuty = "bound"
	DutyNone    TDSDuty = "none"
	DutyUnknown TDSDuty = "unknown"
)

// Duty works the duty out from the client type and the payer type.
func (c Client) Duty() TDSDuty {
	switch {
	case c.Kind == GovernmentBody:
		return DutyBound
	case c.Kind == PrivatePerson, c.asksPayer() && c.Payer == PayerSmall:
		return DutyNone
	case c.asksPayer() && c.Payer != PayerUnknown:
		return DutyBound
	}
	return DutyUnknown
}

// Normalise tidies a client and fills the defaults.
func (c *Client) Normalise() {
	c.Name = strings.TrimSpace(c.Name)
	c.Note = strings.TrimSpace(c.Note)
	c.GSTIN = strings.ToUpper(strings.TrimSpace(c.GSTIN))
	c.PAN = strings.ToUpper(strings.TrimSpace(c.PAN))
	c.TAN = strings.ToUpper(strings.TrimSpace(c.TAN))
	if kind, err := ParseClientKind(string(c.Kind)); err == nil {
		c.Kind = kind
	} else {
		c.Kind = PrivatePerson
	}
	if payer, err := ParsePayer(string(c.Payer)); err == nil && c.asksPayer() {
		c.Payer = payer
	} else if err == nil {
		c.Payer = PayerUnknown
	}
}

// Validate refuses a client the rules cannot work with.
func (c Client) Validate() error {
	if strings.TrimSpace(c.Name) == "" {
		return fmt.Errorf("a client needs a name")
	}
	if _, err := ParseClientKind(string(c.Kind)); err != nil {
		return err
	}
	if _, err := ParsePayer(string(c.Payer)); err != nil {
		return err
	}
	if _, err := CheckGSTIN(c.GSTIN); err != nil {
		return fmt.Errorf("%s: %w", c.Name, err)
	}
	if _, err := CheckPAN(c.PAN); err != nil {
		return fmt.Errorf("%s: %w", c.Name, err)
	}
	if _, err := CheckTAN(c.TAN); err != nil {
		return fmt.Errorf("%s: %w", c.Name, err)
	}
	if c.PrevFYTurnover < 0 {
		return errNegative
	}
	if c.PrevFYTurnover > MaxEntry*100 {
		return fmt.Errorf("%s: %s is larger than this tool handles", c.Name, c.PrevFYTurnover)
	}
	if c.TDSRateBps < 0 || c.TDSRateBps > 4000 {
		return fmt.Errorf("%s: a deduction rate must be between 0%% and 40%%", c.Name)
	}
	return nil
}

// Large reports whether a business entity is above the small-business
// threshold, which is the fact reverse charge turns on. Either the advocate
// has the turnover figure, or the client has simply confirmed it is above.
func (c Client) Large(p Params) bool {
	return c.AboveThreshold || c.PrevFYTurnover > p.SmallBusinessThreshold
}
