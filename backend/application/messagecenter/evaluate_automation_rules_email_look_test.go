package messagecenter_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/domain/locale"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
)

type fixedLook struct{ l mcDomain.EmailLook }

func (f fixedLook) Get(context.Context) (mcDomain.EmailLook, error) { return f.l, nil }

// #387: the shop's colour and logo head its customer emails; without a
// look of its own they look as before.
func TestEmailLook_shapesTheBuiltInEmails(t *testing.T) {
	morning := time.Date(2026, 7, 15, 6, 0, 0, 0, time.UTC)
	html, _ := windowRun(t, windowCase{key: mcDomain.DefaultShipmentDelivered, stage: "delivered", lang: locale.English, now: morning})
	assert.Contains(t, html, `background-color:#1f2937;color:#ffffff;padding:20px 24px`)
	assert.NotContains(t, html, "<img")

	html, _ = windowRun(t, windowCase{key: mcDomain.DefaultShipmentDelivered, stage: "delivered", lang: locale.English, now: morning,
		look: &mcDomain.EmailLook{Color: "#ffd60a", LogoURL: "https://cdn.example/logo.png"}})
	assert.Contains(t, html, `background-color:#ffd60a;color:#111111;padding:20px 24px`)
	assert.Contains(t, html, `<img src="https://cdn.example/logo.png"`)
	assert.Contains(t, html, `style="display:inline-block;background-color:#ffd60a;color:#111111`, "the tracking button")
}

var _ = customersDomain.TrackingBoth
