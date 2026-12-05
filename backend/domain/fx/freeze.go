package fx

import "strings"

// Freeze is the exchange rate a document in currency keeps once issued or
// booked: none in the shop's own currency, the rate typed in on the draft
// when there is one, else the one lookup finds for the document's date.
func Freeze(currency, shop string, chosen *int64, lookup func() (int64, error)) (*int64, error) {
	if strings.EqualFold(currency, shop) {
		return nil, nil
	}
	if chosen != nil {
		v := *chosen
		return &v, nil
	}
	v, err := lookup()
	if err != nil {
		return nil, err
	}
	return &v, nil
}

// CheckChosenRate checks a rate typed in on a draft: nil (follow the rate
// of the document's date) or a positive rate within range.
func CheckChosenRate(micros *int64) error {
	if micros != nil && (*micros <= 0 || *micros > maxRateMicros) {
		return ErrInvalidRate
	}
	return nil
}
