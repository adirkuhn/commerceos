package channels

// BolOfferRemoval is what happens on Bol to an offer a listing lets go of
// (unlinked, or replaced by a new offer for a changed EAN).
type BolOfferRemoval string

const (
	// BolOfferZeroStock sets the offer's stock to 0: it stays on Bol, not
	// for sale, and can be linked again. The default.
	BolOfferZeroStock BolOfferRemoval = "zero_stock"
	// BolOfferDelete deletes the offer on Bol.
	BolOfferDelete BolOfferRemoval = "delete"
	// BolOfferKeep leaves the offer on Bol as it is.
	BolOfferKeep BolOfferRemoval = "keep"
)

// ParseBolOfferRemoval reads a removal, "" meaning the default.
func ParseBolOfferRemoval(s string) (BolOfferRemoval, error) {
	switch r := BolOfferRemoval(s); r {
	case "":
		return BolOfferZeroStock, nil
	case BolOfferZeroStock, BolOfferDelete, BolOfferKeep:
		return r, nil
	}
	return "", ErrInvalidBolOfferRemoval
}
