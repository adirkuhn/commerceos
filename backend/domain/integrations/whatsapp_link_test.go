package integrations_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/integrations"
)

func TestWhatsAppNumberFromJID(t *testing.T) {
	cases := map[string]struct {
		jid    string
		number string
		ok     bool
	}{
		"with device part":    {"31612345678:12@s.whatsapp.net", "31612345678", true},
		"without device part": {"31612345678@s.whatsapp.net", "31612345678", true},
		"empty":               {"", "", false},
		"a group":             {"120363025@g.us", "", false},
		"a hidden-number lid": {"123456789:3@lid", "", false},
		"not digits":          {"abc:1@s.whatsapp.net", "", false},
		"too short":           {"123@s.whatsapp.net", "", false},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got, ok := integrations.WhatsAppNumberFromJID(tc.jid)
			assert.Equal(t, tc.ok, ok)
			assert.Equal(t, tc.number, got)
		})
	}
}

func ptr(s string) *string { return &s }

func TestReadWhatsAppLink_eachGatewayAnswerHasItsOwnState(t *testing.T) {
	linkedInstance := &integrations.EvolutionInstance{Name: "shop", Jid: "31612345678:4@s.whatsapp.net", LoggedIn: true}
	cases := map[string]struct {
		status   integrations.EvolutionStatus
		err      error
		instance *integrations.EvolutionInstance
		want     integrations.WhatsAppLink
	}{
		"linked": {
			status: integrations.EvolutionStatus{Connected: true, LoggedIn: true}, instance: linkedInstance,
			want: integrations.WhatsAppLink{State: integrations.WhatsAppLinkLinked, LinkedNumber: "31612345678"},
		},
		"linked, no admin key: no number": {
			status: integrations.EvolutionStatus{Connected: true, LoggedIn: true},
			want:   integrations.WhatsAppLink{State: integrations.WhatsAppLinkLinked},
		},
		"waiting for the QR code": {
			status: integrations.EvolutionStatus{Connected: true, LoggedIn: false},
			want:   integrations.WhatsAppLink{State: integrations.WhatsAppLinkWaitingQR},
		},
		"unlinked, with the reason": {
			status:   integrations.EvolutionStatus{},
			instance: &integrations.EvolutionInstance{Name: "shop", Jid: "31612345678:4@s.whatsapp.net", DisconnectReason: "401: logged out from another device"},
			// the jid stays stored after unlinking: no number then
			want: integrations.WhatsAppLink{State: integrations.WhatsAppLinkUnlinked, Reason: "401: logged out from another device"},
		},
		"wrong key": {
			err:  integrations.ErrEvolutionUnauthorized,
			want: integrations.WhatsAppLink{State: integrations.WhatsAppLinkWrongKey},
		},
		"gateway not reachable": {
			err:  errors.New("dial tcp: connection refused"),
			want: integrations.WhatsAppLink{State: integrations.WhatsAppLinkUnreachable},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tc.want, integrations.ReadWhatsAppLink(tc.status, tc.err, tc.instance))
		})
	}
}

func TestWhatsAppLink_compareWithTheSavedNumber(t *testing.T) {
	linked := integrations.WhatsAppLink{State: integrations.WhatsAppLinkLinked, LinkedNumber: "31612345678"}

	assert.True(t, linked.CanFill(nil), "empty field is filled")
	assert.True(t, linked.CanFill(ptr("")))
	assert.False(t, linked.CanFill(ptr("31612345678")), "same number: nothing to do")
	assert.False(t, linked.CanFill(ptr("31699999999")), "a typed number is never overwritten")
	assert.True(t, linked.Differs(ptr("31699999999")), "a different number is reported")
	assert.False(t, linked.Differs(ptr("31612345678")))
	assert.False(t, linked.Differs(nil), "nothing saved: nothing differs, it can be filled")

	unknown := integrations.WhatsAppLink{State: integrations.WhatsAppLinkLinked}
	assert.False(t, unknown.CanFill(nil), "no linked number: nothing to fill")
	assert.False(t, unknown.Differs(ptr("31699999999")))
}
