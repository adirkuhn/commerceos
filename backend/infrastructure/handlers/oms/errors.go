package oms

import (
	"errors"
	appoms "github.com/adirkuhn/commerceos/application/oms"
	"log"
	"net/http"

	"github.com/gin-gonic/gin"

	invDomain "github.com/adirkuhn/commerceos/domain/inventory"
	"github.com/adirkuhn/commerceos/domain/layouts"
	"github.com/adirkuhn/commerceos/domain/ledger"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
	sendershandler "github.com/adirkuhn/commerceos/infrastructure/handlers/senders"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

func mapError(c *gin.Context, err error) error {
	if err == nil {
		return nil
	}
	if sendershandler.PickError(c, err) {
		return err
	}
	switch {
	case errors.Is(err, omsDomain.ErrSalesOrderNotFound), errors.Is(err, omsDomain.ErrDraftNotFound), errors.Is(err, omsDomain.ErrSalesOrderLineItemNotFound),
		errors.Is(err, pmsDomain.ErrSKUNotFound), errors.Is(err, omsDomain.ErrPickingSessionNotFound),
		errors.Is(err, omsDomain.ErrPickScanNotFound), errors.Is(err, omsDomain.ErrPackingSessionNotFound),
		errors.Is(err, omsDomain.ErrPackScanNotFound), errors.Is(err, omsDomain.ErrSalesOrderRefundNotFound),
		errors.Is(err, omsDomain.ErrRefundMatchNotFound):
		middleware.FailErr(c, http.StatusNotFound, "NOT_FOUND", err)
	case errors.Is(err, layouts.ErrNotFound), errors.Is(err, layouts.ErrWrongKind), errors.Is(err, omsDomain.ErrEmptyLineItems), errors.Is(err, omsDomain.ErrDraftContent), errors.Is(err, omsDomain.ErrDraftTooLarge), errors.Is(err, omsDomain.ErrFreeLineNeedsName), errors.Is(err, omsDomain.ErrLineNeedsSKU), errors.Is(err, omsDomain.ErrChargeKind),
		errors.Is(err, ledger.ErrNotRevenue), errors.Is(err, invDomain.ErrInsufficientStock),
		errors.Is(err, invDomain.ErrInvalidQuantity), errors.Is(err, omsDomain.ErrLineItemNotOnOrder),
		errors.Is(err, omsDomain.ErrOrderNotStockReducing),
		errors.Is(err, omsDomain.ErrPickingSessionNotActive), errors.Is(err, omsDomain.ErrOrderAlreadyFulfilled),
		errors.Is(err, omsDomain.ErrPickScanCodeOrSKURequired), errors.Is(err, omsDomain.ErrInvalidPickScanActionType),
		errors.Is(err, omsDomain.ErrPickLineItemRequired), errors.Is(err, omsDomain.ErrLineItemSKUMismatch),
		errors.Is(err, omsDomain.ErrInvalidLineItemQuantity), errors.Is(err, omsDomain.ErrInvalidPrice),
		errors.Is(err, omsDomain.ErrPriceRequiredForNewItem), errors.Is(err, omsDomain.ErrBulkUpdateOrderIDsRequired),
		errors.Is(err, omsDomain.ErrBulkUpdateNoFieldsGiven), errors.Is(err, omsDomain.ErrOrderChangesHappenInPacking), errors.Is(err, omsDomain.ErrInvalidPackScanActionType),
		errors.Is(err, omsDomain.ErrSubstituteLinesRequired), errors.Is(err, omsDomain.ErrInvalidSubstituteQuantity),
		errors.Is(err, omsDomain.ErrSubstitutionCoverageMismatch), errors.Is(err, omsDomain.ErrInvalidRefundQuantity),
		errors.Is(err, omsDomain.ErrRefundRequiresLinkedSKU), errors.Is(err, pmsDomain.ErrWeightRequiredForPerWeightSKU),
		errors.Is(err, pmsDomain.ErrInvalidCheckDigit), errors.Is(err, omsDomain.ErrPickingSessionAlreadyCompleted),
		errors.Is(err, omsDomain.ErrPackingSessionNotActive), errors.Is(err, omsDomain.ErrPackingSessionAlreadyCompleted),
		errors.Is(err, omsDomain.ErrOrderNotPackable), errors.Is(err, omsDomain.ErrPOSOrderNotFulfillable), errors.Is(err, omsDomain.ErrOrderAlreadyPacked), errors.Is(err, omsDomain.ErrOrderNotPickable),
		errors.Is(err, omsDomain.ErrPickListOrderIDsRequired), errors.Is(err, omsDomain.ErrPickListTooManyOrders),
		errors.Is(err, omsDomain.ErrPackScanCodeOrSKURequired), errors.Is(err, omsDomain.ErrPackScanSKUMismatch),
		errors.Is(err, omsDomain.ErrPackQuantityExceedsOrdered),
		errors.Is(err, omsDomain.ErrSalesOrderAlreadyPaid), errors.Is(err, omsDomain.ErrSalesOrderNotPayable),
		errors.Is(err, omsDomain.ErrRefundPaidOnRequired), errors.Is(err, omsDomain.ErrRefundPaidOnInFuture), errors.Is(err, omsDomain.ErrRefundReferenceTooLong),
		errors.Is(err, omsDomain.ErrRefundMatchNotPaid), errors.Is(err, omsDomain.ErrRefundMatchAmountDiffers),
		errors.Is(err, omsDomain.ErrRefundNoteRequired), errors.Is(err, omsDomain.ErrRefundNoteTooLong),
		errors.Is(err, omsDomain.ErrRefundRouteUnknown), errors.Is(err, omsDomain.ErrRefundSettingsEmpty),
		errors.Is(err, omsDomain.ErrWooRefundModeUnknown), errors.Is(err, omsDomain.ErrRefundSendModeUnknown), errors.Is(err, omsDomain.ErrRefundSendUnsupported), errors.Is(err, omsDomain.ErrWooRefundMethodInvalid), errors.Is(err, omsDomain.ErrWooRefundMaxAgeInvalid),
		errors.Is(err, omsDomain.ErrWooRefundRecheckInvalid), errors.Is(err, omsDomain.ErrWooRefundMethodsEmpty), errors.Is(err, omsDomain.ErrWooRefundMethodGivenTwice), errors.Is(err, omsDomain.ErrRefundsToPayStateInvalid),
		errors.Is(err, omsDomain.ErrQueueViewUnknown), errors.Is(err, omsDomain.ErrQueueDayInvalid), errors.Is(err, omsDomain.ErrPackedDayInvalid),
		errors.Is(err, appoms.ErrCustomerNoteTooLong), errors.Is(err, appoms.ErrNoPackingCustomerMessage), errors.Is(err, appoms.ErrCustomerMessageLanguageInvalid):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
	case errors.Is(err, omsDomain.ErrPickingSessionLocked), errors.Is(err, omsDomain.ErrPackingSessionLocked),
		errors.Is(err, omsDomain.ErrOrderPickingInProgress), errors.Is(err, omsDomain.ErrOrderPackingInProgress),
		errors.Is(err, omsDomain.ErrPickingSessionHasPendingChanges), errors.Is(err, omsDomain.ErrSalesOrderNotEditable),
		omsDomain.IsPaymentRemovalRefusal(err), omsDomain.IsRefundDispatchRefusal(err):
		middleware.FailErr(c, http.StatusConflict, "CONFLICT", err)
	case errors.Is(err, omsDomain.ErrRefundChannelUnreachable):
		middleware.FailErr(c, http.StatusBadGateway, "BAD_GATEWAY", err)
	case errors.Is(err, omsDomain.ErrPermissionDenied), errors.Is(err, omsDomain.ErrOrderDraftNotYours):
		middleware.FailErr(c, http.StatusForbidden, "FORBIDDEN", err)
	default:
		log.Printf("oms: unhandled error: %v", err)
		middleware.Fail(c, http.StatusInternalServerError, "INTERNAL", "internal server error")
	}
	return err
}
