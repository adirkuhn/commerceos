package shipping

import (
	"errors"
	"log"
	"net/http"

	"github.com/gin-gonic/gin"
	openapi_types "github.com/oapi-codegen/runtime/types"

	genshipping "github.com/adirkuhn/commerceos/api/shipping"
	appshipping "github.com/adirkuhn/commerceos/application/shipping"
	"github.com/adirkuhn/commerceos/domain/deliverywindow"
	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

func (h *Handler) CreateShipment(c *gin.Context) {
	var req genshipping.CreateShipmentJSONRequestBody
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	userID := ""
	if claims := middleware.ClaimsFromGin(c); claims != nil {
		userID = claims.UserID
	}
	in := appshipping.CreateShipmentInput{
		SalesOrderID: req.SalesOrderId.String(), ConnectionID: req.ConnectionId.String(), Carrier: shippingDomain.Carrier(req.Carrier),
		Recipient:         recipientInput(req.Recipient),
		UserID:            userID,
		SignatureRequired: req.SignatureRequired, OnlyRecipient: req.OnlyRecipient, Insure: req.Insure,
	}
	if req.PackageType != nil {
		pt := shippingDomain.PackageType(*req.PackageType)
		in.PackageType = &pt
	}
	if req.LabelFormat != nil {
		in.LabelFormat = string(*req.LabelFormat)
	}

	shipment, err := h.createShipment.Execute(c.Request.Context(), in)
	if err != nil {
		mapErr(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": shipmentToResponse(*shipment), "error": nil})
}

func (h *Handler) ExportMyParcelOrder(c *gin.Context, connectionId openapi_types.UUID, salesOrderId openapi_types.UUID) {
	var req genshipping.ExportMyParcelOrderJSONRequestBody
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	userID := ""
	if claims := middleware.ClaimsFromGin(c); claims != nil {
		userID = claims.UserID
	}
	in := appshipping.ExportMyParcelOrderInput{
		SalesOrderID: salesOrderId.String(), ConnectionID: connectionId.String(), Carrier: shippingDomain.Carrier(req.Carrier),
		Recipient: recipientInput(req.Recipient),
		UserID:    userID,
	}

	order, err := h.exportMyParcelOrder.Execute(c.Request.Context(), in)
	if err != nil {
		mapErr(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": genshipping.MyParcelFulfilmentOrder{
		Id: &order.ID, ConnectionId: &order.ConnectionID, SalesOrderId: &order.SalesOrderID,
		MyparcelUuid: &order.MyParcelUUID, Status: &order.Status,
	}, "error": nil})
}

func (h *Handler) GetShipmentLabel(c *gin.Context, shipmentId openapi_types.UUID, params genshipping.GetShipmentLabelParams) {
	size := ""
	if params.Size != nil {
		size = string(*params.Size)
	}
	label, err := h.getLabel.Execute(c.Request.Context(), shipmentId.String(), size)
	if err != nil {
		mapErr(c, err)
		return
	}
	c.Data(http.StatusOK, label.ContentType, label.Data)
}

func (h *Handler) ListShipmentsForOrder(c *gin.Context, salesOrderId openapi_types.UUID) {
	shipments, err := h.listShipments.Execute(c.Request.Context(), salesOrderId.String())
	if err != nil {
		mapErr(c, err)
		return
	}
	out := make([]genshipping.Shipment, len(shipments))
	for i, s := range shipments {
		out[i] = shipmentToResponse(s)
	}
	c.JSON(http.StatusOK, gin.H{"data": out, "error": nil})
}

// GetShipment answers GET /shipping/shipments/{shipmentId}: one shipment,
// for its hover card and its short link.
func (h *Handler) GetShipment(c *gin.Context, shipmentId openapi_types.UUID) {
	s, err := h.getShipment.Execute(c.Request.Context(), shipmentId.String())
	switch {
	case errors.Is(err, shippingDomain.ErrShipmentNotFound):
		mapErr(c, err)
		return
	case err != nil:
		// A plain read talks to no carrier: anything else is our own
		// failure, never shown (mapErr's default would pass it on as an
		// upstream message).
		log.Printf("shipping: getShipment: %v", err)
		middleware.Fail(c, http.StatusInternalServerError, "internal", "internal server error")
		return
	}
	resp := shipmentToResponse(*s)
	c.JSON(http.StatusOK, genshipping.ShipmentResponse{Data: &resp})
}

func (h *Handler) CancelShipment(c *gin.Context, shipmentId openapi_types.UUID) {
	userID := ""
	if claims := middleware.ClaimsFromGin(c); claims != nil {
		userID = claims.UserID
	}
	result, err := h.cancelShipment.Execute(c.Request.Context(), appshipping.CancelShipmentInput{
		ShipmentID: shipmentId.String(), UserID: userID,
	})
	if err != nil {
		mapErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": genshipping.CancelShipmentResult{
		DeletedOnMyparcel: &result.DeletedOnMyParcel, CarrierError: &result.CarrierError, LabelKept: &result.LabelKept, Message: &result.Message,
	}, "error": nil})
}

func shipmentToResponse(s shippingDomain.Shipment) genshipping.Shipment {
	carrier, status := int(s.Carrier), s.Status
	resp := genshipping.Shipment{
		Id: &s.ID, SalesOrderId: &s.SalesOrderID, ConnectionId: &s.ConnectionID, Carrier: &carrier,
		Barcode: &s.Barcode, Status: &status, StatusMain: &s.StatusMain, TrackingUrl: &s.TrackingURL, LabelFormat: &s.LabelFormat,
		CreatedAt: &s.CreatedAt, CancelledAt: s.CancelledAt, CancelNote: &s.CancelNote,
		CancelDeletedOnCarrier: cancelDeletedOnCarrier(s), CancelCarrierError: cancelCarrierError(s), CancelLabelKept: cancelLabelKept(s),
		DeliveryWindow: deliveryWindowResponse(s.DeliveryWindow), PickupPoint: pickupPointResponse(s.PickupPoint),
		Recipient: &genshipping.RecipientAddress{
			Person: s.RecipientPerson, Company: &s.RecipientCompany, Street: s.RecipientStreet,
			Number: &s.RecipientNumber, NumberSuffix: &s.RecipientNumberSuffix, PostalCode: &s.RecipientPostalCode,
			City: s.RecipientCity, Cc: s.RecipientCC, Email: &s.RecipientEmail, Phone: &s.RecipientPhone,
		},
	}
	return resp
}

// deliveryWindowResponse is the expected delivery time (#387), its times
// with the delivery address's own offset; nil when none is known.
func deliveryWindowResponse(w *deliverywindow.Window) *genshipping.DeliveryWindow {
	if w == nil {
		return nil
	}
	return &genshipping.DeliveryWindow{
		Start: w.Start, End: w.End, Type: genshipping.DeliveryWindowType(w.Kind), TimeZone: w.TimeZone,
	}
}

func cancelDeletedOnCarrier(s shippingDomain.Shipment) *bool {
	if s.CancelOutcome == nil {
		return nil
	}
	return &s.CancelOutcome.DeletedOnCarrier
}

func cancelLabelKept(s shippingDomain.Shipment) *bool {
	kept := s.CancelOutcome != nil && s.CancelOutcome.LabelKept
	return &kept
}

func cancelCarrierError(s shippingDomain.Shipment) *string {
	e := ""
	if s.CancelOutcome != nil {
		e = s.CancelOutcome.CarrierError
	}
	return &e
}

// recipientInput maps the contract's recipient address to the use cases'.
func recipientInput(r genshipping.RecipientAddress) appshipping.RecipientInput {
	return appshipping.RecipientInput{
		Person: r.Person, Company: deref(r.Company), Street: r.Street, Number: deref(r.Number), NumberSuffix: deref(r.NumberSuffix),
		PostalCode: deref(r.PostalCode), City: r.City, CC: r.Cc, Email: deref(r.Email), Phone: deref(r.Phone),
	}
}
