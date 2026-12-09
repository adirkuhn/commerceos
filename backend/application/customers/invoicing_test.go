package customers_test

import (
	"context"
	"github.com/adirkuhn/commerceos/internal/patch"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appcustomers "github.com/adirkuhn/commerceos/application/customers"
	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
)

func intPtr(i int) *int { return &i }

func TestCreateCustomer_savesInvoicingNormalized(t *testing.T) {
	repo := &stubCustomerRepo{}
	uc := appcustomers.NewCreateCustomerUseCase(newMockGormDB(t), repo, &eventrecordtest.Outbox{})

	c, err := uc.Execute(context.Background(), appcustomers.CreateCustomerInput{
		FirstName: "Jan",
		Invoicing: customersDomain.Invoicing{IBAN: "nl91 abna 0417 1643 00", PaymentTermDays: intPtr(14), Language: "nl"},
	})

	require.NoError(t, err)
	assert.Equal(t, "NL91ABNA0417164300", c.Invoicing.IBAN)
	assert.Equal(t, 14, *c.Invoicing.PaymentTermDays)
	assert.Equal(t, "nl", c.Invoicing.Language)
}

func TestCreateCustomer_rejectsBadInvoicing(t *testing.T) {
	uc := appcustomers.NewCreateCustomerUseCase(newMockGormDB(t), &stubCustomerRepo{}, &eventrecordtest.Outbox{})

	_, err := uc.Execute(context.Background(), appcustomers.CreateCustomerInput{
		FirstName: "Jan", Invoicing: customersDomain.Invoicing{IBAN: "NL00BAD"},
	})

	assert.ErrorIs(t, err, customersDomain.ErrInvalidIBAN)
}

func TestUpdateCustomer_changesInvoicingWhenSent(t *testing.T) {
	repo := &stubCustomerRepo{findResult: &customersDomain.Customer{ID: "c1", FirstName: "Jan"}}
	uc := appcustomers.NewUpdateCustomerUseCase(newMockGormDB(t), repo, &memShippingRepo{}, &eventrecordtest.Outbox{})

	c, err := uc.Execute(context.Background(), appcustomers.UpdateCustomerInput{
		ID: "c1", FirstName: patch.Of("Jan"),
		Invoicing: &customersDomain.Invoicing{Attention: " Accounts ", ReminderEmail: "pay@example.com", PaymentTermDays: intPtr(30)},
	})

	require.NoError(t, err)
	assert.Equal(t, "Accounts", c.Invoicing.Attention)
	assert.Equal(t, "pay@example.com", repo.updated[0].Invoicing.ReminderEmail)
}

func TestUpdateCustomer_keepsInvoicingNotSent(t *testing.T) {
	kept := customersDomain.Invoicing{IBAN: "NL91ABNA0417164300", Language: "en"}
	repo := &stubCustomerRepo{findResult: &customersDomain.Customer{ID: "c1", FirstName: "Jan", Invoicing: kept}}
	uc := appcustomers.NewUpdateCustomerUseCase(newMockGormDB(t), repo, &memShippingRepo{}, &eventrecordtest.Outbox{})

	c, err := uc.Execute(context.Background(), appcustomers.UpdateCustomerInput{ID: "c1", FirstName: patch.Of("Jan")})

	require.NoError(t, err)
	assert.Equal(t, kept, c.Invoicing)
}

func TestUpdateCustomer_rejectsBadInvoicing(t *testing.T) {
	repo := &stubCustomerRepo{findResult: &customersDomain.Customer{ID: "c1", FirstName: "Jan"}}
	uc := appcustomers.NewUpdateCustomerUseCase(newMockGormDB(t), repo, &memShippingRepo{}, &eventrecordtest.Outbox{})

	_, err := uc.Execute(context.Background(), appcustomers.UpdateCustomerInput{
		ID: "c1", FirstName: patch.Of("Jan"), Invoicing: &customersDomain.Invoicing{PaymentTermDays: intPtr(400)},
	})

	assert.ErrorIs(t, err, customersDomain.ErrInvalidPaymentTerm)
	assert.Empty(t, repo.updated)
}

// Payment term and language are not personal; attention, reminder email
// and IBAN are, so the event names them only.
func TestUpdateCustomer_RecordsInvoicingChanges(t *testing.T) {
	outbox := &eventrecordtest.Outbox{}
	repo := &stubCustomerRepo{findResult: &customersDomain.Customer{ID: "customer-1", FirstName: "Jan"}}
	uc := appcustomers.NewUpdateCustomerUseCase(newMockGormDB(t), repo, &memShippingRepo{}, outbox)

	_, err := uc.Execute(context.Background(), appcustomers.UpdateCustomerInput{
		ID: "customer-1", FirstName: patch.Of("Jan"),
		Invoicing: &customersDomain.Invoicing{IBAN: "NL91ABNA0417164300", ReminderEmail: "pay@example.com", Attention: "Accounts", PaymentTermDays: intPtr(30), Language: "nl"},
	})

	require.NoError(t, err)
	e := onlyEvent(t, outbox)
	assert.Equal(t, map[string][2]any{"payment_term_days": {nil, float64(30)}, "document_language": {"", "nl"}}, e.Changes())
	assert.Equal(t, map[string]any{"changed_fields": []any{"iban", "invoice_attention", "reminder_email"}}, e.Data())
	assert.NotContains(t, e.Payload, "NL91ABNA0417164300")
}
