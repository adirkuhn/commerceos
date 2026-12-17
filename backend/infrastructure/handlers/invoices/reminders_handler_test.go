package invoices_test

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appdocuments "github.com/adirkuhn/commerceos/application/documents"
	"github.com/adirkuhn/commerceos/domain/invoices"
	dochttp "github.com/adirkuhn/commerceos/infrastructure/handlers/documents"
)

func TestListInvoiceReminders(t *testing.T) {
	s := &stubService{}

	w := serve(s, http.MethodGet, "/api/v1/invoices/inv-1/reminders", nil)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "inv-1", s.gotID)
	assert.JSONEq(t, `{"data":[{"id":"rem-1","number":1,"sent_at":"2026-11-22T06:00:00Z","manual":false}]}`, w.Body.String())

	assert.Equal(t, http.StatusNotFound, serve(&stubService{err: invoices.ErrNotFound}, http.MethodGet, "/api/v1/invoices/x/reminders", nil).Code)
}

func TestSendInvoiceReminder(t *testing.T) {
	*docs = stubDocs{}

	w := serve(&stubService{}, http.MethodPost, "/api/v1/invoices/inv-1/reminders", nil)

	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.Equal(t, "inv-1", docs.sentID)
	assert.JSONEq(t, `{"data":{"id":"rem-2","number":2,"sent_at":"2026-12-01T09:00:00Z","manual":true}}`, w.Body.String())
}

func TestSendInvoiceReminder_refused(t *testing.T) {
	cases := map[string]struct {
		err  error
		want int
	}{
		"not overdue":      {invoices.ErrNotOverdue, http.StatusConflict},
		"external":         {invoices.ErrExternalNotHere, http.StatusConflict},
		"paid at checkout": {invoices.ErrPaidAtCheckout, http.StatusConflict},
		"no address":       {invoices.ErrNoReminderEmail, http.StatusUnprocessableEntity},
		"no email":         {appdocuments.ErrNoEmail, http.StatusUnprocessableEntity},
		"mail refused":     {fmt.Errorf("%w: 550", dochttp.ErrMailFailed), http.StatusBadGateway},
		"gone":             {invoices.ErrNotFound, http.StatusNotFound},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			*docs = stubDocs{err: tc.err}
			w := serve(&stubService{}, http.MethodPost, "/api/v1/invoices/inv-1/reminders", nil)
			assert.Equal(t, tc.want, w.Code, w.Body.String())
		})
	}
}
