package advocate

import (
	"fmt"
	"strings"
	"time"
)

// TDSLaw is the income-tax law on fees for professional services as it stands
// for bills dated From onwards, until the next entry takes over. Everything
// the tool prints about that law — section, limit, form names — comes from
// here, so the next change is one more entry in tdsLaws and nothing else.
type TDSLaw struct {
	// From is the first bill date the entry covers. Empty in the first entry.
	From string `json:"from"`
	Act  string `json:"act"`
	// Section is where the deduction itself sits; Code is the payment code the
	// client quotes with it, where there is one.
	Section string `json:"section"`
	Code    string `json:"code"`
	// Threshold is the year's aggregate that must be exceeded.
	Threshold Paise `json:"threshold"`
	// NoPANSection is the higher rate where the payee gives no PAN.
	NoPANSection string `json:"noPanSection"`
	// PayerRule is where the turnover test for an individual or HUF payer sits.
	PayerRule string `json:"payerRule"`
	// SmallPayerSection is the separate rule for an individual or HUF who is
	// outside Section but pays more than ₹50 lakh in the year.
	SmallPayerSection string `json:"smallPayerSection"`
	// DefaultSection, CreditRule and CertificateSection: failing to deduct,
	// credit for tax deducted, and the certificate.
	DefaultSection     string `json:"defaultSection"`
	CreditRule         string `json:"creditRule"`
	CertificateSection string `json:"certificateSection"`
	Certificate        string `json:"certificate"`
	Statement          string `json:"statement"`
	Source             string `json:"source"`
}

// The individual-or-HUF payer test is the same in every entry: turnover of the
// year before above ₹1 crore from business or ₹50 lakh from a profession.
// Income-tax Act 1961, s. 194J as amended by the Finance Act 2020; Income-tax
// Act 2025, s. 402(37): https://eztax.in/income-tax-act-2025/section-402
const smallPayerLimits = "₹1 crore from business or ₹50 lakh from a profession"

// tdsLaws, oldest first. Checked on 22 December 2026.
var tdsLaws = []TDSLaw{
	{
		From: "", Act: "Income-tax Act 1961", Section: "194J",
		Threshold: Rupees(30_000), NoPANSection: "206AA", PayerRule: "194J", SmallPayerSection: "194M",
		DefaultSection: "201", CreditRule: "s. 199; Income-tax Rules 1962, r. 37BA", CertificateSection: "203",
		Certificate: "Form 16A", Statement: "Form 26AS",
		Source: "https://taxguru.in/income-tax/tds-tcs-provisions-applicable-fy-2025-2026.html",
	},
	{
		// Finance Act 2025 raised the limit.
		From: "2025-04-01", Act: "Income-tax Act 1961", Section: "194J",
		Threshold: Rupees(50_000), NoPANSection: "206AA", PayerRule: "194J", SmallPayerSection: "194M",
		DefaultSection: "201", CreditRule: "s. 199; Income-tax Rules 1962, r. 37BA", CertificateSection: "203",
		Certificate: "Form 16A", Statement: "Form 26AS",
		Source: "https://taxguru.in/income-tax/tds-tcs-provisions-applicable-fy-2025-2026.html",
	},
	{
		// The Income-tax Act 2025 and the Income-tax Rules 2026 took over.
		From: "2026-04-01", Act: "Income-tax Act 2025", Section: "393(1) Table Sl. No. 6(iii)", Code: "1027",
		Threshold: Rupees(50_000), NoPANSection: "397(2)", PayerRule: "402(37)", SmallPayerSection: "393(1) Table Sl. No. 6(ii)",
		DefaultSection: "398", CreditRule: "s. 390(5)", CertificateSection: "395(4)",
		Certificate: "Form 131", Statement: "Form 168",
		Source: "https://eztax.in/income-tax-act-2025/section-393",
	},
}

// TDSLaws is the whole table, for the interface to show.
func TDSLaws() []TDSLaw { return append([]TDSLaw(nil), tdsLaws...) }

// LawOn is the law for a bill of this date. The law itself goes by the earlier
// of credit in the client's books and payment; the bill date stands in for it.
func LawOn(date string) TDSLaw {
	law := tdsLaws[0]
	for _, l := range tdsLaws[1:] {
		if date >= l.From {
			law = l
		}
	}
	return law
}

// LawForFY is the law for a financial year written "2026-27".
func LawForFY(fy string) TDSLaw {
	if !fyShape(fy) {
		return LawOn(Today())
	}
	return LawOn(fy[:4] + "-04-01")
}

// Quote is the section as a bill quotes it, with the payment code.
func (l TDSLaw) Quote() string {
	if l.Code == "" {
		return l.Section
	}
	return l.Section + ", code " + l.Code
}

// Rule is the full citation of a section of the Act this entry belongs to.
func (l TDSLaw) Rule(section string) string { return l.Act + ", s. " + section }

// sameSection reports whether a section the advocate typed is this law's.
func (l TDSLaw) sameSection(typed string) bool {
	head, _, _ := strings.Cut(l.Section, " ")
	return strings.Contains(strings.ToUpper(typed), head)
}

func longDate(iso string) string {
	d, err := time.Parse("2006-01-02", iso)
	if err != nil {
		return iso
	}
	return d.Format("2 January 2006")
}

// period says in words which bills an entry of the table covers.
func period(i int) string {
	from, until := tdsLaws[i].From, ""
	if i+1 < len(tdsLaws) {
		next, _ := time.Parse("2006-01-02", tdsLaws[i+1].From)
		until = next.AddDate(0, 0, -1).Format("2 January 2006")
	}
	switch {
	case from == "":
		return "bills dated up to " + until
	case until == "":
		return "bills dated from " + longDate(from)
	}
	return "bills dated " + longDate(from) + " to " + until
}

// Dated returns the settings with the limit and section left to the table.
func (p Params) Dated() Params {
	p.TDS194JThreshold, p.TDSSection = 0, ""
	return p
}

// OutdatedSettings names the figures saved in the book that the law no longer
// supports for some bill dates, and what taking the dated figures would change.
// The saved figures stay in force until the advocate takes the new ones.
type OutdatedSettings struct {
	Figures []string `json:"figures"`
	Changes []string `json:"changes"`
}

// Outdated compares the saved limit and section with the table.
func (r *Register) Outdated() OutdatedSettings {
	out := OutdatedSettings{Figures: []string{}, Changes: []string{}}
	for i, law := range tdsLaws {
		if p := r.Params.TDS194JThreshold; p > 0 && p != law.Threshold {
			out.Figures = append(out.Figures, fmt.Sprintf(
				"The yearly TDS limit is saved as %s for every bill. It is wrong for %s: the limit there is %s.", p, period(i), law.Threshold))
		}
		if s := r.Params.TDSSection; s != "" && !law.sameSection(s) {
			out.Figures = append(out.Figures, fmt.Sprintf(
				"The TDS section is saved as %s for every bill. It is wrong for %s: the section there is %s of the %s.", s, period(i), law.Quote(), law.Act))
		}
	}
	if len(out.Figures) == 0 {
		return out
	}
	dated := *r
	dated.Params = r.Params.Dated()
	before, after := r.Priced(), dated.Priced()
	for i := range before {
		if before[i].TDS.Amount != after[i].TDS.Amount {
			out.Changes = append(out.Changes, fmt.Sprintf("%s (%s, %s): expected deduction %s becomes %s",
				before[i].Number, before[i].ClientName, before[i].Date, before[i].TDS.Amount, after[i].TDS.Amount))
		}
	}
	return out
}
