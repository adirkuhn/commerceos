package oms

import (
	"context"
	"fmt"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"gorm.io/gorm"
)

type GetSalesOrderResult struct {
	SalesOrder omsDomain.SalesOrder
	// LineItems are the order's goods; ChargeLines its shipping and fees.
	LineItems   []omsDomain.SalesOrderLineItem
	ChargeLines []omsDomain.SalesOrderLineItem
	// Batches are the batches each goods line took its stock from, keyed
	// by line item id; nil unless the use case was built WithBatches.
	Batches map[string][]omsDomain.LineItemBatch
}

type GetSalesOrderUseCase struct {
	db             *gorm.DB
	salesOrderRepo omsDomain.SalesOrderRepository
	lineItemRepo   omsDomain.SalesOrderLineItemRepository
	paymentRepo    omsDomain.SalesOrderPaymentRepository
	batches        omsDomain.LineItemBatchReader
}

func NewGetSalesOrderUseCase(db *gorm.DB, salesOrderRepo omsDomain.SalesOrderRepository, lineItemRepo omsDomain.SalesOrderLineItemRepository, paymentRepo omsDomain.SalesOrderPaymentRepository) *GetSalesOrderUseCase {
	return &GetSalesOrderUseCase{db: db, salesOrderRepo: salesOrderRepo, lineItemRepo: lineItemRepo, paymentRepo: paymentRepo}
}

// WithBatches makes Execute also read which batches (lot, expiry) each
// goods line took its stock from, in one query for the whole order.
func (uc *GetSalesOrderUseCase) WithBatches(reader omsDomain.LineItemBatchReader) *GetSalesOrderUseCase {
	uc.batches = reader
	return uc
}

func (uc *GetSalesOrderUseCase) Execute(ctx context.Context, id string) (*GetSalesOrderResult, error) {
	var result GetSalesOrderResult
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		order, err := uc.salesOrderRepo.FindByID(ctx, id)
		if err != nil {
			return err
		}
		all, err := uc.lineItemRepo.ListAllBySalesOrder(ctx, id)
		if err != nil {
			return err
		}
		lineItems, charges := omsDomain.SplitLines(all)
		order.Payments, err = uc.paymentRepo.ListBySalesOrder(ctx, id)
		if err != nil {
			return err
		}
		result = GetSalesOrderResult{SalesOrder: *order, LineItems: lineItems, ChargeLines: charges}
		if uc.batches == nil || len(lineItems) == 0 {
			return nil
		}
		ids := make([]string, len(lineItems))
		for i, li := range lineItems {
			ids[i] = li.ID
		}
		result.Batches, err = uc.batches.BatchesByLineItems(ctx, ids)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("getSalesOrder: %w", err)
	}
	return &result, nil
}
