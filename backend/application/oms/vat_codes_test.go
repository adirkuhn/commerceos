package oms_test

import (
	"context"

	apptax "github.com/adirkuhn/commerceos/application/tax"
	"github.com/adirkuhn/commerceos/domain/vat"
)

type stubVATCodes struct{ codes []vat.Code }

func (s *stubVATCodes) List(context.Context) ([]vat.Code, error)    { return s.codes, nil }
func (s *stubVATCodes) CreateAll(context.Context, []vat.Code) error { return nil }

// stubVATProblems is application/posting.OrderProblems.
type stubVATProblems struct{ orders []string }

func (s *stubVATProblems) Record(_ context.Context, orderID, _ string) error {
	s.orders = append(s.orders, orderID)
	return nil
}

// noVATCodes is a shop that keeps no VAT codes.
func noVATCodes() *apptax.SalesLineCodes {
	return apptax.NewSalesLineCodes(&stubVATCodes{}, nil, &stubVATProblems{})
}
