package actions_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appassistant "github.com/adirkuhn/commerceos/application/assistant"
	"github.com/adirkuhn/commerceos/application/assistant/actions"
	appcustomers "github.com/adirkuhn/commerceos/application/customers"
	applookups "github.com/adirkuhn/commerceos/application/lookups"
	"github.com/adirkuhn/commerceos/domain/assistant"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/domain/lookups"
)

type stubCustomerList struct {
	out []customersDomain.Customer
	err error
}

func (s *stubCustomerList) Execute(context.Context) ([]customersDomain.Customer, error) { return s.out, s.err }

type stubCreateCustomer struct {
	got *appcustomers.CreateCustomerInput
	err error
}

func (s *stubCreateCustomer) Execute(_ context.Context, in appcustomers.CreateCustomerInput) (*customersDomain.Customer, error) {
	s.got = &in
	if s.err != nil {
		return nil, s.err
	}
	return &customersDomain.Customer{ID: "c-new", ClientNumber: "K7", Type: in.Type, CompanyName: in.CompanyName}, nil
}

type stubLookups struct {
	avail      applookups.Availability
	vat        *lookups.VATCheck
	vatErr     error
	kvk        *lookups.KVKProfile
	kvkErr     error
	vatCalls   int
	kvkCalls   int
	availCalls int
}

func (s *stubLookups) Availability(context.Context) (applookups.Availability, error) {
	s.availCalls++
	return s.avail, nil
}

func (s *stubLookups) CheckVAT(_ context.Context, _ string) (*applookups.VATCheckResult, error) {
	s.vatCalls++
	return s.vat, s.vatErr
}

func (s *stubLookups) KVKProfile(_ context.Context, _, _ string) (*lookups.KVKProfile, error) {
	s.kvkCalls++
	return s.kvk, s.kvkErr
}

const exampleCustomerArgs = `{
	"type":"company","company_name":"Example Bakery B.V.","kvk_number":"1234 5678","vat_number":"nl 123456782 b01",
	"email":"Info@Example.com","phone":"+31 20 123 4567","language":"nl",
	"address":{"line1":"Voorbeeldstraat 1","postcode":"1000 AA","city":"Amsterdam","country":"nl"}}`

type customerFixture struct {
	list    *stubCustomerList
	create  *stubCreateCustomer
	lookups *stubLookups
	action  *actions.CreateCustomerAction
}

func newCustomerFixture() *customerFixture {
	f := &customerFixture{list: &stubCustomerList{}, create: &stubCreateCustomer{}, lookups: &stubLookups{}}
	f.action = actions.NewCreateCustomerAction(f.list, f.create, f.lookups)
	return f
}

func TestCreateCustomerAction_definition(t *testing.T) {
	a := newCustomerFixture().action

	assert.Equal(t, assistant.KindCreateCustomer, a.Kind())
	d := a.Tool()
	assert.Equal(t, "propose_customer", d.Name)
	assertStrictSchema(t, d, "type")
	assert.Contains(t, d.Description, "confirm")
}

func TestCreateCustomerAction_prepareNormalisesWhatWasPasted(t *testing.T) {
	f := newCustomerFixture()

	payload, preview, err := f.action.Prepare(userCtx(), json.RawMessage(exampleCustomerArgs))
	require.NoError(t, err)

	p := decodeJSON(t, payload)
	assert.Equal(t, "company", p["type"])
	assert.Equal(t, "Example Bakery B.V.", p["company_name"])
	assert.Equal(t, "12345678", p["kvk_number"])
	assert.Equal(t, "NL123456782B01", p["vat_number"])
	assert.Equal(t, "info@example.com", p["email"])
	assert.Equal(t, "nl", p["language"])
	assert.Equal(t, map[string]any{"line1": "Voorbeeldstraat 1", "line2": "", "postcode": "1000 AA", "city": "Amsterdam", "country": "NL"}, p["address"])

	v := decodeJSON(t, preview)
	assert.Equal(t, "Example Bakery B.V.", v["name"])
	assert.Equal(t, "+31 20 123 4567", v["phone"])
	assert.Nil(t, v["vat_check"], "VIES is off: no check")
	assert.Nil(t, v["kvk_check"], "KVK is off: no check")
	assert.Zero(t, f.lookups.vatCalls+f.lookups.kvkCalls)
}

func TestCreateCustomerAction_prepareRefusesADuplicate(t *testing.T) {
	for name, existing := range map[string]customersDomain.Customer{
		"same kvk":   {ID: "c-1", Type: customersDomain.TypeCompany, CompanyName: "Example Bakery", KVKNumber: "12345678"},
		"same vat":   {ID: "c-1", Type: customersDomain.TypeCompany, CompanyName: "Example Bakery", VATNumber: "NL 1234.56782.B01"},
		"same email": {ID: "c-1", FirstName: "Jan", LastName: "Voorbeeld", Email: "INFO@example.com"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newCustomerFixture()
			f.list.out = []customersDomain.Customer{{ID: "c-0", CompanyName: "Other", Type: customersDomain.TypeCompany}, existing}

			_, _, err := f.action.Prepare(userCtx(), json.RawMessage(exampleCustomerArgs))
			require.Error(t, err)
			assert.ErrorIs(t, err, actions.ErrCustomerExists)
			assert.Contains(t, err.Error(), "c-1", "the model is told which customer to use")
		})
	}
}

func TestCreateCustomerAction_prepareChecksVIESAndKVKOnlyWhenSwitchedOn(t *testing.T) {
	f := newCustomerFixture()
	f.lookups.avail = applookups.Availability{VIES: true, KVK: true}
	f.lookups.vat = &lookups.VATCheck{VATNumber: "NL123456782B01", Valid: true, Name: "EXAMPLE BAKERY B.V."}
	f.lookups.kvk = &lookups.KVKProfile{KVKNumber: "12345678", Name: "Example Bakery B.V."}

	_, preview, err := f.action.Prepare(userCtx(), json.RawMessage(exampleCustomerArgs))
	require.NoError(t, err)

	v := decodeJSON(t, preview)
	assert.Equal(t, map[string]any{"valid": true, "name": "EXAMPLE BAKERY B.V.", "error": ""}, v["vat_check"])
	assert.Equal(t, map[string]any{"found": true, "name": "Example Bakery B.V.", "error": ""}, v["kvk_check"])
	assert.Equal(t, 1, f.lookups.vatCalls)
	assert.Equal(t, 1, f.lookups.kvkCalls)
}

func TestCreateCustomerAction_aFailedLookupIsShownNotFatal(t *testing.T) {
	f := newCustomerFixture()
	f.lookups.avail = applookups.Availability{VIES: true, KVK: true}
	f.lookups.vatErr = lookups.ErrVIESRateLimited
	f.lookups.kvkErr = lookups.ErrKVKNotFound

	_, preview, err := f.action.Prepare(userCtx(), json.RawMessage(exampleCustomerArgs))
	require.NoError(t, err)

	v := decodeJSON(t, preview)
	assert.NotEmpty(t, v["vat_check"].(map[string]any)["error"])
	assert.Equal(t, false, v["kvk_check"].(map[string]any)["found"])
}

func TestCreateCustomerAction_prepareRejectsWhatTheCustomerRulesReject(t *testing.T) {
	f := newCustomerFixture()

	_, _, err := f.action.Prepare(userCtx(), json.RawMessage(`{"type":"company","email":"info@example.com"}`))
	require.Error(t, err, "a company needs a name")

	_, _, err = f.action.Prepare(userCtx(), json.RawMessage(`{"type":"private"}`))
	require.Error(t, err, "nobody to identify")

	_, _, err = f.action.Prepare(userCtx(), json.RawMessage(`{"type":"company","company_name":"X","unknown":1}`))
	assert.ErrorIs(t, err, actions.ErrInvalidArguments)
}

func TestCreateCustomerAction_privatePersonAndUnknownLanguage(t *testing.T) {
	f := newCustomerFixture()

	payload, preview, err := f.action.Prepare(userCtx(), json.RawMessage(`{"type":"private","first_name":"Jan","last_name":"Voorbeeld","language":"fr"}`))
	require.NoError(t, err)
	assert.Equal(t, "", decodeJSON(t, payload)["language"], "only en, nl and pt-BR are document languages")
	assert.Equal(t, "Jan Voorbeeld", decodeJSON(t, preview)["name"])
}

func TestCreateCustomerAction_executeCreatesThroughTheUseCase(t *testing.T) {
	f := newCustomerFixture()
	payload, _, err := f.action.Prepare(userCtx(), json.RawMessage(exampleCustomerArgs))
	require.NoError(t, err)

	res, err := f.action.Execute(userCtx(), payload, appassistant.ConfirmChoices{})
	require.NoError(t, err)

	assert.Equal(t, appassistant.ActionResult{ID: "c-new", Ref: "K7"}, res, "the ref goes into events: no name")
	got := f.create.got
	require.NotNil(t, got)
	assert.Equal(t, customersDomain.TypeCompany, got.Type)
	assert.Equal(t, "12345678", got.KVKNumber)
	assert.Equal(t, "NL123456782B01", got.VATNumber)
	assert.Equal(t, "info@example.com", got.Email)
	assert.Equal(t, customersDomain.Address{Company: "Example Bakery B.V.", Address1: "Voorbeeldstraat 1", Postcode: "1000 AA", City: "Amsterdam", Country: "NL", Email: "info@example.com", Phone: "+31 20 123 4567"}, got.Billing)
	assert.True(t, got.ShipToBilling)
	assert.Equal(t, "nl", got.Invoicing.Language)
}

func TestCreateCustomerAction_executeChecksForADuplicateAgain(t *testing.T) {
	f := newCustomerFixture()
	payload, _, err := f.action.Prepare(userCtx(), json.RawMessage(exampleCustomerArgs))
	require.NoError(t, err)
	f.list.out = []customersDomain.Customer{{ID: "c-9", Type: customersDomain.TypeCompany, CompanyName: "Example Bakery", KVKNumber: "12345678"}}

	_, err = f.action.Execute(userCtx(), payload, appassistant.ConfirmChoices{})
	assert.ErrorIs(t, err, actions.ErrCustomerExists)
	assert.Nil(t, f.create.got)
}

func TestCreateCustomerAction_executePassesTheUseCaseError(t *testing.T) {
	f := newCustomerFixture()
	payload, _, err := f.action.Prepare(userCtx(), json.RawMessage(exampleCustomerArgs))
	require.NoError(t, err)
	f.create.err = errors.New("boom")

	_, err = f.action.Execute(userCtx(), payload, appassistant.ConfirmChoices{})
	assert.Error(t, err)
}

func TestCreateCustomerAction_noLookupsWired(t *testing.T) {
	a := actions.NewCreateCustomerAction(&stubCustomerList{}, &stubCreateCustomer{}, nil)
	_, preview, err := a.Prepare(userCtx(), json.RawMessage(exampleCustomerArgs))
	require.NoError(t, err)
	assert.Nil(t, decodeJSON(t, preview)["vat_check"])
}
