package invoices_test

import (
	"github.com/adirkuhn/commerceos/domain/fx"

	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	geninvoices "github.com/adirkuhn/commerceos/api/invoices"
	appdocuments "github.com/adirkuhn/commerceos/application/documents"
	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/layouts"
	"github.com/adirkuhn/commerceos/domain/paymentmethods"
	"github.com/adirkuhn/commerceos/domain/workflows"
	dochttp "github.com/adirkuhn/commerceos/infrastructure/handlers/documents"
	invoicehandler "github.com/adirkuhn/commerceos/infrastructure/handlers/invoices"
)

func init() { gin.SetMode(gin.TestMode) }

type stubService struct {
	inv       invoices.Invoice
	err       error
	gotInput  appinvoices.DraftInput
	gotID     string
	filter    invoices.Filter
	state     invoices.PaymentState
	payment   appinvoices.PaymentInput
	gotSubID  string
	gotLayout *string
	gotFlow   *string
	orderPay  appinvoices.OrderPayment
	gotRate   *int64
	calls     []string
	ext       appinvoices.ExternalInput
	upload    *appinvoices.Upload
	dropFile  bool
	original  *appinvoices.Original
}

func (s *stubService) SetLayout(_ context.Context, id string, layoutID *string) (*invoices.Invoice, error) {
	s.gotID, s.gotLayout = id, layoutID
	return s.result("layout")
}

func (s *stubService) SetWorkflow(_ context.Context, id string, workflowID *string) (*invoices.Invoice, error) {
	s.gotID, s.gotFlow = id, workflowID
	return s.result("workflow")
}

func (s *stubService) SetExchangeRate(_ context.Context, id string, micros *int64) (*invoices.Invoice, error) {
	s.gotID, s.gotRate = id, micros
	inv, err := s.result("exchange_rate")
	if inv != nil {
		inv.FXRateMicros = micros
	}
	return inv, err
}

func (s *stubService) SetSenderIdentity(_ context.Context, id string, identityID *string) (*invoices.Invoice, error) {
	s.gotID, s.gotLayout = id, identityID
	return s.result("sender")
}

func (s *stubService) result(call string) (*invoices.Invoice, error) {
	s.calls = append(s.calls, call)
	if s.err != nil {
		return nil, s.err
	}
	inv := s.inv
	return &inv, nil
}
func (s *stubService) Preview(_ context.Context, in appinvoices.DraftInput) (*invoices.Invoice, error) {
	s.gotInput = in
	inv, err := s.result("preview")
	if inv != nil {
		inv.Language = in.Language
	}
	return inv, err
}
func (s *stubService) CreateDraft(_ context.Context, in appinvoices.DraftInput) (*invoices.Invoice, error) {
	s.gotInput = in
	return s.result("create")
}
func (s *stubService) UpdateDraft(_ context.Context, id string, in appinvoices.DraftInput) (*invoices.Invoice, error) {
	s.gotID, s.gotInput = id, in
	return s.result("update")
}
func (s *stubService) IssueByHand(_ context.Context, id string) (*invoices.Invoice, error) {
	s.gotID = id
	return s.result("issue")
}
func (s *stubService) OrderPayment(_ context.Context, id string) (*appinvoices.OrderPayment, error) {
	s.gotID = id
	s.calls = append(s.calls, "orderPayment")
	if s.err != nil {
		return nil, s.err
	}
	return &s.orderPay, nil
}
func (s *stubService) SettleFromOrder(_ context.Context, id string) (*invoices.Invoice, error) {
	s.gotID = id
	return s.result("settle")
}
func (s *stubService) DeleteDraft(_ context.Context, id string) error {
	s.gotID = id
	_, err := s.result("delete")
	return err
}
func (s *stubService) Get(_ context.Context, id string) (*invoices.Invoice, error) {
	s.gotID = id
	return s.result("get")
}
func (s *stubService) RecordPayment(_ context.Context, id string, in appinvoices.PaymentInput) (*invoices.Invoice, error) {
	s.gotID, s.payment = id, in
	return s.result("recordPayment")
}
func (s *stubService) DeletePayment(_ context.Context, id, paymentID string) (*invoices.Invoice, error) {
	s.gotID, s.gotSubID = id, paymentID
	return s.result("deletePayment")
}
func (s *stubService) CreateCreditNote(_ context.Context, id string) (*invoices.Invoice, error) {
	s.gotID = id
	return s.result("creditNote")
}
func (s *stubService) List(_ context.Context, f invoices.Filter, state invoices.PaymentState) ([]invoices.Invoice, int, error) {
	s.filter, s.state = f, state
	if s.err != nil {
		return nil, 0, s.err
	}
	return []invoices.Invoice{s.inv}, 120, nil
}
func (s *stubService) FindBySalesOrder(_ context.Context, id string) (*invoices.Invoice, error) {
	s.gotID = id
	return s.result("findByOrder")
}
func (s *stubService) FromOrder(_ context.Context, id string) (*invoices.Invoice, error) {
	s.gotID = id
	return s.result("fromOrder")
}
func (s *stubService) Reminders(_ context.Context, id string) ([]invoices.Reminder, error) {
	s.gotID = id
	if s.err != nil {
		return nil, s.err
	}
	return []invoices.Reminder{{ID: "rem-1", InvoiceID: id, Number: 1, SentAt: time.Date(2026, 11, 22, 6, 0, 0, 0, time.UTC)}}, nil
}

func vatID() *string { v := "vat-21"; return &v }

func issued() invoices.Invoice {
	issue := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	due := issue.AddDate(0, 0, 14)
	return invoices.Invoice{
		ID: "inv-1", Number: "2026-0001", Status: invoices.Issued, Currency: "EUR", Language: "nl", PaymentTermDays: 14,
		BillTo: invoices.BillTo{Name: "Jan Voorbeeld"}, IssueDate: &issue, DueDate: &due,
		Lines: []invoices.Line{{ID: "l1", Description: "Coffee beans", QuantityMilli: 2000, UnitPriceMinor: 1250, VATCodeID: vatID(), VATRateBasisPoints: 900}},
	}
}

// stubDocs prints "%PDF-x" and records what it was asked to send.
type stubDocs struct {
	sentID   string
	sent     invoices.SendRequest
	err      error
	workflow workflows.Workflow
	saysPaid bool
	template string
}

func (d *stubDocs) InvoicePDF(_ context.Context, id string) (*appdocuments.File, error) {
	if d.err != nil {
		return nil, d.err
	}
	return &appdocuments.File{Name: "Café Zé - " + id + ".pdf", Data: []byte("%PDF-x")}, nil
}

func (d *stubDocs) SendIssued(_ context.Context, id string, in invoices.SendRequest) (*invoices.Send, error) {
	d.sentID, d.sent = id, in
	if d.err != nil {
		return nil, d.err
	}
	s, err := invoices.NewSend(id, in, "user-1", time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC))
	if err == nil && s.Sending() {
		s.MarkSent(time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC))
	}
	return s, err
}

func (d *stubDocs) InvoiceEmail(_ context.Context, id string) (*appdocuments.InvoiceEmail, error) {
	if d.err != nil {
		return nil, d.err
	}
	return &appdocuments.InvoiceEmail{To: []string{"billing@example.com"}, Subject: "Invoice {invoice_number}", Body: "Hello", Language: "en",
		Values: map[workflows.Placeholder]string{workflows.PInvoiceNumber: id}, Workflow: d.workflow, TemplateKey: d.template}, nil
}

func (d *stubDocs) InvoiceSends(_ context.Context, id string) ([]invoices.Send, error) {
	if d.err != nil {
		return nil, d.err
	}
	at := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
	return []invoices.Send{{ID: "s-1", InvoiceID: id, Method: invoices.SendEmail, ScheduledFor: &at, Recipients: []string{"a@example.com"}, Subject: "x",
		CreatedAt: at.Add(-time.Hour)}}, nil
}

func (d *stubDocs) CancelSend(_ context.Context, invoiceID, sendID string) (*invoices.Send, error) {
	d.sentID = sendID
	if d.err != nil {
		return nil, d.err
	}
	at := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
	return &invoices.Send{ID: sendID, InvoiceID: invoiceID, Method: invoices.SendEmail, ScheduledFor: &at, CancelledAt: &at}, nil
}

func (d *stubDocs) InvoiceUBL(_ context.Context, id string) (*appdocuments.File, error) {
	if d.err != nil {
		return nil, d.err
	}
	return &appdocuments.File{Name: "Café Zé - " + id + ".xml", Data: []byte("<Invoice/>")}, nil
}

func (d *stubDocs) SendReminder(_ context.Context, id string) (*invoices.Reminder, error) {
	d.sentID = id
	if d.err != nil {
		return nil, d.err
	}
	return &invoices.Reminder{ID: "rem-2", InvoiceID: id, Number: 2, SentAt: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC), Manual: true}, nil
}

func (d *stubDocs) InvoicePayment(_ context.Context, id string) (*appdocuments.Payment, error) {
	if d.err != nil {
		return nil, d.err
	}
	return &appdocuments.Payment{Text: "Pay " + id + ".", Reference: "RF3120260001", Workflow: d.workflow, Language: "en", Template: "Pay {invoice_number}.", Editable: true, SaysPaid: d.saysPaid}, nil
}

func (d *stubDocs) DraftPayment(_ context.Context, inv invoices.Invoice) (*appdocuments.Payment, error) {
	if d.err != nil {
		return nil, d.err
	}
	return &appdocuments.Payment{Text: "Pay in " + inv.Language + ".", Reference: "RF6320260007", Provisional: true, Workflow: d.workflow,
		Language: inv.Language, Template: "Betaal {amount}.", Editable: true}, nil
}

var docs = &stubDocs{}

func serve(s *stubService, method, path string, body any) *httptest.ResponseRecorder {
	return serveWith(s, method, path, body)
}

// serveWith serves any service the handler takes, e.g. with recurring
// invoices.
func serveWith(s interface {
	invoicehandler.Service
}, method, path string, body any) *httptest.ResponseRecorder {
	r := gin.New()
	geninvoices.RegisterHandlers(r.Group("/api/v1"), invoicehandler.NewHandler(s, docs).WithClock(func() time.Time {
		return time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	}))
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func decode(t *testing.T, w *httptest.ResponseRecorder) geninvoices.Invoice {
	t.Helper()
	var body geninvoices.InvoiceResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body), w.Body.String())
	require.NotNil(t, body.Data)
	return *body.Data
}

func TestGetInvoice_ShowsLinesTotalsAndOverdue(t *testing.T) {
	w := serve(&stubService{inv: issued()}, http.MethodGet, "/api/v1/invoices/inv-1", nil)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	got := decode(t, w)
	assert.Equal(t, "2026-0001", got.Number)
	assert.True(t, got.Overdue, "due 15 Nov, today 26 Nov")
	assert.Equal(t, "2026-11-15", got.DueDate.String())
	require.Len(t, got.Lines, 1)
	assert.Equal(t, int64(2500), got.Lines[0].AmountMinor)
	assert.Equal(t, int64(2725), got.Totals.GrossMinor)
	assert.Equal(t, []geninvoices.RateTotal{{RateBasisPoints: 900, NetMinor: 2500, VatMinor: 225}}, got.Totals.ByRate)
}

func TestGetInvoice_ACopiedLineShowsItsAmountsAndAUnitPriceToTheCent(t *testing.T) {
	inv := issued()
	l := invoices.Line{ID: "line-1", Description: "Product E", QuantityMilli: 5000, VATRateBasisPoints: 900}
	l.SetCopied(913, 82, false)
	inv.Lines = []invoices.Line{l}

	w := serve(&stubService{inv: inv}, http.MethodGet, "/api/v1/invoices/inv-1", nil)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	got := decode(t, w)
	require.Len(t, got.Lines, 1)
	assert.Equal(t, "1.83", got.Lines[0].UnitPrice, "to the cent (#338); the line keeps its 9.13")
	assert.Equal(t, int64(183), got.Lines[0].UnitPriceMinor)
	assert.Equal(t, int64(913), got.Lines[0].AmountMinor)
	assert.Equal(t, int64(913), *got.Lines[0].NetMinor)
	assert.Equal(t, int64(82), *got.Lines[0].VatMinor)
	assert.Equal(t, int64(995), got.Totals.GrossMinor)
}

func TestCreateInvoice_PassesTheDraft(t *testing.T) {
	s := &stubService{inv: invoices.Invoice{ID: "inv-2", Status: invoices.Draft, Currency: "EUR", Language: "en", Lines: []invoices.Line{}}}

	w := serve(s, http.MethodPost, "/api/v1/invoices", map[string]any{
		"customer_id": "cust-1", "reference": "PO-7", "payment_term_days": 7, "language": "nl", "issue_date": "2026-11-20",
		"lines": []map[string]any{{"id": "line-9", "description": "Coffee beans", "quantity_milli": 1500, "unit_price_minor": 1250, "vat_code_id": "vat-21"}},
	})

	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.Equal(t, "line-9", s.gotInput.Lines[0].ID, "the saved line it is")
	in := s.gotInput
	assert.Equal(t, "cust-1", *in.CustomerID)
	assert.Equal(t, "PO-7", in.Reference)
	assert.Equal(t, 7, *in.PaymentTermDays)
	assert.Equal(t, "nl", in.Language)
	assert.Equal(t, time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC), *in.IssueDate)
	require.Len(t, in.Lines, 1)
	assert.Equal(t, int64(1500), in.Lines[0].QuantityMilli)
	assert.Equal(t, "vat-21", *in.Lines[0].VATCodeID)
	assert.Nil(t, in.BillTo)
	got := decode(t, w)
	assert.Equal(t, []geninvoices.Line{}, got.Lines, "never null")
	assert.Nil(t, got.IssueDate)
}

func TestListInvoices_Filters(t *testing.T) {
	s := &stubService{inv: issued()}

	w := serve(s, http.MethodGet, "/api/v1/invoices?status=issued&q=jan&customer_id=cust-1", nil)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, invoices.Filter{Status: invoices.Issued, Query: "jan", CustomerID: "cust-1", Page: 1, PerPage: 50}, s.filter)
	assert.Equal(t, invoices.StateNone, s.state)

	w = serve(s, http.MethodGet, "/api/v1/invoices?state=overdue", nil)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, invoices.StateOverdue, s.state)

	w = serve(s, http.MethodGet, "/api/v1/invoices?rule_payment_failed=true", nil)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.True(t, s.filter.RulePaymentFailed)
}

func TestListInvoices_Pages(t *testing.T) {
	s := &stubService{inv: issued()}

	w := serve(s, http.MethodGet, "/api/v1/invoices?page=3&per_page=20", nil)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, 3, s.filter.Page)
	assert.Equal(t, 20, s.filter.PerPage)
	var body geninvoices.InvoiceListResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, 120, body.Meta.Total)
	assert.Equal(t, 3, body.Meta.Page)
	assert.Equal(t, 20, body.Meta.PerPage)
	assert.Len(t, body.Data, 1)

	serve(s, http.MethodGet, "/api/v1/invoices?per_page=500", nil)
	assert.Equal(t, 200, s.filter.PerPage, "held to the contract's maximum")
}

func TestGetInvoice_ShowsSettlementPaymentsAndCreditNotes(t *testing.T) {
	inv := issued()
	inv.Payments = []invoices.Payment{{ID: "pay-1", PaidOn: time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC), AmountMinor: 1000, Note: "transfer"}}
	inv.CreditNotes = []invoices.CreditNoteRef{{ID: "cn-1", Number: "2026-0002", IssueDate: time.Date(2026, 11, 21, 0, 0, 0, 0, time.UTC), GrossMinor: -725}}

	got := decode(t, serve(&stubService{inv: inv}, http.MethodGet, "/api/v1/invoices/inv-1", nil))

	require.NotNil(t, got.Settlement)
	assert.Equal(t, geninvoices.Settlement{CreditedMinor: -725, PaidMinor: 1000, BalanceMinor: 1000, State: geninvoices.Overdue}, *got.Settlement)
	require.Len(t, got.Payments, 1)
	assert.Equal(t, "2026-11-20", got.Payments[0].PaidOn.String())
	assert.Equal(t, "transfer", got.Payments[0].Note)
	require.Len(t, got.CreditNotes, 1)
	assert.Equal(t, "2026-0002", got.CreditNotes[0].Number)
	assert.Nil(t, got.CreditsInvoiceId)
}

// A negative payment names the order refund it records paid back (#295).
func TestGetInvoice_ARefundsPaymentNamesTheRefund(t *testing.T) {
	inv := issued()
	inv.Payments = []invoices.Payment{
		{ID: "pay-1", PaidOn: time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC), AmountMinor: 3270},
		{ID: "pay-2", PaidOn: time.Date(2026, 11, 22, 0, 0, 0, 0, time.UTC), AmountMinor: -545, Note: "Refund Product B, order CO-1042",
			Refund: &invoices.PaymentRefund{ID: "r-1", SalesOrderID: "order-1", OrderNumber: "CO-1042", ItemName: "Product B", Quantity: 1}},
	}

	w := serve(&stubService{inv: inv}, http.MethodGet, "/api/v1/invoices/inv-1", nil)
	got := decode(t, w)

	require.Len(t, got.Payments, 2)
	assert.Nil(t, got.Payments[0].Refund)
	require.NotNil(t, got.Payments[1].Refund)
	assert.Equal(t, geninvoices.PaymentRefund{Id: "r-1", SalesOrderId: "order-1", OrderNumber: "CO-1042", ItemName: "Product B", Quantity: 1}, *got.Payments[1].Refund)
}

func TestGetInvoice_ADraftSaysWhetherItsRefundsAreToBeChecked(t *testing.T) {
	inv := issued()
	inv.Status, inv.LinesEdited, inv.RefundReview = invoices.Draft, true, true

	got := decode(t, serve(&stubService{inv: inv}, http.MethodGet, "/api/v1/invoices/inv-1", nil))

	require.NotNil(t, got.LinesEdited)
	assert.True(t, *got.LinesEdited)
	require.NotNil(t, got.RefundReview)
	assert.True(t, *got.RefundReview)
}

func TestGetInvoice_DraftsAndCreditNotesHaveNoSettlement(t *testing.T) {
	credited := "inv-1"
	note := issued()
	note.CreditsInvoiceID, note.CreditsNumber = &credited, "2026-0001"

	w := serve(&stubService{inv: note}, http.MethodGet, "/api/v1/invoices/cn-1", nil)

	got := decode(t, w)
	assert.Nil(t, got.Settlement)
	assert.Equal(t, "inv-1", *got.CreditsInvoiceId)
	assert.Equal(t, "2026-0001", got.CreditsInvoiceNumber)
	assert.False(t, got.Overdue)
	assert.Contains(t, w.Body.String(), `"payments":[]`)
	assert.Contains(t, w.Body.String(), `"credit_notes":[]`)
}

func TestRecordPayment(t *testing.T) {
	s := &stubService{inv: issued()}

	w := serve(s, http.MethodPost, "/api/v1/invoices/inv-1/payments", map[string]any{"paid_on": "2026-11-25", "amount_minor": -500, "note": "refund"})

	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.Equal(t, "inv-1", s.gotID)
	assert.Equal(t, appinvoices.PaymentInput{PaidOn: time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC), AmountMinor: -500, Note: "refund"}, s.payment)
}

func TestDeletePaymentAndCreditNote_RouteToTheService(t *testing.T) {
	s := &stubService{inv: issued()}
	assert.Equal(t, http.StatusOK, serve(s, http.MethodDelete, "/api/v1/invoices/inv-1/payments/pay-1", nil).Code)
	assert.Equal(t, "pay-1", s.gotSubID)
	assert.Equal(t, http.StatusCreated, serve(s, http.MethodPost, "/api/v1/invoices/inv-1/credit-note", nil).Code)
	assert.Equal(t, []string{"deletePayment", "creditNote"}, s.calls)
}

func TestListInvoices_ByOrderIsZeroOrOne(t *testing.T) {
	s := &stubService{inv: issued()}
	w := serve(s, http.MethodGet, "/api/v1/invoices?sales_order_id=order-1", nil)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "order-1", s.gotID)
	assert.Contains(t, w.Body.String(), `"number":"2026-0001"`)

	none := &stubService{err: fmt.Errorf("findOrderInvoice: %w", invoices.ErrNotFound)}
	w = serve(none, http.MethodGet, "/api/v1/invoices?sales_order_id=order-2", nil)
	require.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"data":[],"meta":{"total":0,"page":1,"per_page":50}}`, w.Body.String())
}

func TestActions_RouteToTheService(t *testing.T) {
	s := &stubService{inv: issued()}
	assert.Equal(t, http.StatusOK, serve(s, http.MethodPut, "/api/v1/invoices/inv-1", map[string]any{}).Code)
	assert.Equal(t, http.StatusOK, serve(s, http.MethodPost, "/api/v1/invoices/inv-1/issue", nil).Code)
	assert.Equal(t, http.StatusOK, serve(s, http.MethodDelete, "/api/v1/invoices/inv-1", nil).Code)
	assert.Equal(t, http.StatusCreated, serve(s, http.MethodPost, "/api/v1/invoices/from-order", map[string]any{"sales_order_id": "order-1"}).Code)
	assert.Equal(t, []string{"update", "issue", "delete", "fromOrder"}, s.calls)
}

func TestInvoiceOrderPayment(t *testing.T) {
	ledger := "la-revolut"
	s := &stubService{inv: issued(), orderPay: appinvoices.OrderPayment{State: appinvoices.OrderPaymentNoAccount, Method: "revolut_cc", MethodName: "Revolut card",
		Channel: "woocommerce", OrderNumber: "29675", AmountMinor: 7197, OrderTotalMinor: 7197, LedgerAccountID: &ledger, Note: "Webshop revolut_cc, order 29675"}}

	w := serve(s, http.MethodGet, "/api/v1/invoices/inv-1/order-payment", nil)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.JSONEq(t, `{"data":{"state":"no_account","method":"revolut_cc","method_name":"Revolut card","channel":"woocommerce","order_number":"29675",
		"paid_on":null,"amount_minor":7197,"order_total_minor":7197,"note":"Webshop revolut_cc, order 29675"}}`, w.Body.String())

	s.orderPay = appinvoices.OrderPayment{State: appinvoices.OrderPaymentReady, PaidOn: time.Date(2026, 11, 21, 0, 0, 0, 0, time.UTC)}
	w = serve(s, http.MethodGet, "/api/v1/invoices/inv-1/order-payment", nil)
	assert.Contains(t, w.Body.String(), `"paid_on":"2026-11-21"`)

	w = serve(s, http.MethodPost, "/api/v1/invoices/inv-1/order-payment", nil)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "inv-1", s.gotID)
	assert.Equal(t, "settle", s.calls[len(s.calls)-1])

	for err, code := range map[error]int{
		paymentmethods.ErrNoAccount: http.StatusUnprocessableEntity, paymentmethods.ErrAccountNotBooked: http.StatusUnprocessableEntity,
		invoices.ErrOrderPaymentDiffers: http.StatusUnprocessableEntity, invoices.ErrOrderNotPaid: http.StatusConflict,
	} {
		w := serve(&stubService{err: fmt.Errorf("settleInvoiceFromOrder: %w", err)}, http.MethodPost, "/api/v1/invoices/inv-1/order-payment", nil)
		assert.Equal(t, code, w.Code, err.Error())
	}
}

func TestErrors_MapToStatusAndCode(t *testing.T) {
	cases := map[error]int{
		invoices.ErrNotFound:             http.StatusNotFound,
		invoices.ErrNotDraft:             http.StatusConflict,
		invoices.ErrOrderAlreadyInvoiced: http.StatusConflict,
		invoices.ErrOrderFullyRefunded:   http.StatusConflict,
		invoices.ErrNoLines:              http.StatusUnprocessableEntity,
		invoices.ErrUnknownVATCode:       http.StatusUnprocessableEntity,
		invoices.ErrBillToMissing:        http.StatusUnprocessableEntity,
		invoices.ErrPaymentNotFound:      http.StatusNotFound,
		invoices.ErrNotIssued:            http.StatusConflict,
		invoices.ErrPaymentOnCreditNote:  http.StatusConflict,
		invoices.ErrCreditOfCreditNote:   http.StatusConflict,
		invoices.ErrNothingToCredit:      http.StatusConflict,
		invoices.ErrPaymentZero:          http.StatusUnprocessableEntity,
		invoices.ErrPaymentInFuture:      http.StatusUnprocessableEntity,
		invoices.ErrCreditNotNegative:    http.StatusUnprocessableEntity,
		invoices.ErrCreditExceedsInvoice: http.StatusUnprocessableEntity,
	}
	for domainErr, status := range cases {
		t.Run(domainErr.Error(), func(t *testing.T) {
			w := serve(&stubService{err: fmt.Errorf("issueInvoice: %w", domainErr)}, http.MethodPost, "/api/v1/invoices/inv-1/issue", nil)

			require.Equal(t, status, w.Code, w.Body.String())
			code, _, _ := errs.CodeOf(domainErr)
			assert.Contains(t, w.Body.String(), code)
		})
	}

	w := serve(&stubService{err: fmt.Errorf("boom: secret dsn")}, http.MethodGet, "/api/v1/invoices/inv-1", nil)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.NotContains(t, w.Body.String(), "secret")
}

func TestGetInvoicePdf(t *testing.T) {
	*docs = stubDocs{}
	w := serve(&stubService{}, http.MethodGet, "/api/v1/invoices/inv-1/pdf", nil)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "application/pdf", w.Header().Get("Content-Type"))
	// The name in UTF-8 (filename*), and in ASCII for older readers.
	assert.Equal(t, `inline; filename="Cafe Ze - inv-1.pdf"; filename*=UTF-8''Caf%C3%A9%20Z%C3%A9%20-%20inv-1.pdf`, w.Header().Get("Content-Disposition"))
	assert.Equal(t, "%PDF-x", w.Body.String())
}

func TestGetInvoicePayment(t *testing.T) {
	*docs = stubDocs{workflow: workflows.Workflow{ID: "wf-1", Name: "Trade"}}
	w := serve(&stubService{}, http.MethodGet, "/api/v1/invoices/inv-1/payment", nil)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.JSONEq(t, `{"data":{"text":"Pay inv-1.","reference":"RF3120260001","provisional":false,"workflow_id":"wf-1","workflow_name":"Trade",
		"language":"en","template":"Pay {invoice_number}.","editable":true,"says_paid":false}}`, w.Body.String())

	*docs = stubDocs{workflow: workflows.Standard("t-1"), saysPaid: true}
	w = serve(&stubService{}, http.MethodGet, "/api/v1/invoices/inv-1/payment", nil)
	assert.Contains(t, w.Body.String(), `"workflow_id":null`, "the standard workflow, not stored")
	assert.Contains(t, w.Body.String(), `"says_paid":true`, "issued with the paid text")

	*docs = stubDocs{err: invoices.ErrExternalNotHere}
	assert.Equal(t, http.StatusConflict, serve(&stubService{}, http.MethodGet, "/api/v1/invoices/inv-1/payment", nil).Code)
	*docs = stubDocs{}
}

func TestPreviewInvoicePayment(t *testing.T) {
	*docs = stubDocs{workflow: workflows.Workflow{ID: "wf-1", Name: "Trade"}}
	s := &stubService{}

	w := serve(s, http.MethodPost, "/api/v1/invoices/payment-preview", map[string]any{"language": "nl", "workflow_id": "wf-1"})

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, []string{"preview"}, s.calls, "nothing saved")
	require.NotNil(t, s.gotInput.WorkflowID)
	assert.Equal(t, "wf-1", *s.gotInput.WorkflowID)
	assert.JSONEq(t, `{"data":{"text":"Pay in nl.","reference":"RF6320260007","provisional":true,"workflow_id":"wf-1","workflow_name":"Trade",
		"language":"nl","template":"Betaal {amount}.","editable":true,"says_paid":false}}`, w.Body.String())

	s = &stubService{err: invoices.ErrInvalidLanguage}
	assert.Equal(t, http.StatusUnprocessableEntity, serve(s, http.MethodPost, "/api/v1/invoices/payment-preview", map[string]any{"language": "nl"}).Code)
	*docs = stubDocs{}
}

func TestSendInvoice(t *testing.T) {
	*docs = stubDocs{}
	w := serve(&stubService{}, http.MethodPost, "/api/v1/invoices/inv-1/send", map[string]any{"method": "email",
		"recipients": []string{"jan@example.com", "b@example.com"}, "subject": "Factuur", "body": "Hallo", "attach_ubl": true,
		"idempotency_key": "click-1"})

	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.Equal(t, "inv-1", docs.sentID)
	assert.Equal(t, invoices.SendRequest{Method: invoices.SendEmail, Recipients: []string{"jan@example.com", "b@example.com"}, Subject: "Factuur", Body: "Hallo", AttachUBL: true,
		IdempotencyKey: "click-1"}, docs.sent)
	assert.JSONEq(t, `{"data":{"id":"","method":"email","attach_ubl":true,"scheduled_for":null,"sent_at":"2026-12-02T09:00:00Z","failed_at":null,"cancelled_at":null,
		"waiting":false,"state":"sent","recipients":["jan@example.com","b@example.com"],"created_at":"2026-12-02T09:00:00Z"}}`, w.Body.String(), "who it went to is kept")

	*docs = stubDocs{err: invoices.ErrSendKeyReused}
	assert.Equal(t, http.StatusConflict, serve(&stubService{}, http.MethodPost, "/api/v1/invoices/inv-1/send", map[string]any{"method": "manual", "idempotency_key": "click-1"}).Code)
	*docs = stubDocs{err: invoices.ErrSendKey}
	assert.Equal(t, http.StatusUnprocessableEntity, serve(&stubService{}, http.MethodPost, "/api/v1/invoices/inv-1/send", map[string]any{"method": "manual"}).Code)
	*docs = stubDocs{}
}

func TestInvoiceSends_listCancelEmailUBL(t *testing.T) {
	*docs = stubDocs{workflow: workflows.Workflow{ID: "wf-1", Name: "Trade"}}

	w := serve(&stubService{}, http.MethodGet, "/api/v1/invoices/inv-1/sends", nil)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"waiting":true`)
	assert.Contains(t, w.Body.String(), `"recipients":["a@example.com"]`, "a waiting email shows where it goes")

	w = serve(&stubService{}, http.MethodDelete, "/api/v1/invoices/inv-1/sends/s-9", nil)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "s-9", docs.sentID)
	assert.Contains(t, w.Body.String(), `"cancelled_at":"2026-12-03T09:00:00Z"`)

	w = serve(&stubService{}, http.MethodGet, "/api/v1/invoices/inv-1/email", nil)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.JSONEq(t, `{"data":{"to":["billing@example.com"],"subject":"Invoice {invoice_number}","body":"Hello","language":"en",
		"values":{"invoice_number":"inv-1"},"workflow_id":"wf-1","workflow_name":"Trade"}}`, w.Body.String())

	docs.template = "invoice_paid" // #409: the Message Center template the text is from
	w = serve(&stubService{}, http.MethodGet, "/api/v1/invoices/inv-1/email", nil)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"template_key":"invoice_paid"`)
	docs.template = ""

	w = serve(&stubService{}, http.MethodGet, "/api/v1/invoices/inv-1/ubl", nil)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "application/xml", w.Header().Get("Content-Type"))
	assert.Equal(t, `attachment; filename="Cafe Ze - inv-1.xml"; filename*=UTF-8''Caf%C3%A9%20Z%C3%A9%20-%20inv-1.xml`, w.Header().Get("Content-Disposition"))

	*docs = stubDocs{err: invoices.ErrSendNotWaiting}
	assert.Equal(t, http.StatusConflict, serve(&stubService{}, http.MethodDelete, "/api/v1/invoices/inv-1/sends/s-9", nil).Code)
	*docs = stubDocs{err: invoices.ErrSendNotFound}
	assert.Equal(t, http.StatusNotFound, serve(&stubService{}, http.MethodDelete, "/api/v1/invoices/inv-1/sends/s-9", nil).Code)
	*docs = stubDocs{}
}

func TestSendInvoice_refused(t *testing.T) {
	cases := map[string]struct {
		err  error
		want int
	}{
		"draft":        {invoices.ErrNotIssued, http.StatusConflict},
		"bad address":  {invoices.ErrSendInvalidRecipient, http.StatusUnprocessableEntity},
		"too early":    {invoices.ErrSendTime, http.StatusUnprocessableEntity},
		"no email":     {appdocuments.ErrNoEmail, http.StatusUnprocessableEntity},
		"mail refused": {fmt.Errorf("%w: 550", dochttp.ErrMailFailed), http.StatusBadGateway},
		"gone":         {invoices.ErrNotFound, http.StatusNotFound},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			*docs = stubDocs{err: tc.err}
			w := serve(&stubService{}, http.MethodPost, "/api/v1/invoices/inv-1/send", map[string]any{"method": "manual"})
			assert.Equal(t, tc.want, w.Code)
		})
	}
	*docs = stubDocs{}
}

func TestSetInvoiceLayout(t *testing.T) {
	s := &stubService{inv: issued()}

	w := serve(s, http.MethodPut, "/api/v1/invoices/inv-1/layout", map[string]any{"layout_id": "7b1e2c3d-4f5a-4b6c-8d7e-9f0a1b2c3d4e"})

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.NotNil(t, s.gotLayout)
	assert.Equal(t, "7b1e2c3d-4f5a-4b6c-8d7e-9f0a1b2c3d4e", *s.gotLayout)

	w = serve(s, http.MethodPut, "/api/v1/invoices/inv-1/layout", map[string]any{"layout_id": nil})
	require.Equal(t, http.StatusOK, w.Code)
	assert.Nil(t, s.gotLayout, "back to the shop's default")

	s.err = layouts.ErrNotFound
	w = serve(s, http.MethodPut, "/api/v1/invoices/inv-1/layout", map[string]any{"layout_id": nil})
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)

	s.err = layouts.ErrWrongKind
	w = serve(s, http.MethodPut, "/api/v1/invoices/inv-1/layout", map[string]any{"layout_id": "7b1e2c3d-4f5a-4b6c-8d7e-9f0a1b2c3d4e"})
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code, "a quote's layout")
	assert.Contains(t, w.Body.String(), "LAYOUT_WRONG_KIND")
}

func TestSetInvoiceWorkflow(t *testing.T) {
	s := &stubService{inv: issued()}

	w := serve(s, http.MethodPut, "/api/v1/invoices/inv-1/workflow", map[string]any{"workflow_id": "wf-trade"})

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "inv-1", s.gotID)
	require.NotNil(t, s.gotFlow)
	assert.Equal(t, "wf-trade", *s.gotFlow)

	w = serve(s, http.MethodPut, "/api/v1/invoices/inv-1/workflow", map[string]any{"workflow_id": nil})
	require.Equal(t, http.StatusOK, w.Code)
	assert.Nil(t, s.gotFlow, "back to the shop's default")

	s.err = workflows.ErrNotFound
	w = serve(s, http.MethodPut, "/api/v1/invoices/inv-1/workflow", map[string]any{"workflow_id": "wf-gone"})
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), "WORKFLOW_NOT_FOUND")

	s.err = invoices.ErrNotIssued
	w = serve(s, http.MethodPut, "/api/v1/invoices/inv-1/workflow", map[string]any{"workflow_id": nil})
	assert.Equal(t, http.StatusConflict, w.Code, "a draft changes it in the editor")

	s.err = invoices.ErrNotFound
	assert.Equal(t, http.StatusNotFound, serve(s, http.MethodPut, "/api/v1/invoices/x/workflow", map[string]any{"workflow_id": nil}).Code)
}

func TestSetInvoiceExchangeRate(t *testing.T) {
	s := &stubService{inv: issued()}
	s.inv.Currency = "USD"

	w := serve(s, http.MethodPut, "/api/v1/invoices/inv-1/exchange-rate", map[string]any{"exchange_rate": "1,1"})

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.NotNil(t, s.gotRate)
	assert.Equal(t, int64(1_100_000), *s.gotRate)
	assert.Contains(t, w.Body.String(), `"exchange_rate":"1.1"`)
	assert.Contains(t, w.Body.String(), `"gross_in_shop_currency":`)

	w = serve(s, http.MethodPut, "/api/v1/invoices/inv-1/exchange-rate", map[string]any{"exchange_rate": nil})
	require.Equal(t, http.StatusOK, w.Code)
	assert.Nil(t, s.gotRate)

	w = serve(s, http.MethodPut, "/api/v1/invoices/inv-1/exchange-rate", map[string]any{"exchange_rate": "abc"})
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), "EXCHANGE_RATE_INVALID")

	s.err = invoices.ErrNotDraft
	w = serve(s, http.MethodPut, "/api/v1/invoices/inv-1/exchange-rate", map[string]any{"exchange_rate": "1.1"})
	assert.Equal(t, http.StatusConflict, w.Code)
}

func TestIssueInvoice_withoutAnExchangeRateIsRefused(t *testing.T) {
	s := &stubService{inv: issued(), err: fx.ErrExchangeRateNotFound}
	w := serve(s, http.MethodPost, "/api/v1/invoices/inv-1/issue", nil)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), "EXCHANGE_RATE_NOT_FOUND")
}
