package main

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strings"

	"github.com/sreenivas-sadhu-prabhakara/advocate-billing-rcm-correct-invoicing/internal/advocate"
)

// maxBodyBytes caps every request body. The interface never sends anything
// large, and a tax statement extract of a few hundred lines is well inside this.
const maxBodyBytes = 4 << 20 // 4 MiB

// Server wires the local web interface and the JSON API over one Store.
// Everything is same-origin: the interface is served from the binary and talks
// to /api on the same loopback address. There is no other origin involved and
// no outbound request of any kind.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux
}

// NewServer builds the router.
func NewServer(store *Store, ui fs.FS) *Server {
	s := &Server{store: store, ui: ui, mux: http.NewServeMux()}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// A local tool still sets the headers that stop a stray page in another
	// tab from reading somebody's client list.
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.Handle("GET /", http.FileServerFS(s.ui))

	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/treatment", s.handleTreatment)
	s.mux.HandleFunc("GET /api/bills", s.handleBills)
	s.mux.HandleFunc("GET /api/bill", s.handleBill)
	s.mux.HandleFunc("GET /api/reconcile", s.handleReconcile)
	s.mux.HandleFunc("GET /api/next-number", s.handleNextNumber)
	s.mux.HandleFunc("GET /api/bills.csv", s.handleBillsCSV)
	s.mux.HandleFunc("GET /api/reconcile.csv", s.handleReconcileCSV)
	s.mux.HandleFunc("GET /api/statement-template.csv", s.handleStatementTemplate)

	s.mux.HandleFunc("POST /api/check", s.handleCheck)
	s.mux.HandleFunc("PUT /api/client", s.handlePutClient)
	s.mux.HandleFunc("DELETE /api/client", s.handleDeleteClient)
	s.mux.HandleFunc("PUT /api/invoice", s.handlePutInvoice)
	s.mux.HandleFunc("DELETE /api/invoice", s.handleDeleteInvoice)
	s.mux.HandleFunc("PUT /api/receipt", s.handlePutReceipt)
	s.mux.HandleFunc("DELETE /api/receipt", s.handleDeleteReceipt)
	s.mux.HandleFunc("PUT /api/statement-row", s.handlePutStatementRow)
	s.mux.HandleFunc("DELETE /api/statement-row", s.handleDeleteStatementRow)
	s.mux.HandleFunc("PUT /api/settings", s.handlePutSettings)
	s.mux.HandleFunc("POST /api/statement.csv", s.handleImportStatement)
}

// ---------- reads ----------

type labelled struct {
	Code  string `json:"code"`
	Label string `json:"label"`
}

// payerInfo carries whether a client of this payer type deducts, so the form
// can tick the box the way the domain would.
type payerInfo struct {
	labelled
	Deducts bool `json:"deducts"`
}

type defaultsInfo struct {
	Params        advocate.Params `json:"params"`
	ClientKinds   []labelled      `json:"clientKinds"`
	Standings     []labelled      `json:"standings"`
	LineKinds     []labelled      `json:"lineKinds"`
	Options       []labelled      `json:"options"`
	StatementCols []string        `json:"statementColumns"`
	Payers        []payerInfo     `json:"payers"`
	// TDSLaws is the dated table behind the limit, section and form names.
	TDSLaws []advocate.TDSLaw `json:"tdsLaws"`
}

type stateResponse struct {
	Today        string                  `json:"today"`
	CurrentFY    string                  `json:"currentFy"`
	DataFile     string                  `json:"dataFile"`
	Practice     advocate.Practice       `json:"practice"`
	Params       advocate.Params         `json:"params"`
	Clients      []advocate.Client       `json:"clients"`
	Invoices     []advocate.Invoice      `json:"invoices"`
	Receipts     []advocate.Receipt      `json:"receipts"`
	Statement    []advocate.StatementRow `json:"statement"`
	Years        []string                `json:"years"`
	Registration advocate.Registration   `json:"registration"`
	Settled      bool                    `json:"settled"`
	Defaults     defaultsInfo            `json:"defaults"`
	PANHints     map[string]string       `json:"panHints"`
	// Outdated names saved figures the law no longer supports for some dates.
	Outdated advocate.OutdatedSettings `json:"outdated"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	out := stateResponse{
		Today:     advocate.Today(),
		CurrentFY: advocate.CurrentFY(),
		DataFile:  s.store.Path(),
		Clients:   []advocate.Client{},
		Invoices:  []advocate.Invoice{},
		Receipts:  []advocate.Receipt{},
		Statement: []advocate.StatementRow{},
		PANHints:  map[string]string{},
		Defaults: defaultsInfo{
			Params:        advocate.DefaultParams(),
			StatementCols: advocate.StatementColumns(),
			TDSLaws:       advocate.TDSLaws(),
		},
	}
	for _, kind := range []advocate.ClientKind{
		advocate.PrivatePerson, advocate.BusinessEntity, advocate.AdvocateClient,
		advocate.GovernmentBody, advocate.ForeignClient,
	} {
		out.Defaults.ClientKinds = append(out.Defaults.ClientKinds, labelled{string(kind), kind.Label()})
	}
	for _, payer := range []advocate.Payer{
		advocate.PayerUnknown, advocate.PayerEntity, advocate.PayerLarge, advocate.PayerSmall,
	} {
		out.Defaults.Payers = append(out.Defaults.Payers, payerInfo{
			labelled{string(payer), payer.Label()}, advocate.DefaultDeductsTDS(advocate.BusinessEntity, payer)})
	}
	for _, standing := range []advocate.Standing{
		advocate.IndividualAdvocate, advocate.SeniorAdvocate, advocate.FirmOfAdvocates,
	} {
		out.Defaults.Standings = append(out.Defaults.Standings, labelled{string(standing), standing.Label()})
	}
	for _, kind := range []advocate.LineKind{advocate.LineFee, advocate.LineOther, advocate.LineDisbursement} {
		out.Defaults.LineKinds = append(out.Defaults.LineKinds, labelled{string(kind), kind.Label()})
	}
	for _, option := range []advocate.Option{
		advocate.OptionAsk, advocate.OptionExempt, advocate.OptionRCM, advocate.OptionForward,
	} {
		out.Defaults.Options = append(out.Defaults.Options, labelled{string(option), option.Label()})
	}

	s.store.Read(func(book *advocate.Register) {
		out.Practice = book.Practice
		out.Params = book.Params
		out.Clients = append(out.Clients, book.Clients...)
		out.Invoices = append(out.Invoices, book.Invoices...)
		out.Receipts = append(out.Receipts, book.Receipts...)
		out.Statement = append(out.Statement, book.Statement...)
		out.Years = book.FinancialYears()
		out.Registration = advocate.NeedRegistration(book.Practice, book.Params)
		out.Settled = book.Params.Settled()
		out.Outdated = book.Outdated()
		for _, client := range book.Clients {
			if hint := advocate.PANHint(client); hint != "" {
				out.PANHints[client.ID] = hint
			}
		}
	})
	writeJSON(w, http.StatusOK, out)
}

type treatmentResponse struct {
	ClientID  string             `json:"clientId"`
	Treatment advocate.Treatment `json:"treatment"`
	PANHint   string             `json:"panHint"`
	PriorFees advocate.Paise     `json:"priorFees"`
}

func (s *Server) handleTreatment(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("clientId"))
	date := strings.TrimSpace(r.URL.Query().Get("date"))
	if date == "" {
		date = advocate.Today()
	}
	out := treatmentResponse{ClientID: id}
	var missing bool
	s.store.Read(func(book *advocate.Register) {
		client, ok := book.Client(id)
		if !ok {
			missing = true
			return
		}
		if fy, err := advocate.FinancialYear(date); err == nil {
			client = client.InYear(fy)
		}
		out.Treatment = advocate.Determine(book.Practice, client, book.Params)
		out.PANHint = advocate.PANHint(client)
		out.PriorFees = book.PriorFees(id, date)
	})
	if missing {
		writeError(w, http.StatusNotFound, fmt.Errorf("no client has the id %q", id))
		return
	}
	writeJSON(w, http.StatusOK, out)
}

type billsResponse struct {
	FY     string                `json:"fy"`
	Bills  []advocate.BillStatus `json:"bills"`
	Totals billsTotals           `json:"totals"`
}

type billsTotals struct {
	Bills         int            `json:"bills"`
	Fees          advocate.Paise `json:"fees"`
	Disbursements advocate.Paise `json:"disbursements"`
	GSTCharged    advocate.Paise `json:"gstCharged"`
	GSTClientPays advocate.Paise `json:"gstClientPays"`
	InvoiceTotal  advocate.Paise `json:"invoiceTotal"`
	TDS           advocate.Paise `json:"tds"`
	NetReceivable advocate.Paise `json:"netReceivable"`
	Received      advocate.Paise `json:"received"`
	Outstanding   advocate.Paise `json:"outstanding"`
}

func (s *Server) handleBills(w http.ResponseWriter, r *http.Request) {
	fy := strings.TrimSpace(r.URL.Query().Get("fy"))
	out := billsResponse{FY: fy, Bills: []advocate.BillStatus{}}
	s.store.Read(func(book *advocate.Register) {
		for _, bill := range book.Bills() {
			if fy != "" && bill.FY != fy {
				continue
			}
			out.Bills = append(out.Bills, bill)
		}
	})
	for _, bill := range out.Bills {
		out.Totals.Bills++
		out.Totals.Fees += bill.Fees + bill.OtherSupplies
		out.Totals.Disbursements += bill.Disbursements
		out.Totals.GSTCharged += bill.GSTCharged
		out.Totals.GSTClientPays += bill.GSTClientPays
		out.Totals.InvoiceTotal += bill.InvoiceTotal
		out.Totals.TDS += bill.TDS.Amount
		out.Totals.NetReceivable += bill.NetReceivable
		out.Totals.Received += bill.Received
		if bill.Balance > 0 {
			out.Totals.Outstanding += bill.Balance
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleBill(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	var out advocate.BillStatus
	var found bool
	s.store.Read(func(book *advocate.Register) {
		for _, bill := range book.Bills() {
			if bill.InvoiceID == id {
				out, found = bill, true
				return
			}
		}
	})
	if !found {
		writeError(w, http.StatusNotFound, fmt.Errorf("no bill has the id %q", id))
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleReconcile(w http.ResponseWriter, r *http.Request) {
	fy := s.fyParam(r)
	var out advocate.Reconciliation
	s.store.Read(func(book *advocate.Register) { out = book.Reconcile(fy) })
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleNextNumber(w http.ResponseWriter, r *http.Request) {
	date := strings.TrimSpace(r.URL.Query().Get("date"))
	if date == "" {
		date = advocate.Today()
	}
	var number string
	var err error
	s.store.Read(func(book *advocate.Register) { number, err = book.NextInvoiceNumber(date) })
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"number": number, "date": date})
}

func (s *Server) handleBillsCSV(w http.ResponseWriter, r *http.Request) {
	fy := strings.TrimSpace(r.URL.Query().Get("fy"))
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="billing-book.csv"`)
	// The status line goes out with the first byte, so a write that fails
	// part-way can only stop. Nothing is lost: an export does not touch the
	// data file and the advocate simply downloads it again.
	s.store.Read(func(book *advocate.Register) {
		bills := book.Bills()
		if fy != "" {
			kept := bills[:0]
			for _, bill := range bills {
				if bill.FY == fy {
					kept = append(kept, bill)
				}
			}
			bills = kept
		}
		_ = advocate.WriteBillsCSV(w, bills)
	})
}

func (s *Server) handleReconcileCSV(w http.ResponseWriter, r *http.Request) {
	fy := s.fyParam(r)
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="tds-reconciliation.csv"`)
	s.store.Read(func(book *advocate.Register) {
		_ = advocate.WriteReconCSV(w, book.Reconcile(fy))
	})
}

func (s *Server) handleStatementTemplate(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="tax-statement-import-template.csv"`)
	_ = advocate.WriteStatementTemplateCSV(w)
}

// ---------- writes ----------

func (s *Server) handleCheck(w http.ResponseWriter, r *http.Request) {
	var in advocate.CheckInput
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if in.Date == "" {
		in.Date = advocate.Today()
	}
	if _, err := advocate.ParseDate(in.Date); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if in.Fees < 0 || in.Disbursements < 0 || in.GSTShown < 0 || in.TDSShown < 0 || in.Received < 0 {
		writeError(w, http.StatusBadRequest, fmt.Errorf("amounts on a bill cannot be negative"))
		return
	}
	if in.Fees+in.Disbursements <= 0 {
		writeError(w, http.StatusBadRequest, fmt.Errorf("enter the fee the bill charged"))
		return
	}

	var out advocate.CheckVerdict
	var missing bool
	s.store.Read(func(book *advocate.Register) {
		client, ok := book.Client(in.ClientID)
		if !ok {
			missing = true
			return
		}
		input := in
		// The year's aggregate before this bill decides whether TDS was due,
		// so it comes from the book rather than from the form.
		input.PriorFees = book.PriorFees(in.ClientID, in.Date)
		out = advocate.CheckBill(book.Practice, client, book.Params, input)
	})
	if missing {
		writeError(w, http.StatusNotFound, fmt.Errorf("pick a client first — the treatment depends on who it is"))
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handlePutClient(w http.ResponseWriter, r *http.Request) {
	var in struct {
		advocate.Client
		// Since is the financial year the answers hold from, or "all".
		Since string `json:"since"`
		// DeductsTDS shadows the client's own field, to tell a box left
		// unticked from one the caller did not send.
		DeductsTDS *bool `json:"deductsTds"`
	}
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved advocate.Client
	if err := s.store.Write(func(book *advocate.Register) error {
		var err error
		if in.DeductsTDS != nil {
			in.Client.DeductsTDS = *in.DeductsTDS
		}
		saved, err = book.PutClientFrom(in.Client, in.Since)
		if err == nil && in.DeductsTDS != nil && saved.DeductsTDS != *in.DeductsTDS {
			saved.DeductsTDS = *in.DeductsTDS
			saved, err = book.PutClient(saved)
		}
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteClient(w http.ResponseWriter, r *http.Request) {
	s.delete(w, r, func(book *advocate.Register, id string) error { return book.RemoveClient(id) })
}

func (s *Server) handlePutInvoice(w http.ResponseWriter, r *http.Request) {
	var in advocate.Invoice
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var savedID string
	if err := s.store.Write(func(book *advocate.Register) error {
		saved, err := book.PutInvoice(in)
		if err != nil {
			return err
		}
		savedID = saved.ID
		return nil
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	// Send back the priced bill, not the row, so the interface shows the
	// treatment and the figures without a second round trip.
	var out advocate.BillStatus
	s.store.Read(func(book *advocate.Register) {
		for _, bill := range book.Bills() {
			if bill.InvoiceID == savedID {
				out = bill
			}
		}
	})
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleDeleteInvoice(w http.ResponseWriter, r *http.Request) {
	s.delete(w, r, func(book *advocate.Register, id string) error { return book.RemoveInvoice(id) })
}

func (s *Server) handlePutReceipt(w http.ResponseWriter, r *http.Request) {
	var in advocate.Receipt
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved advocate.Receipt
	if err := s.store.Write(func(book *advocate.Register) error {
		var err error
		saved, err = book.PutReceipt(in)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteReceipt(w http.ResponseWriter, r *http.Request) {
	s.delete(w, r, func(book *advocate.Register, id string) error { return book.RemoveReceipt(id) })
}

func (s *Server) handlePutStatementRow(w http.ResponseWriter, r *http.Request) {
	var in advocate.StatementRow
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved advocate.StatementRow
	if err := s.store.Write(func(book *advocate.Register) error {
		var err error
		saved, err = book.PutStatementRow(in)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteStatementRow(w http.ResponseWriter, r *http.Request) {
	s.delete(w, r, func(book *advocate.Register, id string) error { return book.RemoveStatementRow(id) })
}

type settingsRequest struct {
	Practice *advocate.Practice `json:"practice"`
	Params   *advocate.Params   `json:"params"`
}

func (s *Server) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	var in settingsRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(book *advocate.Register) error {
		if in.Practice != nil {
			practice := *in.Practice
			practice.Normalise()
			if err := practice.Validate(); err != nil {
				return err
			}
			book.Practice = practice
		}
		if in.Params != nil {
			params := *in.Params
			params.Normalise()
			if err := params.Validate(); err != nil {
				return err
			}
			book.Params = params
		}
		book.Normalise()
		return nil
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.handleState(w, r)
}

type importResponse struct {
	Mode     string   `json:"mode"`
	Lines    int      `json:"lines"`
	Total    int64    `json:"total"`
	Warnings []string `json:"warnings"`
}

func (s *Server) handleImportStatement(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, fmt.Errorf("that file is too large to import: %w", err))
		return
	}
	rows, warnings, err := advocate.ReadStatementCSV(strings.NewReader(string(body)))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	mode := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("mode")))
	if mode == "" {
		mode = "replace" // a statement download is reissued whole, not edited
	}
	out := importResponse{Mode: mode, Warnings: warnings}
	if out.Warnings == nil {
		out.Warnings = []string{}
	}

	switch mode {
	case "replace":
		if err := s.store.Write(func(book *advocate.Register) error {
			return book.ReplaceStatement(rows)
		}); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
	case "merge":
		if err := s.store.Write(func(book *advocate.Register) error {
			for _, row := range rows {
				if _, err := book.PutStatementRow(row); err != nil {
					out.Warnings = append(out.Warnings, err.Error())
				}
			}
			return nil
		}); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
	default:
		writeError(w, http.StatusBadRequest, fmt.Errorf("mode %q is not \"merge\" or \"replace\"", mode))
		return
	}

	s.store.Read(func(book *advocate.Register) {
		out.Lines = len(book.Statement)
		var sum advocate.Paise
		for _, row := range book.Statement {
			sum += row.TaxDeducted
		}
		out.Total = int64(sum)
	})
	writeJSON(w, http.StatusOK, out)
}

// ---------- plumbing ----------

// delete is the shape every delete handler has: an id in the query, one domain
// call, and a 404 if there was nothing there.
func (s *Server) delete(w http.ResponseWriter, r *http.Request, remove func(*advocate.Register, string) error) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if id == "" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("say which one to delete"))
		return
	}
	if err := s.store.Write(func(book *advocate.Register) error { return remove(book, id) }); err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"removed": id})
}

// fyParam reads the financial year being asked about, defaulting to the one
// today falls in.
func (s *Server) fyParam(r *http.Request) string {
	fy := strings.TrimSpace(r.URL.Query().Get("fy"))
	if fy == "" {
		return advocate.CurrentFY()
	}
	return fy
}

func decodeBody(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(true)
	_ = encoder.Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
