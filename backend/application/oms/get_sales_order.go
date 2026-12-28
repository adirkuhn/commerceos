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
	// UnfinishedPackingID is the open packing session of an order that
	// shipped while it still held changes waiting (#337); nil otherwise,
	// and unless the use case was built WithUnfinishedPacking.
	UnfinishedPackingID *string
}

type GetSalesOrderUseCase struct {
	db             *gorm.DB
	salesOrderRepo omsDomain.SalesOrderRepository
	lineItemRepo   omsDomain.SalesOrderLineItemRepository
	paymentRepo    omsDomain.SalesOrderPaymentRepository
	batches        omsDomain.LineItemBatchReader
	packing        activePackingFinder
	packScans      packScanLister
}

// WithUnfinishedPacking makes Execute also say whether the order shipped
// while its packing was still open with changes waiting.
func (uc *GetSalesOrderUseCase) WithUnfinishedPacking(sessions activePackingFinder, scans packScanLister) *GetSalesOrderUseCase {
	uc.packing, uc.packScans = sessions, scans
	return uc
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
		if result.UnfinishedPackingID, err = uc.unfinishedPacking(ctx, *order); err != nil {
			return err
		}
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

// unfinishedPacking is the open packing session of an order that has left
// the warehouse holding changes waiting (SalesOrder.CanResumePacking), if any.
func (uc *GetSalesOrderUseCase) unfinishedPacking(ctx context.Context, order omsDomain.SalesOrder) (*string, error) {
	if uc.packing == nil || order.Packed || !order.Status.HasLeft() {
		return nil, nil
	}
	session, err := uc.packing.FindActiveBySalesOrder(ctx, order.ID)
	if err != nil || session == nil {
		return nil, err
	}
	scans, err := uc.packScans.ListBySession(ctx, session.ID)
	if err != nil {
		return nil, err
	}
	if !omsDomain.ChangesWaiting(scans) {
		return nil, nil
	}
	return &session.ID, nil
}
