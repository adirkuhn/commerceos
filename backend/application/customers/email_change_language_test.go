package customers_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appcustomers "github.com/adirkuhn/commerceos/application/customers"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
)

// #386: the email change emails go in the customer's latest order's
// language, else their own, else the shop's -- not English while one is
// known.
func TestEmailChange_mailsInTheLanguageKnown(t *testing.T) {
	for _, tc := range []struct {
		name, own string
		langs     replyLangs
		want      string
	}{
		{"the latest order's", "pt-BR", replyLangs{latest: map[string]string{"c-1": "nl"}, shop: "en"}, "nl"},
		{"the shop's", "", replyLangs{shop: "pt-BR"}, "pt-BR"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			w := newEmailWorld()
			w.customers["c-1"].Invoicing.Language = tc.own
			deps := func(txs int) appcustomers.EmailChangeDeps {
				d := w.deps(t, txs)
				d.Languages = tc.langs
				return d
			}

			e, err := appcustomers.NewRequestEmailChangeUseCase(deps(1)).Execute(ctx, "c-1", "ana@new.example", "user-1")
			require.NoError(t, err)
			subject, _ := customersDomain.EmailChangeMail("", tc.want)
			assert.Equal(t, subject, w.mails[0].Subject)

			require.NoError(t, appcustomers.NewConfirmEmailChangeUseCase(deps(2)).Execute(ctx, w.tokenOf(t)))
			_, err = appcustomers.NewDecideEmailChangeUseCase(deps(1)).Approve(ctx, "c-1", e.ID, "user-2")
			require.NoError(t, err)
			notice, _ := customersDomain.EmailChangedNotice("ana@new.example", tc.want)
			assert.Equal(t, notice, w.mails[len(w.mails)-1].Subject)
		})
	}
}
