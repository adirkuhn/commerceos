package customers_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appcustomers "github.com/adirkuhn/commerceos/application/customers"
	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
)

// stubCompanyNameFiller is the customers table for the repair: candidates
// until filled.
type stubCompanyNameFiller struct {
	candidates []customersDomain.CompanyNameCandidate
	updates    int
}

func (s *stubCompanyNameFiller) ListCompanyNameCandidates(context.Context) ([]customersDomain.CompanyNameCandidate, error) {
	return slices.Clone(s.candidates), nil
}

func (s *stubCompanyNameFiller) UpdateCompanyNamesFromBilling(_ context.Context, ids []string) ([]customersDomain.CompanyNameCandidate, error) {
	s.updates++
	var filled, left []customersDomain.CompanyNameCandidate
	for _, c := range s.candidates {
		if slices.Contains(ids, c.ID) {
			c.BillingCompany = strings.TrimSpace(c.BillingCompany)
			filled = append(filled, c)
			continue
		}
		left = append(left, c)
	}
	s.candidates = left
	return filled, nil
}

func twoCandidates() *stubCompanyNameFiller {
	return &stubCompanyNameFiller{candidates: []customersDomain.CompanyNameCandidate{
		{ID: "c-1", Type: customersDomain.TypePrivate, FirstName: "Jane", BillingCompany: "Example BV"},
		{ID: "c-2", Type: customersDomain.TypePrivate, FirstName: "John", BillingCompany: "Example Supplies"},
	}}
}

func TestCompanyNamesFromBilling_aDryRunListsTheCandidatesAndChangesNothing(t *testing.T) {
	filler := twoCandidates()
	outbox := &eventrecordtest.Outbox{}

	got, err := appcustomers.NewCompanyNamesFromBillingUseCase(newMockGormDB(t), filler, outbox).Candidates(context.Background())

	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, "c-1", got[0].ID)
	assert.Equal(t, "Example BV", got[0].BillingCompany)
	assert.Zero(t, filler.updates)
	assert.Empty(t, outbox.Events)
}

func TestCompanyNamesFromBilling_theRealRunFillsThemWithOneEventEach(t *testing.T) {
	filler := twoCandidates()
	outbox := &eventrecordtest.Outbox{}

	filled, err := appcustomers.NewCompanyNamesFromBillingUseCase(newMockGormDB(t), filler, outbox).
		Apply(context.Background(), []string{"c-1", "c-2"})

	require.NoError(t, err)
	assert.Len(t, filled, 2)
	assert.Equal(t, 1, filler.updates, "one statement for all of them")
	require.Len(t, outbox.Events, 2)
	for i, want := range [][2]string{{"c-1", "Example BV"}, {"c-2", "Example Supplies"}} {
		e := outbox.Events[i]
		assert.Equal(t, "customers.customer.updated", e.Subject)
		assert.Equal(t, want[0], e.Payload["entity_id"])
		assert.Equal(t, map[string][2]any{"company_name": {"", want[1]}}, e.Changes())
		assert.Equal(t, "from_billing_company", e.Data()["reason"])
	}
}

func TestCompanyNamesFromBilling_onlyTheChosenOnesAreFilled(t *testing.T) {
	filler := twoCandidates()
	outbox := &eventrecordtest.Outbox{}

	filled, err := appcustomers.NewCompanyNamesFromBillingUseCase(newMockGormDB(t), filler, outbox).
		Apply(context.Background(), []string{"c-2", "unknown"})

	require.NoError(t, err)
	require.Len(t, filled, 1)
	assert.Equal(t, "c-2", filled[0].ID)
	require.Len(t, outbox.Events, 1)
	assert.Len(t, filler.candidates, 1, "c-1 is still a candidate")
}

func TestCompanyNamesFromBilling_nothingChosenDoesNothing(t *testing.T) {
	filler := twoCandidates()
	outbox := &eventrecordtest.Outbox{}

	filled, err := appcustomers.NewCompanyNamesFromBillingUseCase(nil, filler, outbox).Apply(context.Background(), nil)

	require.NoError(t, err)
	assert.Empty(t, filled)
	assert.Zero(t, filler.updates)
}
