package bank_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"gorm.io/gorm"

	appbanking "github.com/adirkuhn/commerceos/application/banking"

	bankhandler "github.com/adirkuhn/commerceos/infrastructure/handlers/bank"
)

// The API and the daily sync build the bank service here; a service
// built without payout booking never matches an arrived payout (#171).
func TestNewService_booksPayouts(t *testing.T) {
	svc := bankhandler.NewService(&gorm.DB{Config: &gorm.Config{}}, nil, appbanking.Feeds{}, nil)
	assert.True(t, svc.BooksPayouts(), "the bank service must match arrived payouts and book their fees")
}
