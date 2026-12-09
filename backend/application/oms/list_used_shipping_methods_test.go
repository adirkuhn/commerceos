package oms_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appoms "github.com/adirkuhn/commerceos/application/oms"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

type fakeUsedShippingMethods struct {
	out []omsDomain.UsedShippingMethod
	err error
}

func (f fakeUsedShippingMethods) UsedShippingMethods(context.Context) ([]omsDomain.UsedShippingMethod, error) {
	return f.out, f.err
}

func TestListUsedShippingMethods_ReturnsTheMethods(t *testing.T) {
	want := []omsDomain.UsedShippingMethod{{Method: "cb_frozen_delivery", Title: "Entrega de congelados", Orders: 12}}
	uc := appoms.NewListUsedShippingMethodsUseCase(newMockGormDB(t), fakeUsedShippingMethods{out: want})

	got, err := uc.Execute(context.Background())

	require.NoError(t, err)
	assert.Equal(t, want, got)
}

func TestListUsedShippingMethods_WrapsTheReadError(t *testing.T) {
	uc := appoms.NewListUsedShippingMethodsUseCase(newMockGormDB(t), fakeUsedShippingMethods{err: errors.New("db down")})

	_, err := uc.Execute(context.Background())

	assert.ErrorContains(t, err, "listUsedShippingMethods")
}
