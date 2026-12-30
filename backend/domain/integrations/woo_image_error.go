package integrations

import "fmt"

// WooInvalidImageError is ErrWooInvalidImageID for one image: ImageID is
// the id WooCommerce refused, 0 when its answer did not say (#389).
type WooInvalidImageError struct {
	ImageID int
	Message string
}

func (e *WooInvalidImageError) Error() string {
	return fmt.Sprintf("%v: %s", ErrWooInvalidImageID, e.Message)
}

func (e *WooInvalidImageError) Unwrap() error { return ErrWooInvalidImageID }
