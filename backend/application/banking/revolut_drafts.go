package banking

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/bankfeed"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/internal/crypto"
)

// Paying suppliers through Revolut: a batch becomes a payment draft in
// Revolut Business, which the shop checks, approves and sends there.
// CommerceOS never sends money itself, and an invoice is paid only when
// the bank transaction comes in through the daily import and is matched.

// RevolutPayOptions is what the shop can pay through Revolut with.
type RevolutPayOptions struct {
	// Offered: the shop switched Revolut drafts on and reads an account
	// through a Revolut key.
	Offered bool
	// DefaultAccountID is the account a draft pays from unless another is
	// chosen: the shop's choice, or else the first.
	DefaultAccountID string
	// AccountIDs are the shop's accounts read through a Revolut key.
	AccountIDs []string
}

// revolutPayer is who pays a draft: the connection's key and Revolut's id
// of the account.
type revolutPayer struct {
	access    bankfeed.KeyAccess
	accountID string
}

// revolutLinks are the accounts read through a Revolut connection with an
// API key, by the shop's account id, in the connections' order.
func (s *Service) revolutLinks(ctx context.Context) ([]string, map[string]banking.Connection, map[string]string, error) {
	var list []banking.Connection
	if err := s.run(ctx, "listRevolutAccounts", func(ctx context.Context) error {
		var err error
		list, err = s.conns.ListConnections(ctx)
		return err
	}); err != nil {
		return nil, nil, nil, err
	}
	var ids []string
	conn, external := map[string]banking.Connection{}, map[string]string{}
	for _, c := range list {
		if c.Provider != banking.FeedRevolut || c.KeyEncrypted == "" {
			continue
		}
		for _, a := range c.Accounts {
			if _, seen := conn[a.AccountID]; !seen {
				ids = append(ids, a.AccountID)
				conn[a.AccountID], external[a.AccountID] = c, a.ExternalID
			}
		}
	}
	return ids, conn, external, nil
}

// draftsOn reads the shop's settings while it pays through Revolut;
// ErrBatchRevolutOff otherwise.
func (s *Service) draftsOn(ctx context.Context) (*banking.ConnectionSettings, error) {
	if s.feeds.Drafts == nil || s.conns == nil || s.settings == nil {
		return nil, banking.ErrBatchRevolutOff
	}
	st, err := s.loadSettings(ctx)
	if err != nil {
		return nil, err
	}
	if !st.Enabled || !st.RevolutDrafts {
		return nil, banking.ErrBatchRevolutOff
	}
	return st, nil
}

// RevolutPayOptions says whether batches can be paid through Revolut, and
// from which accounts.
func (s *Service) RevolutPayOptions(ctx context.Context) (RevolutPayOptions, error) {
	if s.feeds.Drafts == nil || s.conns == nil || s.settings == nil {
		return RevolutPayOptions{}, nil
	}
	st, err := s.loadSettings(ctx)
	if err != nil {
		return RevolutPayOptions{}, err
	}
	if !st.Enabled {
		return RevolutPayOptions{}, nil
	}
	ids, _, _, err := s.revolutLinks(ctx)
	if err != nil {
		return RevolutPayOptions{}, err
	}
	out := RevolutPayOptions{Offered: st.RevolutDrafts && len(ids) > 0, AccountIDs: ids}
	if slices.Contains(ids, st.RevolutDraftsAccountID) {
		out.DefaultAccountID = st.RevolutDraftsAccountID
	} else if len(ids) > 0 {
		out.DefaultAccountID = ids[0]
	}
	return out, nil
}

// revolutPayer is the key and Revolut account that pay from the shop's
// account.
func (s *Service) revolutPayer(ctx context.Context, accountID string) (revolutPayer, error) {
	if _, err := s.draftsOn(ctx); err != nil {
		return revolutPayer{}, err
	}
	_, conns, external, err := s.revolutLinks(ctx)
	if err != nil {
		return revolutPayer{}, err
	}
	c, ok := conns[accountID]
	if !ok {
		return revolutPayer{}, banking.ErrBatchRevolutAccount
	}
	key, err := crypto.Decrypt(s.feeds.Secret, c.KeyEncrypted)
	if err != nil {
		log.Printf("bank connection %s: the API key does not open: %v", c.ID, err)
		return revolutPayer{}, banking.ErrConnectionKeyUnreadable
	}
	signing, err := s.signingKey(c)
	if err != nil {
		return revolutPayer{}, err
	}
	return revolutPayer{access: bankfeed.KeyAccess{Key: key, SigningKey: signing}, accountID: external[accountID]}, nil
}

// sendToRevolut makes the batch and puts it in Revolut. The batch is kept
// before Revolut is asked, so a draft Revolut made is never lost track of;
// when Revolut refuses, it is removed again and its invoices can be paid
// another way. When Revolut does not answer it stays, to send again.
func (s *Service) sendToRevolut(ctx context.Context, in banking.BatchInput) (*banking.PaymentBatch, []banking.ItemProblem, error) {
	payer, err := s.revolutPayer(ctx, in.AccountID)
	if err != nil {
		return nil, nil, err
	}
	b, problems, err := s.createBatch(ctx, in)
	if err != nil {
		return nil, problems, err
	}
	if err := s.pushDraft(ctx, b, payer); err != nil {
		if !errors.Is(err, banking.ErrBatchRevolutUnsure) {
			if derr := s.run(ctx, "dropRefusedRevolutBatch", func(ctx context.Context) error {
				if err := s.batches.DeleteBatch(ctx, b.ID); err != nil {
					return err
				}
				return eventrecord.Record(ctx, s.outbox, events.BankPaymentBatchDeleted, b.ID, eventrecord.Data{"reason": "revolut_refused"})
			}); derr != nil {
				log.Printf("payment batch %s: drop after Revolut refused it: %v", b.ID, derr)
			}
		}
		return nil, nil, err
	}
	return b, nil, nil
}

// SendBatchToRevolut puts a Revolut batch in Revolut that is not there
// yet, as after Revolut did not answer. A draft already made for it is
// found by its title and not made twice.
func (s *Service) SendBatchToRevolut(ctx context.Context, id string) (*banking.PaymentBatch, error) {
	var b *banking.PaymentBatch
	if err := s.run(ctx, "getBankPaymentBatch", func(ctx context.Context) error {
		var err error
		b, err = s.batches.GetBatch(ctx, id)
		return err
	}); err != nil {
		return nil, err
	}
	if err := b.CanSendToRevolut(); err != nil {
		return nil, err
	}
	payer, err := s.revolutPayer(ctx, b.AccountID)
	if err != nil {
		return nil, err
	}
	if err := s.pushDraft(ctx, b, payer); err != nil {
		return nil, err
	}
	return b, nil
}

// pushDraft asks Revolut for the batch's payment draft and records it.
func (s *Service) pushDraft(ctx context.Context, b *banking.PaymentBatch, payer revolutPayer) error {
	id, err := s.feeds.Drafts.CreateDraft(ctx, payer.access, b.RevolutDraft(payer.accountID))
	if err != nil {
		return draftErr(err, *b)
	}
	now := s.now().UTC()
	return s.run(ctx, "sendBankPaymentBatchToRevolut", func(ctx context.Context) error {
		if err := s.batches.MarkSentToRevolut(ctx, b.ID, id, now); err != nil {
			return err
		}
		b.SentToRevolut(id, now)
		return eventrecord.Record(ctx, s.outbox, events.BankPaymentBatchSentToRevolut, b.ID, eventrecord.Data{
			"items": len(b.Items), "total_minor_units": b.Total()})
	})
}

// draftErr says why Revolut did not make the draft. Revolut's words are
// logged, never shown; a refused payee is named by the shop's own name
// for the supplier.
func draftErr(err error, b banking.PaymentBatch) error {
	log.Printf("payment batch %s: Revolut: %v", b.ID, err)
	var payee *bankfeed.PayeeError
	switch {
	case errors.As(err, &payee):
		if payee.Index >= 0 && payee.Index < len(b.Items) {
			return fmt.Errorf("%w: %s", banking.ErrBatchRevolutCounterparty, b.Items[payee.Index].CreditorName)
		}
		return banking.ErrBatchRevolutCounterparty
	case errors.Is(err, bankfeed.ErrPermission):
		return banking.ErrBatchRevolutPermission
	case errors.Is(err, bankfeed.ErrDraftRefused):
		return banking.ErrBatchRevolutRefused
	case errors.Is(err, bankfeed.ErrFailed), errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return banking.ErrBatchRevolutUnsure
	}
	return feedErr(err)
}

// UpdateRevolutDrafts offers paying through Revolut payment drafts or not,
// from the account unless another is chosen ("" for none); the account
// must be read through a Revolut key.
func (s *Service) UpdateRevolutDrafts(ctx context.Context, offered bool, accountID string) (*SettingsView, error) {
	if err := s.settingsAdmin(ctx); err != nil {
		return nil, err
	}
	if accountID != "" {
		if s.conns == nil {
			return nil, banking.ErrBatchRevolutAccount
		}
		ids, _, _, err := s.revolutLinks(ctx)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(ids, accountID) {
			return nil, banking.ErrBatchRevolutAccount
		}
	}
	return s.changeSettings(ctx, "updateRevolutDrafts", revolutDraftsChanged, func(st *banking.ConnectionSettings) error {
		st.SetRevolutDrafts(offered, accountID, s.now().UTC())
		return nil
	})
}
