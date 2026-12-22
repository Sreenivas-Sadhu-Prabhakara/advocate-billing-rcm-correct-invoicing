package advocate

import (
	"errors"
	"fmt"
	"strings"
)

// Option is how the tool answers a question it is not confident about. The
// cases the tool is sure of are decided in code; the ones that turn on a
// reading, a later amendment or a fact the tool cannot see are left as one of
// these, so the advocate decides and the arithmetic follows.
type Option string

const (
	// OptionExempt — treat the supply as exempt: nobody pays GST.
	OptionExempt Option = "exempt"
	// OptionRCM — reverse charge: the client pays the GST, not the advocate.
	OptionRCM Option = "rcm"
	// OptionForward — forward charge: the advocate charges GST on the invoice
	// and pays it.
	OptionForward Option = "forward"
	// OptionAsk — the tool refuses to guess and says so on the invoice.
	OptionAsk Option = "ask"
)

// ParseOption reads one of the four settings.
func ParseOption(raw string) (Option, error) {
	switch Option(strings.ToLower(strings.TrimSpace(raw))) {
	case OptionExempt:
		return OptionExempt, nil
	case OptionRCM:
		return OptionRCM, nil
	case OptionForward:
		return OptionForward, nil
	case OptionAsk, "":
		return OptionAsk, nil
	}
	return "", fmt.Errorf("%q is not a setting: use exempt, rcm, forward or ask", raw)
}

// Label describes an Option in the words the interface uses.
func (o Option) Label() string {
	switch o {
	case OptionExempt:
		return "exempt — nobody pays GST"
	case OptionRCM:
		return "reverse charge — the client pays the GST"
	case OptionForward:
		return "forward charge — you charge the GST and pay it"
	default:
		return "unsettled — the tool will not guess"
	}
}

// Params are every rate, threshold and unsettled question the tool uses. Each
// one has a default below and each one is editable, because rates and
// thresholds move by notification and by Finance Act, and the advocate must be
// able to follow the current rule without waiting for a new release.
type Params struct {
	// GST rate on legal services. 18% at the time of writing, under the rate
	// notification for legal and accounting services. Editable — check
	// current rules.
	GSTRateBps int `json:"gstRateBps"`
	// A business entity whose aggregate turnover in the preceding financial
	// year did not exceed this is a "small" business entity, and a legal
	// service to it is exempt. The figure is the registration-exemption
	// threshold: ₹20 lakh, and ₹10 lakh in some special category States.
	// Editable — check current rules.
	SmallBusinessThreshold Paise `json:"smallBusinessThreshold"`
	// TDS rate on fees for professional services. 10% under s. 194J of the
	// 1961 Act and under s. 393(1) of the 2025 Act alike.
	TDSRateBps int `json:"tdsRateBps"`
	// Rate the client must deduct at where the advocate's PAN is not
	// available: the higher of the specified rate and 20%, under s. 206AA,
	// now s. 397(2).
	TDSNoPANRateBps int `json:"tdsNoPanRateBps"`
	// No deduction until the aggregate credited or paid to the same payee in
	// the financial year exceeds the limit. Zero, the default, takes the limit
	// for the bill's date from tdsLaws. A figure here overrides that for every
	// bill; files saved before the limit was dated all carry one.
	TDS194JThreshold Paise `json:"tds194jThreshold"`
	// Section quoted on the invoice's TDS note. Empty, the default, takes the
	// section for the bill's date from tdsLaws; text here overrides it.
	TDSSection string `json:"tdsSection"`
	// Does the client deduct TDS on a pure-agent reimbursement (court fee,
	// stamp paper, filing fee) recovered at cost? Not fees for professional
	// services, so the tool leaves it out of the TDS base by default. Many
	// clients deduct on the gross anyway; turn this on to match what yours
	// does.
	TDSOnDisbursements bool `json:"tdsOnDisbursements"`
	// A legal service to the Government, a local authority or a governmental
	// authority. An entry was inserted in the exemption notification for
	// this; the tool will not state a serial number it cannot verify, so the
	// answer is yours. Check current rules.
	GovernmentClient Option `json:"governmentClient"`
	// A senior advocate's legal service to another advocate or to a firm of
	// advocates. An advocate's practice is a business entity, which points to
	// reverse charge, but the position has been litigated and amended.
	// Check current rules.
	SeniorToAdvocate Option `json:"seniorToAdvocate"`
	// A legal service to a client outside India. Place of supply and export
	// of services are outside this tool. Leave it unsettled unless your
	// adviser has told you otherwise.
	ForeignClient Option `json:"foreignClient"`
	// Rounding of the TDS figure the tool expects the client to deduct. Tax is
	// deposited in whole rupees, so the default rounds there.
	RoundTDSToRupee bool `json:"roundTdsToRupee"`
}

// DefaultParams are the figures the tool ships with.
func DefaultParams() Params {
	return Params{
		GSTRateBps:             1800,
		SmallBusinessThreshold: Rupees(20_00_000),
		TDSRateBps:             1000,
		TDSNoPANRateBps:        2000,
		TDSOnDisbursements:     false,
		GovernmentClient:       OptionAsk,
		SeniorToAdvocate:       OptionAsk,
		ForeignClient:          OptionAsk,
		RoundTDSToRupee:        true,
	}
}

// Normalise fills anything an older data file or a partial edit left blank.
func (p *Params) Normalise() {
	if p.GSTRateBps == 0 {
		p.GSTRateBps = DefaultParams().GSTRateBps
	}
	if p.SmallBusinessThreshold == 0 {
		p.SmallBusinessThreshold = DefaultParams().SmallBusinessThreshold
	}
	if p.TDSRateBps == 0 {
		p.TDSRateBps = DefaultParams().TDSRateBps
	}
	if p.TDSNoPANRateBps == 0 {
		p.TDSNoPANRateBps = DefaultParams().TDSNoPANRateBps
	}
	// Every file saved before the section was dated carries 194J, which nobody
	// chose. The table gives the same for each bill it was right for.
	if p.TDSSection = strings.TrimSpace(p.TDSSection); strings.EqualFold(p.TDSSection, "194J") {
		p.TDSSection = ""
	}
	for _, slot := range []*Option{&p.GovernmentClient, &p.SeniorToAdvocate, &p.ForeignClient} {
		if parsed, err := ParseOption(string(*slot)); err == nil {
			*slot = parsed
		} else {
			*slot = OptionAsk
		}
	}
}

// Validate refuses figures that would produce nonsense. A GST rate must be
// even in basis points so its CGST and SGST halves are whole basis points.
func (p Params) Validate() error {
	if p.GSTRateBps < 0 || p.GSTRateBps > 4000 {
		return errors.New("the GST rate must be between 0% and 40%")
	}
	if p.GSTRateBps%2 != 0 {
		return errors.New("the GST rate must split evenly into CGST and SGST (use steps of 0.02%)")
	}
	for name, bps := range map[string]int{"TDS rate": p.TDSRateBps, "no-PAN TDS rate": p.TDSNoPANRateBps} {
		if bps < 0 || bps > 4000 {
			return fmt.Errorf("the %s must be between 0%% and 40%%", name)
		}
	}
	if p.SmallBusinessThreshold <= 0 || p.SmallBusinessThreshold > MaxEntry {
		return errors.New("the small-business threshold must be a positive amount")
	}
	if p.TDS194JThreshold < 0 || p.TDS194JThreshold > MaxEntry {
		return errors.New("the TDS limit must be a positive amount, or blank for the limit of the bill's date")
	}
	for name, o := range map[string]Option{
		"government client": p.GovernmentClient, "senior advocate to an advocate": p.SeniorToAdvocate,
		"client outside India": p.ForeignClient,
	} {
		if _, err := ParseOption(string(o)); err != nil {
			return fmt.Errorf("the setting for a %s: %w", name, err)
		}
	}
	return nil
}
