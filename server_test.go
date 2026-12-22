package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/sreenivas-sadhu-prabhakara/advocate-billing-rcm-correct-invoicing/internal/advocate"
)

func newTestServer(t *testing.T) (*Server, *Store) {
	t.Helper()
	store, err := OpenStore(filepath.Join(t.TempDir(), "book.json"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	ui := fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<!DOCTYPE html><title>t</title>")}}
	return NewServer(store, ui), store
}

func do(t *testing.T, srv *Server, method, target string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshalling the request: %v", err)
		}
		reader = bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, target, reader)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	return rec
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decoding %s: %v", rec.Body.String(), err)
	}
	return out
}

func TestServerServesTheEmbeddedInterface(t *testing.T) {
	srv, _ := newTestServer(t)
	rec := do(t, srv, http.MethodGet, "/", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET / = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "<!DOCTYPE html>") {
		t.Fatalf("GET / served %q", rec.Body.String())
	}
	for _, header := range []string{"X-Content-Type-Options", "Referrer-Policy", "Cache-Control"} {
		if rec.Header().Get(header) == "" {
			t.Errorf("%s is not set", header)
		}
	}
}

func TestStateOnAnEmptyBook(t *testing.T) {
	srv, store := newTestServer(t)
	rec := do(t, srv, http.MethodGet, "/api/state", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/state = %d: %s", rec.Code, rec.Body)
	}
	state := decode[stateResponse](t, rec)

	if state.DataFile != store.Path() {
		t.Errorf("dataFile = %q, want %q", state.DataFile, store.Path())
	}
	if state.Today == "" || state.CurrentFY == "" {
		t.Error("state carries no today or financial year")
	}
	if len(state.Clients) != 0 || len(state.Invoices) != 0 {
		t.Errorf("an empty book reported %d clients and %d bills", len(state.Clients), len(state.Invoices))
	}
	if state.Params.GSTRateBps != 1800 || state.Params.TDSRateBps != 1000 {
		t.Errorf("the shipped rates are not in state: %+v", state.Params)
	}
	if state.Settled {
		t.Error("the three unsettled questions are open on a fresh book and state should say so")
	}
	if state.Registration.Required {
		t.Error("a fresh book should not say registration is due")
	}
	if len(state.Defaults.ClientKinds) != 5 || len(state.Defaults.Options) != 4 || len(state.Defaults.LineKinds) != 3 {
		t.Errorf("the pick lists are incomplete: %+v", state.Defaults)
	}
	if len(state.Defaults.StatementCols) == 0 {
		t.Error("the import columns are not published")
	}
}

// The end-to-end path the tool exists for: add a business client, bill it, and
// get back a bill with no GST on it and the client's own liability stated.
func TestBillingABusinessClientChargesNoGST(t *testing.T) {
	srv, _ := newTestServer(t)

	rec := do(t, srv, http.MethodPut, "/api/client", map[string]any{
		"name": "Acme Industries Private Limited", "kind": "business",
		"prevFyTurnover": 5_00_00_000_00, "pan": "AACCA1234C", "tan": "BLRA12345B",
		"payer": "entity", "deductsTds": true,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /api/client = %d: %s", rec.Code, rec.Body)
	}
	client := decode[advocate.Client](t, rec)
	if client.ID == "" {
		t.Fatal("the saved client has no id")
	}

	rec = do(t, srv, http.MethodGet, "/api/treatment?clientId="+client.ID, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/treatment = %d: %s", rec.Code, rec.Body)
	}
	preview := decode[treatmentResponse](t, rec)
	if preview.Treatment.Charge != advocate.RCM {
		t.Fatalf("treatment = %q, want rcm", preview.Treatment.Charge)
	}
	if preview.Treatment.AdvocateChargesGST {
		t.Error("the preview told the advocate to charge GST")
	}

	rec = do(t, srv, http.MethodPut, "/api/invoice", map[string]any{
		"date": "2026-11-10", "clientId": client.ID, "matter": "Writ petition",
		"lines": []map[string]any{
			{"kind": "fee", "description": "Drafting and appearance", "amount": 2_00_000_00},
			{"kind": "disbursement", "description": "Court fee", "amount": 5_000_00},
		},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /api/invoice = %d: %s", rec.Code, rec.Body)
	}
	bill := decode[advocate.BillStatus](t, rec)
	if bill.Number == "" {
		t.Error("the bill was not numbered")
	}
	if bill.GSTCharged != 0 {
		t.Errorf("the bill charges %s of GST", bill.GSTCharged)
	}
	if bill.GSTClientPays != advocate.Rupees(36_000) {
		t.Errorf("the client's own liability = %s, want ₹36,000", bill.GSTClientPays)
	}
	if bill.InvoiceTotal != advocate.Rupees(2_05_000) {
		t.Errorf("invoice total = %s", bill.InvoiceTotal)
	}
	if bill.TDS.Amount != advocate.Rupees(20_000) {
		t.Errorf("TDS = %s, want ₹20,000", bill.TDS.Amount)
	}
	if bill.NetReceivable != advocate.Rupees(1_85_000) {
		t.Errorf("net receivable = %s, want ₹1,85,000", bill.NetReceivable)
	}
	if !strings.Contains(bill.Treatment.InvoiceDeclaration, "reverse charge") {
		t.Errorf("the declaration for the bill is wrong: %q", bill.Treatment.InvoiceDeclaration)
	}

	// And the bills list agrees with the single bill.
	rec = do(t, srv, http.MethodGet, "/api/bills?fy=2026-27", nil)
	bills := decode[billsResponse](t, rec)
	if bills.Totals.Bills != 1 || bills.Totals.GSTClientPays != advocate.Rupees(36_000) {
		t.Errorf("totals = %+v", bills.Totals)
	}
	if bills.Totals.GSTCharged != 0 {
		t.Errorf("the year charged %s of GST, which it must not", bills.Totals.GSTCharged)
	}
}

func TestReconcileOverTheAPIFindsTheMissingCredit(t *testing.T) {
	srv, _ := newTestServer(t)
	client := decode[advocate.Client](t, do(t, srv, http.MethodPut, "/api/client", map[string]any{
		"name": "Acme Industries Private Limited", "kind": "business",
		"aboveThreshold": true, "pan": "AACCA1234C", "tan": "BLRA12345B", "payer": "entity", "deductsTds": true,
	}))
	bill := decode[advocate.BillStatus](t, do(t, srv, http.MethodPut, "/api/invoice", map[string]any{
		"date": "2026-11-10", "clientId": client.ID,
		"lines": []map[string]any{{"kind": "fee", "amount": 2_00_000_00}},
	}))
	if rec := do(t, srv, http.MethodPut, "/api/receipt", map[string]any{
		"invoiceId": bill.InvoiceID, "clientId": client.ID, "date": "2026-11-25",
		"amount": 1_80_000_00, "tdsWithheld": 20_000_00, "mode": "NEFT",
	}); rec.Code != http.StatusOK {
		t.Fatalf("PUT /api/receipt = %d: %s", rec.Code, rec.Body)
	}

	// The tax statement, imported as a CSV, shows only ₹12,000.
	csv := "fy,quarter,deductor_tan,deductor_name,section,amount_paid,tax_deducted\n" +
		"2026-27,Q3,BLRA12345B,Acme Industries Private Limited,1027,200000,12000\n"
	req := httptest.NewRequest(http.MethodPost, "/api/statement.csv?mode=replace", strings.NewReader(csv))
	req.Header.Set("Content-Type", "text/csv")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/statement.csv = %d: %s", rec.Code, rec.Body)
	}
	imported := decode[importResponse](t, rec)
	if imported.Lines != 1 || len(imported.Warnings) != 0 {
		t.Fatalf("import = %+v", imported)
	}

	rec = do(t, srv, http.MethodGet, "/api/reconcile?fy=2026-27", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/reconcile = %d: %s", rec.Code, rec.Body)
	}
	recon := decode[advocate.Reconciliation](t, rec)
	if recon.Totals.MissingCredit != advocate.Rupees(8_000) {
		t.Errorf("missing credit = %s, want ₹8,000", recon.Totals.MissingCredit)
	}
	if len(recon.Unmatched) != 0 {
		t.Errorf("the line should have matched by TAN: %+v", recon.Unmatched)
	}

	// The CSV export carries the same figure.
	rec = do(t, srv, http.MethodGet, "/api/reconcile.csv?fy=2026-27", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "8000.00") {
		t.Errorf("the reconciliation CSV = %d:\n%s", rec.Code, rec.Body)
	}
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/csv") {
		t.Errorf("Content-Type = %q", got)
	}
}

func TestCheckRefusesWithoutAClientAndCatchesWrongGST(t *testing.T) {
	srv, _ := newTestServer(t)
	if rec := do(t, srv, http.MethodPost, "/api/check", map[string]any{
		"clientId": "nobody", "date": "2026-11-10", "fees": 1_00_000_00,
	}); rec.Code != http.StatusNotFound {
		t.Fatalf("a check without a client = %d: %s", rec.Code, rec.Body)
	}

	client := decode[advocate.Client](t, do(t, srv, http.MethodPut, "/api/client", map[string]any{
		"name": "Acme", "kind": "business", "aboveThreshold": true, "payer": "entity", "deductsTds": true,
	}))
	rec := do(t, srv, http.MethodPost, "/api/check", map[string]any{
		"clientId": client.ID, "date": "2026-11-10", "fees": 1_00_000_00,
		"gstShown": 18_000_00, "tdsShown": 10_000_00, "received": 1_08_000_00,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/check = %d: %s", rec.Code, rec.Body)
	}
	verdict := decode[advocate.CheckVerdict](t, rec)
	if verdict.OK {
		t.Error("GST charged under reverse charge was passed as fine")
	}

	// A bill of nothing is refused rather than checked.
	if rec := do(t, srv, http.MethodPost, "/api/check", map[string]any{
		"clientId": client.ID, "date": "2026-11-10",
	}); rec.Code != http.StatusBadRequest {
		t.Errorf("an empty bill = %d", rec.Code)
	}
}

func TestSettingsValidateAndPersist(t *testing.T) {
	srv, store := newTestServer(t)

	rec := do(t, srv, http.MethodPut, "/api/settings", map[string]any{
		"practice": map[string]any{
			"name": "S. Rao", "standing": "senior", "pan": "ABCPR1234K", "invoicePrefix": "SR",
		},
		"params": map[string]any{
			"gstRateBps": 1800, "smallBusinessThreshold": 10_00_000_00,
			"tdsRateBps": 1000, "tdsNoPanRateBps": 2000, "tds194jThreshold": 30_000_00,
			"tdsSection": "194J", "governmentClient": "exempt", "seniorToAdvocate": "rcm",
			"foreignClient": "ask", "roundTdsToRupee": true,
		},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /api/settings = %d: %s", rec.Code, rec.Body)
	}
	state := decode[stateResponse](t, rec)
	if state.Practice.Standing != advocate.SeniorAdvocate {
		t.Errorf("standing = %q", state.Practice.Standing)
	}
	if state.Params.TDS194JThreshold != advocate.Rupees(30_000) {
		t.Errorf("threshold = %s", state.Params.TDS194JThreshold)
	}
	store.Read(func(book *advocate.Register) {
		if book.Params.SmallBusinessThreshold != advocate.Rupees(10_00_000) {
			t.Errorf("the lower State threshold was not saved: %s", book.Params.SmallBusinessThreshold)
		}
	})

	// A rate that cannot halve into CGST and SGST is refused, and nothing
	// changes.
	rec = do(t, srv, http.MethodPut, "/api/settings", map[string]any{
		"params": map[string]any{"gstRateBps": 1801, "smallBusinessThreshold": 10_00_000_00,
			"tdsRateBps": 1000, "tdsNoPanRateBps": 2000, "tds194jThreshold": 30_000_00,
			"tdsSection": "194J"},
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("an odd GST rate = %d: %s", rec.Code, rec.Body)
	}
	store.Read(func(book *advocate.Register) {
		if book.Params.GSTRateBps != 1800 {
			t.Errorf("a refused edit changed the rate to %d", book.Params.GSTRateBps)
		}
	})
}

func TestBadRequestsAreRefusedNotCrashed(t *testing.T) {
	srv, _ := newTestServer(t)
	cases := []struct {
		method, target string
		body           any
		want           int
	}{
		{http.MethodPut, "/api/client", map[string]any{"name": ""}, http.StatusBadRequest},
		{http.MethodPut, "/api/client", map[string]any{"name": "X", "surprise": 1}, http.StatusBadRequest},
		{http.MethodPut, "/api/invoice", map[string]any{"date": "2026-11-10"}, http.StatusBadRequest},
		{http.MethodPut, "/api/receipt", map[string]any{"date": "2026-11-10"}, http.StatusBadRequest},
		{http.MethodPut, "/api/statement-row", map[string]any{"fy": "2026"}, http.StatusBadRequest},
		{http.MethodDelete, "/api/client", nil, http.StatusBadRequest},
		{http.MethodDelete, "/api/client?id=nope", nil, http.StatusNotFound},
		{http.MethodDelete, "/api/invoice?id=nope", nil, http.StatusNotFound},
		{http.MethodGet, "/api/bill?id=nope", nil, http.StatusNotFound},
		{http.MethodGet, "/api/treatment?clientId=nope", nil, http.StatusNotFound},
		{http.MethodGet, "/api/next-number?date=nonsense", nil, http.StatusBadRequest},
	}
	for _, c := range cases {
		rec := do(t, srv, c.method, c.target, c.body)
		if rec.Code != c.want {
			t.Errorf("%s %s = %d, want %d: %s", c.method, c.target, rec.Code, c.want, rec.Body)
		}
		if !strings.Contains(rec.Body.String(), "error") {
			t.Errorf("%s %s gave no error message: %s", c.method, c.target, rec.Body)
		}
	}
}

func TestStatementImportReportsTheLinesItCouldNotRead(t *testing.T) {
	srv, _ := newTestServer(t)
	csv := "fy,deductor_tan,deductor_name,amount_paid,tax_deducted\n" +
		"2026-27,BLRA12345B,Acme,200000,20000\n" +
		"2026-27,BLRA12345B,Acme,200000,not a number\n"
	req := httptest.NewRequest(http.MethodPost, "/api/statement.csv", strings.NewReader(csv))
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST = %d: %s", rec.Code, rec.Body)
	}
	out := decode[importResponse](t, rec)
	if out.Lines != 1 {
		t.Errorf("imported %d lines, want 1", out.Lines)
	}
	if len(out.Warnings) != 1 || !strings.Contains(out.Warnings[0], "line 3") {
		t.Errorf("warnings = %v", out.Warnings)
	}
	if out.Mode != "replace" {
		t.Errorf("the default mode is %q; a 26AS download replaces", out.Mode)
	}
}

func TestExportsAndTemplateAreServedAsCSV(t *testing.T) {
	srv, _ := newTestServer(t)
	for _, target := range []string{"/api/bills.csv", "/api/reconcile.csv", "/api/statement-template.csv"} {
		rec := do(t, srv, http.MethodGet, target, nil)
		if rec.Code != http.StatusOK {
			t.Errorf("GET %s = %d", target, rec.Code)
		}
		if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/csv") {
			t.Errorf("GET %s Content-Type = %q", target, got)
		}
		if !strings.Contains(rec.Header().Get("Content-Disposition"), "attachment") {
			t.Errorf("GET %s is not offered as a download", target)
		}
		if rec.Body.Len() == 0 {
			t.Errorf("GET %s served nothing", target)
		}
	}
}

func TestEverythingSurvivesAReopen(t *testing.T) {
	srv, store := newTestServer(t)
	client := decode[advocate.Client](t, do(t, srv, http.MethodPut, "/api/client", map[string]any{
		"name": "Acme", "kind": "business", "aboveThreshold": true, "tan": "BLRA12345B", "payer": "entity", "deductsTds": true,
	}))
	do(t, srv, http.MethodPut, "/api/invoice", map[string]any{
		"date": "2026-11-10", "clientId": client.ID,
		"lines": []map[string]any{{"kind": "fee", "amount": 2_00_000_00}},
	})

	reopened, err := OpenStore(store.Path())
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	reopened.Read(func(book *advocate.Register) {
		if len(book.Clients) != 1 || len(book.Invoices) != 1 {
			t.Fatalf("reopened with %d clients and %d bills", len(book.Clients), len(book.Invoices))
		}
		bills := book.Bills()
		if bills[0].GSTCharged != 0 || bills[0].GSTClientPays != advocate.Rupees(36_000) {
			t.Errorf("the reopened bill prices differently: charged %s, client %s",
				bills[0].GSTCharged, bills[0].GSTClientPays)
		}
	})
}

func TestAnUntickedDeductionBoxIsKept(t *testing.T) {
	srv, _ := newTestServer(t)
	for name, body := range map[string]map[string]any{
		"unticked": {"name": "Nil Certificate Ltd", "kind": "business", "payer": "entity", "deductsTds": false},
		"not sent": {"name": "Acme", "kind": "business", "payer": "entity"},
	} {
		saved := decode[advocate.Client](t, do(t, srv, http.MethodPut, "/api/client", body))
		if saved.ID == "" || saved.DeductsTDS != (name == "not sent") {
			t.Errorf("%s: saved %+v", name, saved)
		}
	}
}

func TestAnswersFromAYearOnKeepLastYearsBills(t *testing.T) {
	srv, _ := newTestServer(t)
	body := map[string]any{"name": "Sharma Traders", "kind": "business", "payer": "large", "aboveThreshold": true, "deductsTds": true}
	client := decode[advocate.Client](t, do(t, srv, http.MethodPut, "/api/client", body))
	do(t, srv, http.MethodPut, "/api/invoice", map[string]any{
		"date": "2025-06-01", "clientId": client.ID, "lines": []map[string]any{{"kind": "fee", "amount": 1_00_000_00}},
	})
	body["id"], body["payer"], body["deductsTds"] = client.ID, "small", false
	if rec := do(t, srv, http.MethodPut, "/api/client", body); rec.Code != http.StatusBadRequest {
		t.Fatalf("last year's bill changed without a word: %d %s", rec.Code, rec.Body)
	}
	body["since"] = "2026-27"
	if rec := do(t, srv, http.MethodPut, "/api/client", body); rec.Code != http.StatusOK {
		t.Fatalf("PUT /api/client = %d: %s", rec.Code, rec.Body)
	}
	bills := decode[billsResponse](t, do(t, srv, http.MethodGet, "/api/bills?fy=2025-26", nil))
	if bills.Totals.TDS != advocate.Rupees(10_000) {
		t.Errorf("last year's deduction = %s", bills.Totals.TDS)
	}
}

func TestAnEmptyDataFileIsRefused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "book.json")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(path); err == nil || !strings.Contains(err.Error(), "backup") {
		t.Errorf("an empty data file opened as a new book: %v", err)
	}
}

func TestAFailedSaveLeavesTheBookAlone(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "file-not-folder")
	if err := os.WriteFile(folder, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	store := &Store{path: filepath.Join(folder, "book.json"), book: advocate.New()}
	if err := store.Write(func(book *advocate.Register) error {
		_, err := book.PutClient(advocate.Client{Name: "Acme"})
		return err
	}); err == nil {
		t.Fatal("the save should have failed")
	}
	if n := len(store.book.Clients); n != 0 {
		t.Errorf("the book holds %d clients that are not on disk", n)
	}
}
