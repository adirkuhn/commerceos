package deliveries

import (
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	gendeliveries "github.com/adirkuhn/commerceos/api/deliveries"
	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

func (h *Handler) GetDeliveryDay(c *gin.Context, date openapi_types.Date) {
	day, err := h.uc.ListDay.Execute(c.Request.Context(), date.Time)
	if mapError(c, err) != nil {
		return
	}
	out := gendeliveries.DeliveryDay{Date: openapi_types.Date{Time: day.Date}, Stops: make([]gendeliveries.DeliveryStop, 0, len(day.Stops))}
	for _, s := range day.Stops {
		stop, err := toGenStop(s)
		if mapError(c, err) != nil {
			return
		}
		out.Stops = append(out.Stops, stop)
	}
	c.JSON(http.StatusOK, gendeliveries.DeliveryDayResponse{Data: out})
}

func toGenStop(s deliveriesDomain.Stop) (gendeliveries.DeliveryStop, error) {
	o := s.Order
	id, err := uuid.Parse(o.ID)
	if err != nil {
		return gendeliveries.DeliveryStop{}, err
	}
	out := gendeliveries.DeliveryStop{
		SalesOrderId: id, Number: o.Number, Status: string(o.Status), CustomerNote: o.CustomerNote,
		Recipient: toGenRecipient(o), HasColdChain: s.HasColdChain(),
		Lines: make([]gendeliveries.DeliveryStopLine, len(s.Lines)),
	}
	if d := o.LocalDelivery; d != nil {
		out.SlotStart, out.SlotEnd, out.PresenceConfirmedAt = d.Slot.Start, d.Slot.End, presenceUTC(d.PresenceConfirmedAt)
	}
	for i, l := range s.Lines {
		out.Lines[i] = gendeliveries.DeliveryStopLine{Name: l.Name, SkuId: l.SKUID, SkuCode: l.SKUCode, Quantity: l.Quantity, ColdChain: l.ColdChain}
	}
	return out, nil
}

func toGenRecipient(o omsDomain.SalesOrder) gendeliveries.DeliveryRecipient {
	a := o.Shipping
	phone := a.Phone
	if phone == "" {
		phone = o.Billing.Phone
	}
	return gendeliveries.DeliveryRecipient{
		Name: strings.TrimSpace(a.FirstName + " " + a.LastName), Company: a.Company,
		Address1: a.Address1, Address2: a.Address2, Postcode: a.Postcode, City: a.City, Country: a.Country,
		Phone: phone, Email: o.Billing.Email,
	}
}

func presenceUTC(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}
