package documents_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"

	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
)

type fixedEmailLook struct{ l mcDomain.EmailLook }

func (f fixedEmailLook) Get(context.Context) (mcDomain.EmailLook, error) { return f.l, nil }

// #387: the quote email's button wears the shop's main colour, with text
// that reads on it; without a look of its own, the built-in dark grey.
func TestSendOnline_ButtonInTheShopsColour(t *testing.T) {
	f := onlineSetup(t, signing)
	f.sendOnline(t)
	assert.Contains(t, f.mail.sent[0].HTMLBody, "background:#1f2937;color:#ffffff")

	f.svc = f.svc.WithEmailLook(fixedEmailLook{mcDomain.EmailLook{Color: "#ffd60a"}})
	f.sendOnline(t)
	assert.Contains(t, f.mail.sent[1].HTMLBody, "background:#ffd60a;color:#111111")
}
