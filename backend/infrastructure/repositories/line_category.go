package repositories

import (
	"strings"

	"github.com/adirkuhn/commerceos/domain/ledger"
)

// lineCategoryError reads a line's refused category: not one of the
// shop's revenue accounts (migration 279's trigger). It returns err
// itself when err is about something else.
func lineCategoryError(err error) error {
	if err != nil && strings.Contains(err.Error(), "LINE_CATEGORY_NOT_REVENUE") {
		return ledger.ErrNotRevenue
	}
	return err
}
