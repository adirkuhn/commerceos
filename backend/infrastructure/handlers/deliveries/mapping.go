package deliveries

import (
	"log"
	"math"
	"slices"
	"time"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	gendeliveries "github.com/adirkuhn/commerceos/api/deliveries"
	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
)

// toUUID turns a stored id (a uuid column) into the API's uuid; a value
// that isn't one is logged and sent as the nil uuid.
func toUUID(id string) openapi_types.UUID {
	u, err := uuid.Parse(id)
	if err != nil {
		log.Printf("deliveries: stored id %q is not a uuid: %v", id, err)
		return uuid.Nil
	}
	return u
}

func toDate(t time.Time) openapi_types.Date { return openapi_types.Date{Time: t} }

// kmOf is meters as km (3 decimals); nil stays nil.
func kmOf(meters *int) *float64 {
	if meters == nil {
		return nil
	}
	km := float64(*meters) / 1000
	return &km
}

// metersOf is km as whole meters, rounded.
func metersOf(km float64) int { return int(math.Round(km * 1000)) }

func toGenRate(r deliveriesDomain.Rate) gendeliveries.Rate {
	return gendeliveries.Rate{FixedMinor: r.FixedMinor, PerKmMinor: r.PerKmMinor}
}

func toGenCourier(c *deliveriesDomain.Courier) gendeliveries.Courier {
	methods := make([]string, 0, len(c.MethodRates))
	for m := range c.MethodRates {
		methods = append(methods, m)
	}
	slices.Sort(methods)
	rates := make([]gendeliveries.MethodRate, 0, len(methods))
	for _, m := range methods {
		r := c.MethodRates[m]
		rates = append(rates, gendeliveries.MethodRate{ShippingMethod: m, FixedMinor: r.FixedMinor, PerKmMinor: r.PerKmMinor})
	}
	return gendeliveries.Courier{
		Id: toUUID(c.ID), Name: c.Name, Kind: gendeliveries.CourierKind(c.Kind), Email: c.Email, Phone: c.Phone,
		CurrencyCode: c.CurrencyCode, VatRateBasisPoints: c.VATRateBasisPoints, DefaultRate: toGenRate(c.DefaultRate),
		MethodRates: rates, Active: c.Active, CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt,
	}
}

func fromGenCourierInput(in gendeliveries.CourierInput) deliveriesDomain.CourierInput {
	out := deliveriesDomain.CourierInput{
		Name: in.Name, Kind: deliveriesDomain.CourierKind(in.Kind), Email: in.Email, Phone: in.Phone, CurrencyCode: in.CurrencyCode,
		VATRateBasisPoints: in.VatRateBasisPoints, Active: &in.Active,
		DefaultRate: deliveriesDomain.Rate{FixedMinor: in.DefaultRate.FixedMinor, PerKmMinor: in.DefaultRate.PerKmMinor},
		MethodRates: make(map[string]deliveriesDomain.Rate, len(in.MethodRates)),
	}
	for _, r := range in.MethodRates {
		out.MethodRates[r.ShippingMethod] = deliveriesDomain.Rate{FixedMinor: r.FixedMinor, PerKmMinor: r.PerKmMinor}
	}
	return out
}

func toGenAssignment(a deliveriesDomain.Assignment) gendeliveries.DeliveryAssignment {
	return gendeliveries.DeliveryAssignment{
		SalesOrderId: toUUID(a.SalesOrderID), CourierId: toUUID(a.CourierID), DeliveryDate: toDate(a.DeliveryDate),
		DistanceKm: kmOf(a.DistanceMeters), OrderNumber: a.OrderNumber, ShippingMethod: a.ShippingMethod,
		ShippingMethodTitle: a.ShippingMethodTitle, RecipientName: a.RecipientName, RecipientCity: a.RecipientCity,
		AssignedAt: a.AssignedAt,
	}
}

func toGenAssignments(as []deliveriesDomain.Assignment) []gendeliveries.DeliveryAssignment {
	out := make([]gendeliveries.DeliveryAssignment, 0, len(as))
	for _, a := range as {
		out = append(out, toGenAssignment(a))
	}
	return out
}

func toGenTotals(t deliveriesDomain.Totals) gendeliveries.Totals {
	return gendeliveries.Totals{SubtotalMinor: t.SubtotalMinor, VatMinor: t.VATMinor, TotalMinor: t.TotalMinor}
}

func toGenStatement(s *deliveriesDomain.Statement) gendeliveries.CourierStatement {
	lines := make([]gendeliveries.StatementLine, 0, len(s.Lines))
	for _, l := range s.Lines {
		line := gendeliveries.StatementLine{
			SalesOrderId: toUUID(l.SalesOrderID), OrderNumber: l.OrderNumber, DeliveryDate: toDate(l.DeliveryDate),
			ShippingMethod: l.ShippingMethod, ShippingMethodTitle: l.ShippingMethodTitle,
			RecipientName: l.RecipientName, RecipientCity: l.RecipientCity, DistanceKm: kmOf(l.DistanceMeters),
			Rate: toGenRate(l.Rate), AmountMinor: l.AmountMinor, NeedsKm: l.NeedsKm,
		}
		if l.PayoutID != "" {
			id := toUUID(l.PayoutID)
			line.PayoutId = &id
		}
		line.CustomerId = optUUID(l.CustomerID)
		lines = append(lines, line)
	}
	return gendeliveries.CourierStatement{
		Courier: toGenCourier(s.Courier), From: toDate(s.From), To: toDate(s.To),
		Lines: lines, Unpaid: toGenTotals(s.Unpaid), NeedsKm: s.NeedsKm,
	}
}

func toGenPayout(p *deliveriesDomain.Payout) gendeliveries.Payout {
	lines := make([]gendeliveries.PayoutLine, 0, len(p.Lines))
	for _, l := range p.Lines {
		lines = append(lines, gendeliveries.PayoutLine{
			SalesOrderId: toUUID(l.SalesOrderID), OrderNumber: l.OrderNumber, ShippingMethod: l.ShippingMethod,
			ShippingMethodTitle: l.ShippingMethodTitle, RecipientName: l.RecipientName, RecipientCity: l.RecipientCity,
			CustomerId:   optUUID(l.CustomerID),
			DeliveryDate: toDate(l.DeliveryDate), DistanceKm: kmOf(l.DistanceMeters), Rate: toGenRate(l.Rate), AmountMinor: l.AmountMinor,
		})
	}
	files := make([]gendeliveries.PayoutFile, 0, len(p.Files))
	for _, f := range p.Files {
		files = append(files, toGenPayoutFile(f))
	}
	out := gendeliveries.Payout{
		Id: toUUID(p.ID), CourierId: toUUID(p.CourierID), CourierName: p.CourierName, CurrencyCode: p.CurrencyCode,
		PeriodFrom: toDate(p.PeriodFrom), PeriodTo: toDate(p.PeriodTo), VatRateBasisPoints: p.VATRateBasisPoints,
		Totals: toGenTotals(p.Totals), InvoiceReference: p.InvoiceReference, Note: p.Note,
		Status: gendeliveries.PayoutStatus(p.Status), CreatedAt: p.CreatedAt, PaidAt: p.PaidAt, VoidedAt: p.VoidedAt,
		Deliveries: p.Deliveries, Lines: lines, Files: files,
	}
	if p.PaidOn != nil {
		d := toDate(*p.PaidOn)
		out.PaidOn = &d
	}
	return out
}

func toGenPayoutFile(f deliveriesDomain.PayoutFile) gendeliveries.PayoutFile {
	return gendeliveries.PayoutFile{
		Id: toUUID(f.ID), FileName: f.FileName, ContentType: f.ContentType, SizeBytes: f.SizeBytes,
		Url: f.URL, UploadedAt: f.UploadedAt,
	}
}

// optUUID is nil for an empty id.
func optUUID(id string) *openapi_types.UUID {
	if id == "" {
		return nil
	}
	u := toUUID(id)
	return &u
}

func toGenSkipped(skipped []appSkipped) []gendeliveries.SkippedOrder {
	out := make([]gendeliveries.SkippedOrder, 0, len(skipped))
	for _, s := range skipped {
		out = append(out, gendeliveries.SkippedOrder{SalesOrderId: toUUID(s.SalesOrderID), Code: errorCode(s.Err)})
	}
	return out
}

func uuidStrings(ids []openapi_types.UUID) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = id.String()
	}
	return out
}
