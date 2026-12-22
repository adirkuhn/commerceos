package incoming

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/incoming"
	suppliersDomain "github.com/adirkuhn/commerceos/domain/suppliers"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

var notFound = []error{incoming.ErrNotFound, incoming.ErrNoThumbnail, incoming.ErrPaymentNotFound, incoming.ErrAttachmentNotFound, suppliersDomain.ErrSupplierNotFound}

var conflict = []error{incoming.ErrNotDraft, incoming.ErrUnbookLocked, incoming.ErrUnbookHasAssets, incoming.ErrUnbookInBatch, incoming.ErrNotBooked, incoming.ErrHasPayments, incoming.ErrAttachmentFromOrder, incoming.ErrNoLineChoice, incoming.ErrSupplierNotSuggested, incoming.ErrNotMailed}

func is(err error, list []error) bool {
	for _, e := range list {
		if errors.Is(err, e) {
			return true
		}
	}
	return false
}

func fail(c *gin.Context, err error) {
	switch {
	case is(err, notFound):
		middleware.FailErr(c, http.StatusNotFound, "NOT_FOUND", err)
	case is(err, conflict):
		middleware.FailErr(c, http.StatusConflict, "CONFLICT", err)
	case errors.Is(err, incoming.ErrThumbnailUnavailable):
		middleware.FailErr(c, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", err)
	case errors.Is(err, incoming.ErrFileTooLarge):
		middleware.FailErr(c, http.StatusRequestEntityTooLarge, "VALIDATION_ERROR", err)
	case isDomain(err):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
	default:
		middleware.FailErr(c, http.StatusInternalServerError, "INTERNAL_ERROR", err)
	}
}

// isDomain reports one of the incoming package's own refusals.
func isDomain(err error) bool {
	var e *errs.Coded
	return errors.As(err, &e)
}

// errorCode is an outcome's code for a bulk answer.
func errorCode(err error) string {
	var e *errs.Coded
	if errors.As(err, &e) {
		return e.Code()
	}
	return "INTERNAL_ERROR"
}
