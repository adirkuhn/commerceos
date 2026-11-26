package customers_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	gencustomers "github.com/adirkuhn/commerceos/api/customers"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/domain/errs"
	customerhandler "github.com/adirkuhn/commerceos/infrastructure/handlers/customers"
)

func invoicingBody() map[string]any {
	return map[string]any{
		"attention": "Accounts", "reminder_email": "pay@example.com", "iban": "NL91ABNA0417164300",
		"payment_term_days": 14, "language": "nl",
	}
}

func TestCreateCustomer_passesInvoicing(t *testing.T) {
	create := &stubCreateCustomer{}
	r := newTestRouter(&stubListCustomers{}, create, &stubUpdateCustomer{}, &stubDeleteCustomer{})

	w := doRequest(r, "POST", "/api/v1/customers", map[string]any{"first_name": "Jan", "invoicing": invoicingBody()})

	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	got := create.gotInput.Invoicing
	assert.Equal(t, "Accounts", got.Attention)
	assert.Equal(t, "pay@example.com", got.ReminderEmail)
	assert.Equal(t, "NL91ABNA0417164300", got.IBAN)
	require.NotNil(t, got.PaymentTermDays)
	assert.Equal(t, 14, *got.PaymentTermDays)
	assert.Equal(t, "nl", got.Language)
}

func TestUpdateCustomer_invoicingLeftOutIsKept(t *testing.T) {
	update := &stubUpdateCustomer{}
	r := newTestRouter(&stubListCustomers{}, &stubCreateCustomer{}, update, &stubDeleteCustomer{})

	w := doRequest(r, "PATCH", "/api/v1/customers/c1", map[string]any{"first_name": "Jan"})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Nil(t, update.gotInput.Invoicing)

	body := invoicingBody()
	body["payment_term_days"] = nil
	w = doRequest(r, "PATCH", "/api/v1/customers/c1", map[string]any{"first_name": "Jan", "invoicing": body})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.NotNil(t, update.gotInput.Invoicing)
	assert.Nil(t, update.gotInput.Invoicing.PaymentTermDays, "null: the shop's default")
}

func TestGetCustomer_showsInvoicing(t *testing.T) {
	term := 30
	get := &stubGetCustomer{out: &customersDomain.Customer{ID: "c1", FirstName: "Jan", Invoicing: customersDomain.Invoicing{IBAN: "NL91ABNA0417164300", PaymentTermDays: &term}}}
	h := customerhandler.NewHandler(&stubListCustomers{}, &stubCreateCustomer{}, &stubUpdateCustomer{}, &stubDeleteCustomer{}, &stubListCustomerWhatsAppMessages{}, get)
	r := gin.New()
	gencustomers.RegisterHandlers(r.Group("/api/v1"), h)

	w := doRequest(r, "GET", "/api/v1/customers/c1", nil)

	require.Equal(t, http.StatusOK, w.Code)
	var body struct {
		Data struct {
			Invoicing map[string]any `json:"invoicing"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, map[string]any{"attention": "", "reminder_email": "", "iban": "NL91ABNA0417164300", "payment_term_days": float64(30), "language": ""}, body.Data.Invoicing)
}

func TestUpdateCustomer_invoicingErrorsAre422WithTheirCode(t *testing.T) {
	for _, domainErr := range []error{
		customersDomain.ErrInvalidIBAN, customersDomain.ErrInvalidReminderEmail,
		customersDomain.ErrInvalidPaymentTerm, customersDomain.ErrInvalidDocumentLanguage,
	} {
		t.Run(domainErr.Error(), func(t *testing.T) {
			update := &stubUpdateCustomer{err: fmt.Errorf("updateCustomer: %w", domainErr)}
			r := newTestRouter(&stubListCustomers{}, &stubCreateCustomer{}, update, &stubDeleteCustomer{})

			w := doRequest(r, "PATCH", "/api/v1/customers/c1", map[string]any{"first_name": "Jan"})

			require.Equal(t, http.StatusUnprocessableEntity, w.Code, w.Body.String())
			var body struct {
				Error struct{ Code string } `json:"error"`
			}
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
			code, _, _ := errs.CodeOf(domainErr)
			assert.Equal(t, code, body.Error.Code)
		})
	}
}
