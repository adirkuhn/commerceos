package emailin_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/emailin"
)

func TestAddress(t *testing.T) {
	assert.Equal(t, "jan@example.com", emailin.Address("Jan Voorbeeld <Jan@Example.COM>"))
	assert.Equal(t, "jan@example.com", emailin.Address(" jan@example.com "))
	assert.Equal(t, "", emailin.Address("no address here"))
	assert.Equal(t, "example.com", emailin.DomainOf("jan@example.com"))
	assert.Equal(t, "", emailin.DomainOf(""))
}

func TestNormalizeSender(t *testing.T) {
	cases := map[string]string{
		"Jan@Example.com":                 "jan@example.com",
		" example.com ":                   "example.com",
		"@Example.com":                    "example.com",
		"Shop <billing@shop.example.com>": "billing@shop.example.com",
	}
	for in, want := range cases {
		got, err := emailin.NormalizeSender(in)
		assert.NoError(t, err, in)
		assert.Equal(t, want, got, in)
	}
	for _, bad := range []string{"", "localhost", "a@", "@", "a b.com", "a@@b.com", "x@-bad-.com"} {
		_, err := emailin.NormalizeSender(bad)
		assert.ErrorIs(t, err, emailin.ErrInvalidSender, bad)
	}
}

func TestIgnored(t *testing.T) {
	list := []string{"news@example.com", "spam.example"}
	assert.True(t, emailin.Ignored(list, "news@example.com"), "the exact address")
	assert.False(t, emailin.Ignored(list, "billing@example.com"), "another address of that domain")
	assert.True(t, emailin.Ignored(list, "a@spam.example"), "a whole domain")
	assert.True(t, emailin.Ignored(list, "a@mail.spam.example"), "and its subdomains")
	assert.False(t, emailin.Ignored(list, "a@notspam.example"))
	assert.False(t, emailin.Ignored(list, ""))
}

func TestLooksLikeBill(t *testing.T) {
	bills := map[string][2]string{
		"receipt in the subject":   {"Your receipt", ""},
		"dutch word":               {"Uw FACTUUR van december", ""},
		"plural":                   {"New invoices", ""},
		"portuguese":               {"Nota fiscal eletrônica", ""},
		"german in the text":       {"Hallo", "anbei die Rechnung für Dezember"},
		"euro sign and comma":      {"Thanks", "Total € 12,34"},
		"code after the amount":    {"Thanks", "Total 1.234,50 EUR"},
		"code before, dot decimal": {"Thanks", "Amount: EUR 12.34"},
	}
	for name, c := range bills {
		assert.True(t, emailin.LooksLikeBill(c[0], c[1]), name)
	}
	others := map[string][2]string{
		"security alert":    {"Security alert", "A new sign-in on your account. If this was you, you don't need to do anything."},
		"part of a word":    {"Billing settings changed", "Your bonus programme"},
		"a number, no coin": {"Version 12.34 released", "Europe 12,34"},
		"newsletter":        {"Our December news", "Read about our new shop"},
	}
	for name, c := range others {
		assert.False(t, emailin.LooksLikeBill(c[0], c[1]), name)
	}
}
