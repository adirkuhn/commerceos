package integrations

import (
	"errors"
	"log"
	"net/http"

	"github.com/gin-gonic/gin"

	appintegrations "github.com/adirkuhn/commerceos/application/integrations"
	channelsDomain "github.com/adirkuhn/commerceos/domain/channels"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
	webhooksDomain "github.com/adirkuhn/commerceos/domain/webhooks"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

// ── Error mapping ────────────────────────────────────────────────────────────

func mapError(c *gin.Context, err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, integrationsDomain.ErrConnectionNotFound),
		errors.Is(err, pmsDomain.ErrProductNotFound),
		errors.Is(err, pmsDomain.ErrSKUNotFound),
		errors.Is(err, pmsDomain.ErrVariantNotFound),
		errors.Is(err, pmsDomain.ErrCategoryNotFound),
		errors.Is(err, channelsDomain.ErrListingNotFound),
		errors.Is(err, channelsDomain.ErrSalesChannelNotFound),
		errors.Is(err, channelsDomain.ErrExternalCategoryLinkNotFound),
		errors.Is(err, channelsDomain.ErrSyncLogNotFound),
		errors.Is(err, webhooksDomain.ErrFallbackEventNotFound),
		errors.Is(err, webhooksDomain.ErrWebhookEventNotFound),
		errors.Is(err, integrationsDomain.ErrWooProductNotFoundBySKU),
		errors.Is(err, integrationsDomain.ErrAIConnectionNotFound):
		middleware.FailErr(c, http.StatusNotFound, "NOT_FOUND", err)
	case errors.Is(err, webhooksDomain.ErrWebhookEventNotDispatchable):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
	case errors.Is(err, channelsDomain.ErrSyncLogHasNoListing):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
	case errors.Is(err, integrationsDomain.ErrStoreURLInvalid):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
	case errors.Is(err, integrationsDomain.ErrProviderNotSupported),
		errors.Is(err, integrationsDomain.ErrAPIKeyRequired),
		errors.Is(err, integrationsDomain.ErrBaseURLRequired),
		errors.Is(err, integrationsDomain.ErrInvalidAIOrder),
		errors.Is(err, integrationsDomain.ErrAILabelTooLong),
		errors.Is(err, integrationsDomain.ErrInvalidBolDeliveryCode),
		errors.Is(err, integrationsDomain.ErrWhatsAppTestPhoneRequired),
		errors.Is(err, integrationsDomain.ErrNotWhatsAppConnection),
		errors.Is(err, appintegrations.ErrAIConnectionRequiredForWhatsAppParsing):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
	case errors.Is(err, channelsDomain.ErrCannotPushVariableProduct),
		errors.Is(err, channelsDomain.ErrInvalidSyncEntityType),
		errors.Is(err, channelsDomain.ErrInvalidSyncDirection),
		errors.Is(err, channelsDomain.ErrInvalidSyncInterval),
		errors.Is(err, channelsDomain.ErrCannotEnableUnrunnableEntity),
		errors.Is(err, channelsDomain.ErrDefaultWarehouseRequired),
		errors.Is(err, channelsDomain.ErrInvalidChannelType),
		errors.Is(err, channelsDomain.ErrInvalidEnrollmentMode),
		errors.Is(err, channelsDomain.ErrInvalidStorefrontMode),
		errors.Is(err, channelsDomain.ErrThemedStorefrontRequiresInternal),
		errors.Is(err, channelsDomain.ErrInvalidSignInURL),
		errors.Is(err, channelsDomain.ErrInvalidStorefrontLocale),
		errors.Is(err, channelsDomain.ErrSignInURLRequiresInternal),
		errors.Is(err, channelsDomain.ErrConnectionRequired),
		errors.Is(err, channelsDomain.ErrEnrollmentCategoryRequired),
		errors.Is(err, channelsDomain.ErrEnrollmentTagRequired),
		errors.Is(err, channelsDomain.ErrInvalidPaymentConnection),
		errors.Is(err, channelsDomain.ErrChannelTypeConnectionMismatch),
		errors.Is(err, channelsDomain.ErrProductAlreadyLinkedToConnection),
		errors.Is(err, channelsDomain.ErrInvalidPriceAdjustment),
		errors.Is(err, channelsDomain.ErrInvalidQuantityBreak):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
	case errors.Is(err, integrationsDomain.ErrPaymentWebhookPermission),
		errors.Is(err, integrationsDomain.ErrPaymentWebhookKeyRejected),
		errors.Is(err, integrationsDomain.ErrPaymentWebhookUnsupported):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
	case errors.Is(err, integrationsDomain.ErrPaymentWebhookFailed):
		middleware.FailErr(c, http.StatusBadGateway, "UPSTREAM_ERROR", err)
	case errors.Is(err, integrationsDomain.ErrStateInvalid):
		middleware.FailErr(c, http.StatusUnauthorized, "UNAUTHORIZED", err)
	case errors.Is(err, integrationsDomain.ErrConnectionTestFailed):
		middleware.FailErr(c, http.StatusBadGateway, "UPSTREAM_ERROR", err)
	case errors.Is(err, integrationsDomain.ErrWooRequestFailed):
		middleware.FailErr(c, http.StatusBadGateway, "UPSTREAM_ERROR", err)
	case errors.Is(err, integrationsDomain.ErrNoTenantContext):
		middleware.FailErr(c, http.StatusBadRequest, "NO_TENANT", err)
	case errors.Is(err, channelsDomain.ErrImportJobAlreadyActive):
		middleware.FailErr(c, http.StatusConflict, "IMPORT_ALREADY_RUNNING", err)
	case errors.Is(err, channelsDomain.ErrBolMissingEAN),
		errors.Is(err, channelsDomain.ErrBolInvalidEAN),
		errors.Is(err, channelsDomain.ErrBolDuplicateEAN),
		errors.Is(err, channelsDomain.ErrBolOfferEANChanged),
		errors.Is(err, channelsDomain.ErrBolOfferLinkedElsewhere),
		errors.Is(err, channelsDomain.ErrBolOfferEANMismatch),
		errors.Is(err, channelsDomain.ErrBolOfferEANNotChanged),
		errors.Is(err, channelsDomain.ErrListingNotBol),
		errors.Is(err, channelsDomain.ErrInvalidBolOfferRemoval),
		errors.Is(err, channelsDomain.ErrBolVariantsFailed),
		errors.Is(err, channelsDomain.ErrBolReferenceTooLong),
		errors.Is(err, channelsDomain.ErrBolInvalidCustomPrice),
		errors.Is(err, channelsDomain.ErrBolInvalidBundleTiers),
		errors.Is(err, channelsDomain.ErrBolBundlePriceStep),
		errors.Is(err, channelsDomain.ErrBolPriceOutOfRange),
		errors.Is(err, channelsDomain.ErrBolFeeTooHigh),
		errors.Is(err, integrationsDomain.ErrInvalidBolShippingCost),
		errors.Is(err, integrationsDomain.ErrInvalidWooVATNumberMetaKeys),
		errors.Is(err, channelsDomain.ErrCannotPushBulkPoolSKU):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
	case errors.Is(err, channelsDomain.ErrBolCommissionRequestFailed),
		errors.Is(err, channelsDomain.ErrBolOfferRequestFailed),
		errors.Is(err, integrationsDomain.ErrBolEconomicOperatorsRequestFailed):
		middleware.FailErr(c, http.StatusBadGateway, "UPSTREAM_ERROR", err)
	default:
		log.Printf("integrations: unhandled error: %v", err)
		middleware.Fail(c, http.StatusInternalServerError, "INTERNAL", "internal server error")
	}
	return err
}
