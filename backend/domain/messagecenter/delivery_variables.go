package messagecenter

import (
	"time"

	"github.com/adirkuhn/commerceos/domain/deliverywindow"
	"github.com/adirkuhn/commerceos/domain/locale"
)

// deliveryStages are the parcel stages whose messages may tell when the
// parcel is expected (#387): with the carrier and out for delivery. A
// parcel delivered, at a pickup point or with a problem has no use for it.
var deliveryStages = map[string]bool{"with_carrier": true, "out_for_delivery": true}

// DeliveryVariables are a parcel message's delivery_date, delivery_from
// and delivery_until (#387), written at now in lang and in the window's
// own time zone: the date only when it is not today there. All empty when
// no window is known, it has ended or stage is not one that tells it.
func DeliveryVariables(w *deliverywindow.Window, stage string, now time.Time, lang locale.Locale) map[string]any {
	out := map[string]any{"delivery_date": "", "delivery_from": "", "delivery_until": ""}
	if w == nil || !deliveryStages[stage] {
		return out
	}
	shown, ok := w.ShownAt(now, lang)
	if !ok {
		return out
	}
	out["delivery_date"], out["delivery_from"], out["delivery_until"] = shown.Date, shown.From, shown.Until
	return out
}
