package channels

// BolOfferLinkState is how one sellable variant of a product stands with
// Bol's offer for its EAN.
type BolOfferLinkState string

const (
	// BolOfferNotLinked: no offer linked, and no other listing holds one
	// for this EAN -- the next push links or creates it.
	BolOfferNotLinked BolOfferLinkState = "not_linked"
	// BolOfferLinked: linked to an offer made for this EAN (or one whose
	// EAN is not known yet).
	BolOfferLinked BolOfferLinkState = "linked"
	// BolOfferEANChangedState: linked to an offer made for another EAN;
	// nothing is pushed to it (see ProductChannelListing.BolOfferEANChanged).
	BolOfferEANChangedState BolOfferLinkState = "ean_changed"
	// BolOfferLinkedElsewhere: not linked, and the offer for this EAN is
	// linked to another listing.
	BolOfferLinkedElsewhere BolOfferLinkState = "linked_elsewhere"
)

// BolOfferLinkStateOf answers the state of a variant whose EAN is now ean
// (empty when it has none, or none Bol accepts): listing is its own Bol
// listing (nil when it has none) and holder the listing that holds the
// offer made for ean, if another one does.
func BolOfferLinkStateOf(listing *ProductChannelListing, ean string, holder *ProductChannelListing) BolOfferLinkState {
	if listing != nil {
		if ean != "" && listing.BolOfferEANChanged(ean) {
			return BolOfferEANChangedState
		}
		return BolOfferLinked
	}
	if holder != nil {
		return BolOfferLinkedElsewhere
	}
	return BolOfferNotLinked
}
