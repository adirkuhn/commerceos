package messagecenter

import "github.com/adirkuhn/commerceos/domain/locale"

// OutForDeliveryTodayRefreshKey is the once-per-shop step that gives an
// "Out for delivery" message a shop never edited the words of #406: it
// says "today" only when the carrier's expected delivery time is today,
// not on every status the carrier calls distribution. A template it
// edited keeps its words.
const OutForDeliveryTodayRefreshKey = "out-for-delivery-today:2026-12"

// outForDeliveryBefore406 are the fingerprints of the built-in "Out for
// delivery" words before #406 (testdata/out_for_delivery_before_406.json).
var outForDeliveryBefore406 = map[string]map[string]locale.Locale{
	DefaultShipmentOutForDelivery: {
		"d251794097d9495b8d37901d18f5e465860a55d514e7a26febc32a251bb3915b": locale.English,
		"289bbc68f72b1a2a5f8c1053d01bc39594ebe58ccb1bdbe2b61cec225e09767d": locale.Dutch,
		"ad59c09d7077a65f5267cb6661516af48327311967e5dd3506878e6aa3cd6458": locale.Portuguese,
	},
}
