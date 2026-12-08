package advocate

import (
	"fmt"
	"strings"
)

// Charge says who pays the GST on a supply of legal services.
type Charge string

const (
	// RCM — reverse charge. The client pays the GST directly to the
	// government. The advocate charges nothing for GST and pays nothing.
	// This is the ordinary case for a business-entity client.
	RCM Charge = "rcm"
	// Exempt — nobody pays GST on the supply.
	Exempt Charge = "exempt"
	// Forward — the advocate charges the GST on the invoice, collects it from
	// the client and pays it to the government. Rare for legal services.
	Forward Charge = "forward"
	// Unsettled — the tool will not guess. The invoice is still issued, and it
	// says plainly that the GST position needs confirming.
	Unsettled Charge = "unsettled"
)

// Label describes a Charge in one phrase.
func (c Charge) Label() string {
	switch c {
	case RCM:
		return "reverse charge"
	case Exempt:
		return "exempt"
	case Forward:
		return "forward charge"
	default:
		return "to be confirmed"
	}
}

// Basis is one reason behind a result, with the rule it comes from.
type Basis struct {
	Rule string `json:"rule"`
	Text string `json:"text"`
}

// Treatment is the answer to "who pays the GST on this bill, and what goes on
// the paper?".
type Treatment struct {
	Charge Charge `json:"charge"`
	// The rate that applies to the supply. Under reverse charge it is the rate
	// the client pays, not a rate the advocate adds to the invoice.
	RateBps int `json:"rateBps"`
	// AdvocateChargesGST is the one fact the whole tool exists to get right.
	// It is false under reverse charge and under an exemption.
	AdvocateChargesGST bool `json:"advocateChargesGst"`
	// WhoPays, in the words the invoice and the interface use.
	WhoPays string `json:"whoPays"`
	// Document is the paper to issue.
	Document string `json:"document"`
	// InvoiceDeclaration is the sentence that must appear on the document.
	InvoiceDeclaration string `json:"invoiceDeclaration"`
	// SelfInvoice: a registered client receiving a supply from an unregistered
	// advocate issues the invoice itself.
	SelfInvoice bool `json:"selfInvoice"`
	// Settled is true where the tool is confident; false where the answer came
	// from a setting the advocate chose because the rule is not clear-cut.
	Settled  bool     `json:"settled"`
	Headline string   `json:"headline"`
	Basis    []Basis  `json:"basis"`
	Warnings []string `json:"warnings"`
}

// Determine works out who pays the GST on a legal service supplied by this
// practice to this client.
//
// The three cases the tool is confident about:
//
//   - a business-entity client above the small-business threshold: reverse
//     charge, the client pays;
//   - a client who is not a business entity: exempt;
//   - a business-entity client at or below the threshold: exempt.
//
// Everything else — the Government, an advocate instructed by a senior
// advocate, a client abroad — comes from a setting in Params, is marked
// unsettled, and says so on the invoice.
func Determine(practice Practice, client Client, p Params) Treatment {
	t := Treatment{RateBps: p.GSTRateBps, Basis: []Basis{}, Warnings: []string{}}
	senior := practice.Standing == SeniorAdvocate

	switch client.Kind {
	case ForeignClient:
		t.applyOption(p.ForeignClient, "a client outside India")
		t.Basis = append(t.Basis, Basis{
			"CGST Act 2017, s. 13; IGST Act 2017",
			"A client outside India raises questions of place of supply and export of services that this tool does not answer. Set the treatment yourself once your adviser has told you which it is. Check current rules.",
		})

	case GovernmentBody:
		t.applyOption(p.GovernmentClient, "a Government or local-authority client")
		t.Basis = append(t.Basis, Basis{
			"Notification No. 12/2017-Central Tax (Rate), as amended",
			"An entry was inserted in the exemption notification for legal services to the Government, a local authority, a governmental authority and a government entity. This tool will not quote a serial number it cannot verify, so the setting is yours. Check current rules.",
		})

	case AdvocateClient:
		if senior {
			t.applyOption(p.SeniorToAdvocate, "a senior advocate briefed by another advocate")
			t.Basis = append(t.Basis, Basis{
				"Notification No. 12/2017-Central Tax (Rate), Sl. No. 45",
				"The exemption for legal services supplied to an advocate or a firm of advocates is written for a firm of advocates or an individual advocate other than a senior advocate. A senior advocate is outside that limb, and an advocate's own practice is a business entity, which points to reverse charge — but the position has been litigated and amended, so the setting is yours. Check current rules.",
			})
			break
		}
		t.exempt()
		t.Headline = "Exempt: legal services to another advocate carry no GST, from either of you"
		t.Basis = append(t.Basis, Basis{
			"Notification No. 12/2017-Central Tax (Rate), Sl. No. 45",
			"Legal services supplied by a firm of advocates or an individual advocate other than a senior advocate to an advocate or a firm of advocates providing legal services are exempt. Neither of you pays GST on this bill.",
		})

	case PrivatePerson:
		t.exempt()
		t.Headline = "Exempt: your client is not a business entity, so there is no GST on this bill at all"
		t.Basis = append(t.Basis, Basis{
			"Notification No. 12/2017-Central Tax (Rate), Sl. No. 45",
			"Legal services supplied to any person other than a business entity are exempt. That covers an individual or a family in a personal matter.",
		})
		t.Basis = append(t.Basis, Basis{
			"Notification No. 13/2017-Central Tax (Rate), Sl. No. 2",
			"Reverse charge on legal services applies only where the recipient is a business entity in the taxable territory. It does not reach this bill, so the client has nothing to pay either.",
		})

	case BusinessEntity:
		if !client.Large(p) {
			t.exempt()
			t.Headline = fmt.Sprintf("Exempt: a business entity whose turnover last year was not above %s", p.SmallBusinessThreshold)
			t.Basis = append(t.Basis, Basis{
				"Notification No. 12/2017-Central Tax (Rate), Sl. No. 45",
				fmt.Sprintf("Legal services supplied to a business entity whose aggregate turnover in the preceding financial year was up to the amount that makes it eligible for exemption from registration are exempt. The tool uses %s for that amount, which is editable because some States use a lower figure. Check current rules.", p.SmallBusinessThreshold),
			})
			if !client.AboveThreshold && client.PrevFYTurnover == 0 {
				t.Warnings = append(t.Warnings, "No turnover figure is recorded for this client, so the tool has treated it as small and the bill as exempt. Ask the client to confirm last year's aggregate turnover in writing: if it was above the threshold, this bill is under reverse charge instead and the client has GST to pay.")
			}
			break
		}
		t.reverseCharge(p)
		t.Headline = fmt.Sprintf("Reverse charge: your client pays the %s GST direct to the government — do not add it to your bill", pct(p.GSTRateBps))
		t.Basis = append(t.Basis, Basis{
			"Notification No. 13/2017-Central Tax (Rate), Sl. No. 2",
			"Legal services supplied, directly or indirectly, by an individual advocate including a senior advocate, or by a firm of advocates, to a business entity located in the taxable territory are taxable in the hands of the recipient. The whole of the tax is payable by the business entity, not by the advocate.",
		})
		t.Basis = append(t.Basis, Basis{
			"CGST Act 2017, s. 9(3)",
			"The notification is made under section 9(3): where the government notifies a supply, the recipient pays the tax as if it were the supplier. The advocate does not collect it and must not show it as payable to them.",
		})
		if senior {
			t.Basis = append(t.Basis, Basis{
				"Notification No. 13/2017-Central Tax (Rate), Sl. No. 2",
				"A senior advocate is inside the same entry. Being designated senior does not move the charge back on to you.",
			})
		}
	}

	t.document(practice, client)
	t.registrationNotes(practice, client, p)
	return t
}

// exempt sets the fields for a supply nobody pays GST on.
func (t *Treatment) exempt() {
	t.Charge = Exempt
	t.AdvocateChargesGST = false
	t.Settled = true
	t.WhoPays = "nobody — the supply is exempt"
}

// reverseCharge sets the fields for the ordinary business-client case.
func (t *Treatment) reverseCharge(p Params) {
	t.Charge = RCM
	t.AdvocateChargesGST = false
	t.Settled = true
	t.WhoPays = fmt.Sprintf("the client, direct to the government, at %s of your fee", pct(p.GSTRateBps))
}

// applyOption resolves one of the questions the tool refuses to guess at from
// the setting the advocate chose, and marks the answer unsettled either way.
func (t *Treatment) applyOption(o Option, what string) {
	t.Settled = false
	switch o {
	case OptionExempt:
		t.Charge = Exempt
		t.AdvocateChargesGST = false
		t.WhoPays = "nobody — you have set this case to exempt"
		t.Headline = fmt.Sprintf("Unsettled case (%s): you have set it to exempt", what)
	case OptionRCM:
		t.Charge = RCM
		t.AdvocateChargesGST = false
		t.WhoPays = "the client, direct to the government — you have set this case to reverse charge"
		t.Headline = fmt.Sprintf("Unsettled case (%s): you have set it to reverse charge, so your bill still shows no GST", what)
	case OptionForward:
		t.Charge = Forward
		t.AdvocateChargesGST = true
		t.WhoPays = "you — you have set this case to forward charge, so the GST goes on your bill and you pay it"
		t.Headline = fmt.Sprintf("Unsettled case (%s): you have set it to forward charge", what)
	default:
		t.Charge = Unsettled
		t.AdvocateChargesGST = false
		t.WhoPays = "not decided — settle it before you send the bill"
		t.Headline = fmt.Sprintf("Unsettled case (%s): the tool will not guess", what)
	}
	t.Warnings = append(t.Warnings, fmt.Sprintf("This is %s. The tool does not treat the rule as settled; it has followed your setting under Rates and rules (%s). Confirm it with your adviser before you send the bill.", what, o.Label()))
}

// document picks the paper to issue and the sentence that must appear on it.
func (t *Treatment) document(practice Practice, client Client) {
	registered := practice.GSTIN != ""
	clientRegistered := client.GSTIN != ""

	switch t.Charge {
	case RCM:
		t.InvoiceDeclaration = "GST on this invoice is payable by the recipient under reverse charge (Notification No. 13/2017-Central Tax (Rate), Sl. No. 2). No GST has been charged by the advocate."
		if registered {
			t.Document = "tax invoice"
			t.Basis = append(t.Basis, Basis{
				"CGST Rules 2017, r. 46",
				"A tax invoice must state whether the tax is payable on reverse charge. Say so in those words: it is what lets the client claim the credit for the tax it pays, and what stops it paying you an amount of GST you would then owe.",
			})
			break
		}
		t.Document = "invoice or fee note (you are not registered, so it is not a tax invoice)"
		t.SelfInvoice = clientRegistered
		if clientRegistered {
			t.Basis = append(t.Basis, Basis{
				"CGST Act 2017, s. 31(3)(f)",
				"Where a registered person pays tax under reverse charge on a supply from an unregistered supplier, that recipient issues an invoice itself. Your client raises its own document for this bill; yours is a fee note, and it should still say the tax is the client's to pay.",
			})
		} else {
			t.Warnings = append(t.Warnings, "Neither you nor this client has a GSTIN recorded, yet the client is a business entity above the threshold. A business entity that has to pay tax under reverse charge has to be registered to do it. Check the client's registration before you bill.")
		}

	case Exempt:
		t.InvoiceDeclaration = "Exempt supply of legal services (Notification No. 12/2017-Central Tax (Rate), Sl. No. 45). No GST is payable on this invoice, by either party."
		if registered {
			t.Document = "bill of supply"
			t.Basis = append(t.Basis, Basis{
				"CGST Act 2017, s. 31(3)(c); CGST Rules 2017, r. 49",
				"A registered person supplying an exempt service issues a bill of supply, not a tax invoice. A bill of supply shows no tax.",
			})
			break
		}
		t.Document = "invoice or fee note (no GST document is needed)"

	case Forward:
		t.InvoiceDeclaration = "GST charged by the advocate under forward charge and payable by the advocate."
		t.Document = "tax invoice"
		if !registered {
			t.Warnings = append(t.Warnings, "You have set this case to forward charge, but no GSTIN is recorded for your practice. You cannot charge GST on an invoice without being registered. Either register, or set the case differently.")
		}

	default:
		t.InvoiceDeclaration = "The GST treatment of this supply has not been settled. No GST has been charged. Confirm the position before relying on this invoice."
		t.Document = "invoice or fee note — settle the GST position first"
	}
}

// registrationNotes adds the one thing an advocate most often gets wrong in
// the other direction: thinking they must register for GST when, their whole
// output being under reverse charge or exempt, they need not.
func (t *Treatment) registrationNotes(practice Practice, client Client, p Params) {
	if practice.GSTIN != "" {
		return
	}
	switch t.Charge {
	case RCM:
		t.Basis = append(t.Basis, Basis{
			"Notification No. 5/2017-Central Tax",
			"A person making only supplies on which the whole of the tax is payable by the recipient under reverse charge is exempt from obtaining registration. If every bill you issue is one of these, you do not need a GSTIN to issue it.",
		})
	case Exempt:
		t.Basis = append(t.Basis, Basis{
			"CGST Act 2017, s. 23(1)(a)",
			"A person engaged exclusively in supplying services wholly exempt from tax is not liable to registration.",
		})
	}
	if practice.ForwardChargeTurnover > p.SmallBusinessThreshold {
		t.Warnings = append(t.Warnings, fmt.Sprintf("You have recorded %s of receipts that are neither exempt nor under reverse charge. That is above the %s registration threshold, so registration is likely to be due on those supplies even though your legal fees are not. Check with your adviser.", practice.ForwardChargeTurnover, p.SmallBusinessThreshold))
	}
	_ = client
}

// Registration is the answer to "do I need a GSTIN at all?".
type Registration struct {
	Required  bool     `json:"required"`
	Holds     bool     `json:"holds"`
	Headline  string   `json:"headline"`
	Basis     []Basis  `json:"basis"`
	Watchouts []string `json:"watchouts"`
}

// NeedRegistration answers the registration question for the practice as a
// whole, from its standing and the receipts it has recorded outside the
// reverse-charge and exempt limbs.
func NeedRegistration(practice Practice, p Params) Registration {
	r := Registration{Holds: practice.GSTIN != "", Basis: []Basis{}, Watchouts: []string{}}

	if practice.ForwardChargeTurnover > p.SmallBusinessThreshold {
		r.Required = true
		r.Headline = fmt.Sprintf("Registration is likely due: %s of your receipts are outside the exempt and reverse-charge limbs, which is above the %s threshold", practice.ForwardChargeTurnover, p.SmallBusinessThreshold)
		r.Basis = append(r.Basis, Basis{
			"CGST Act 2017, s. 22",
			fmt.Sprintf("A supplier whose aggregate turnover in a financial year exceeds the threshold is liable to register. The tool uses %s; some States use a lower figure. Check current rules.", p.SmallBusinessThreshold),
		})
		return r
	}

	r.Headline = "No GST registration appears to be due on your legal fees"
	r.Basis = append(r.Basis,
		Basis{
			"Notification No. 5/2017-Central Tax",
			"A person making only supplies on which the whole of the tax is payable by the recipient under reverse charge is exempt from obtaining registration. Legal services to a business entity are exactly that.",
		},
		Basis{
			"CGST Act 2017, s. 23(1)(a)",
			"A person engaged exclusively in supplying wholly exempt services is not liable to register. Legal services to a private client, or to a small business entity, are exempt.",
		},
	)
	r.Watchouts = append(r.Watchouts,
		"Aggregate turnover still counts reverse-charge and exempt supplies. The exemption from registration comes from the notification above and from section 23, not from being under the threshold.",
		"Anything you bill that is neither exempt nor under reverse charge — a lecture, a column, an unrelated consultancy — is a forward-charge supply. Record it under Rates and rules so the tool can watch the threshold.",
	)
	if r.Holds {
		r.Watchouts = append(r.Watchouts, "You have a GSTIN recorded. Once registered, you file returns and issue proper documents whether or not registration was compulsory: a bill of supply for an exempt bill, and a tax invoice marked reverse charge for a business client.")
	}
	return r
}

// Settled reports whether every case the tool refuses to guess at has been
// settled by the advocate, which the interface shows as a nudge.
func (p Params) Settled() bool {
	return p.GovernmentClient != OptionAsk && p.SeniorToAdvocate != OptionAsk && p.ForeignClient != OptionAsk
}

// SummariseBasis joins the rules behind a treatment for a one-line display.
func SummariseBasis(basis []Basis) string {
	rules := make([]string, 0, len(basis))
	for _, b := range basis {
		rules = append(rules, b.Rule)
	}
	return strings.Join(rules, " · ")
}
