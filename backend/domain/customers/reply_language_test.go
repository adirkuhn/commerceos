package customers_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
)

// #386: a reply about a customer's number is in the first language known:
// the order the link was made for, the customer's latest order with one,
// the customer's own, the shop's; English when none is (all of them "").
func TestReplyLanguage(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   customersDomain.ReplyLanguages
		want string
	}{
		{"the link's order", customersDomain.ReplyLanguages{LinkOrder: "pt-BR", LatestOrder: "nl", Customer: "en", Shop: "nl"}, "pt-BR"},
		{"the latest order", customersDomain.ReplyLanguages{LatestOrder: "nl", Customer: "en", Shop: "pt-BR"}, "nl"},
		{"the customer's", customersDomain.ReplyLanguages{Customer: "en", Shop: "pt-BR"}, "en"},
		{"the shop's", customersDomain.ReplyLanguages{Shop: "pt-BR"}, "pt-BR"},
		{"none: English", customersDomain.ReplyLanguages{}, ""},
		{"an unknown one is skipped", customersDomain.ReplyLanguages{LinkOrder: "fr", Customer: "nl"}, "nl"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, tc.in.Resolve())
		})
	}
}
