package messagecenter

import "github.com/adirkuhn/commerceos/domain/locale"

// PickupPointRefreshKey is the once-per-shop step that gives a "Ready at
// the pickup point" message a shop never edited the words of #407: the
// pickup point's name, address and map link when the carrier names it.
// A template it edited keeps its words.
const PickupPointRefreshKey = "pickup-point-address:2026-12"

// pickupReadyBefore407 are the fingerprints of the built-in "Ready at the
// pickup point" words before #407 (testdata/pickup_ready_before_407.json).
var pickupReadyBefore407 = map[string]map[string]locale.Locale{
	DefaultShipmentPickupReady: {
		"406b7e3282c027671bebadb2971ffe4ce13a5d0b419da7a6d4c9957940fdcab3": locale.English,
		"77a6977622d0b3908a6a1b28d17d13e8bd6fdf5cb4d540f8fae05e7c1466b836": locale.Dutch,
		"7bd4f7f9d81dff9c2cbb5b65adccbaaf9c4201f9ad1670704b19b82b33740e92": locale.Portuguese,
	},
}
