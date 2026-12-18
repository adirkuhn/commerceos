//go:build integration

package repositories_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bankingapp "github.com/adirkuhn/commerceos/application/banking"
	journalapp "github.com/adirkuhn/commerceos/application/journal"
	appnotifications "github.com/adirkuhn/commerceos/application/notifications"
	postingapp "github.com/adirkuhn/commerceos/application/posting"
	"github.com/adirkuhn/commerceos/domain/bankfeed"
	"github.com/adirkuhn/commerceos/domain/bankfile"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/mbimport"
	notificationsDomain "github.com/adirkuhn/commerceos/domain/notifications"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// The cross-source matrix, bank transactions: every source that stores
// them (a bookkeeping import, a statement file, a live connection), each
// pair in both orders and each source twice, with the same real-world
// transaction; and two genuine equal transactions, which stay two.

// bankRecord is one real-world bank transaction as each source tells it:
// the books' date and words, the bank's (file and live connection).
type bankRecord struct {
	booksDay, bankDay    time.Time
	amountMinor          int64
	booksName, booksText string
	bankName, bankText   string
}

// matrixBankFeed is a live connection's bank: one account with rows.
type matrixBankFeed struct {
	state string
	rows  []bankfeed.Transaction
}

func (f *matrixBankFeed) Banks(context.Context, string) ([]bankfeed.Bank, error) {
	return []bankfeed.Bank{{Name: "Example Bank", Country: "NL", MaxConsent: 180 * 24 * time.Hour}}, nil
}
func (f *matrixBankFeed) Authorize(_ context.Context, a bankfeed.Authorization) (string, error) {
	f.state = a.State
	return "https://bank.example.com/auth", nil
}
func (f *matrixBankFeed) Session(_ context.Context, code string) (bankfeed.Session, error) {
	return bankfeed.Session{ID: "session-" + code, ValidUntil: time.Now().AddDate(0, 0, 180),
		Accounts: []bankfeed.Account{{ExternalID: "ext-main", IBAN: matrixIBAN, Currency: "EUR", Name: "Main"}}}, nil
}
func (f *matrixBankFeed) Close(context.Context, string) error { return nil }
func (f *matrixBankFeed) Transactions(context.Context, string, time.Time) ([]bankfeed.Transaction, error) {
	return f.rows, nil
}

// matrixKeyBank is Revolut Business read with an API key: the same
// account, its own ids for the same transactions.
type matrixKeyBank struct{ rows []bankfeed.Transaction }

func (b *matrixKeyBank) Accounts(context.Context, bankfeed.KeyAccess) ([]bankfeed.Account, error) {
	return []bankfeed.Account{{ExternalID: "rev-main", IBAN: matrixIBAN, Currency: "EUR", Name: "Main"}}, nil
}
func (b *matrixKeyBank) Feed(bankfeed.KeyAccess) bankfeed.Feed { return b }
func (b *matrixKeyBank) Transactions(context.Context, string, time.Time) ([]bankfeed.Transaction, error) {
	return b.rows, nil
}

type quietNotifier struct{}

func (quietNotifier) Execute(context.Context, appnotifications.CreateNotificationInput) (*notificationsDomain.Notification, error) {
	return &notificationsDomain.Notification{}, nil
}

const matrixIBAN = "NL91ABNA0417164300"

func rsaKeyPEM(t *testing.T) string {
	t.Helper()
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	return string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(k)}))
}

// bankMatrixEnv is a shop with a bank account, a bookkeeping import whose
// stand-in books hold the records, a statement file of them and a live
// connection whose bank holds them.
type bankMatrixEnv struct {
	t         *testing.T
	shop      importTestShop
	bank      *bankingapp.Service
	feed      *matrixBankFeed
	keyBank   *matrixKeyBank
	post      *postingapp.Service
	accountID string
	conn      string
	keyConn   string
	records   []bankRecord
	ids       []string
}

func newBankMatrixEnv(t *testing.T, records ...bankRecord) *bankMatrixEnv {
	var mutations []string
	for i, r := range records {
		mutations = append(mutations, fmt.Sprintf(`{"id": %d, "financial_account_id": 50, "date": %q, "amount": %q, "message": %q, "contra_account_name": %q}`,
			600+i, r.booksDay.Format(time.DateOnly), decimal(r.amountMinor), r.booksText, r.booksName))
	}
	srv := standInMoneybird(t, mutations...)
	t.Cleanup(srv.Close)
	now := records[0].bankDay.AddDate(0, 0, 5)
	shop := newImportShop(t, srv, now)
	repo := repositories.NewBankingRepo(shop.db)
	conns := repositories.NewBankConnectionRepo()
	feed := &matrixBankFeed{}
	keyBank := &matrixKeyBank{}
	for i, r := range records {
		feed.rows = append(feed.rows, bankfeed.Transaction{ExternalID: fmt.Sprintf("bank-%d", i), BookingDate: r.bankDay,
			AmountMinor: r.amountMinor, Currency: "EUR", CounterpartyName: r.bankName, Description: r.bankText})
		keyBank.rows = append(keyBank.rows, bankfeed.Transaction{ExternalID: fmt.Sprintf("rev-%d", i), BookingDate: r.bankDay,
			AmountMinor: r.amountMinor, Currency: "EUR", CounterpartyName: r.bankName, Description: r.bankText})
	}
	bank := bankingapp.NewService(shop.db, repo, shop.outbox).WithClock(func() time.Time { return now }).
		WithShop(repositories.NewTenantSettingsRepo(shop.db)).
		WithFeeds(bankingapp.Feeds{Consent: func(context.Context, bankingapp.EnableBankingApp) (bankfeed.ConsentLink, error) { return feed, nil },
			Keys: keyBank, Secret: "matrix-secret", RedirectURL: "https://shop.example.com/back"}, conns, conns, quietNotifier{}).
		WithSources(repo).WithBalances(repo)
	journal := repositories.NewJournalRepo(shop.db)
	ledgerRepo := repositories.NewLedgerRepo(shop.db)
	post := postingapp.NewService(postingapp.Deps{
		DB: shop.db, Poster: journalapp.NewPoster(journal, ledgerRepo, repositories.NewPeriodsRepo(shop.db), shop.outbox), Entries: journal,
		Index: repositories.NewPostingRepo(shop.db), Chart: ledgerRepo, Setups: repositories.NewLedgerSetupRepo(shop.db),
		Settings: repositories.NewTenantSettingsRepo(shop.db), Invoices: repositories.NewInvoiceRepo(shop.db),
		Documents: repositories.NewIncomingDocumentRepo(shop.db), Bank: repo, Matches: repo, Outbox: shop.outbox,
	})
	admin := tenant.WithRole(shop.ctx, tenant.RoleCustomerAdmin)
	a, err := bank.CreateAccount(admin, banking.AccountInput{Name: "Business", Kind: banking.KindBank, IBAN: matrixIBAN, Currency: "EUR", Active: true})
	require.NoError(t, err)
	amount, name, desc := 1, 2, 3
	require.NoError(t, bank.SaveMapping(admin, a.ID, bankfile.CSVMapping{Delimiter: ',', DateFormat: "yyyy-mm-dd", SkipRows: 1, Date: 0,
		Amount: &amount, Counterparty: &name, Description: &desc}))
	_, err = bank.UpdateConnectionSettings(admin, true, "0b1f6c1e-2f0a-4c55-9a7e-3d1c2b4a5e6f", 14)
	require.NoError(t, err)
	_, err = bank.SetEnableBankingKey(admin, rsaKeyPEM(t))
	require.NoError(t, err)
	return &bankMatrixEnv{t: t, shop: shop, bank: bank, feed: feed, keyBank: keyBank, post: post, accountID: a.ID, records: records}
}

func decimal(minor int64) string {
	sign := ""
	if minor < 0 {
		sign, minor = "-", -minor
	}
	return fmt.Sprintf("%s%d.%02d", sign, minor/100, minor%100)
}

func (e *bankMatrixEnv) admin() context.Context {
	return tenant.WithRole(e.shop.ctx, tenant.RoleCustomerAdmin)
}

// deliver lets one source bring the records in.
func (e *bankMatrixEnv) deliver(source string) {
	t := e.t
	switch source {
	case "bookkeeping import":
		_, err := e.shop.svc.Start(e.shop.ctx, "good-token", "100")
		require.NoError(t, err)
		require.NoError(t, e.shop.svc.RunDue(context.Background()))
		st, err := e.shop.svc.Status(e.shop.ctx)
		require.NoError(t, err)
		require.Equal(t, mbimport.Done, st.Job.State, st.Job.LastError)
	case "statement file":
		var b strings.Builder
		b.WriteString("Date,Amount,Name,Description\n")
		for _, r := range e.records {
			fmt.Fprintf(&b, "%s,%s,%s,%s\n", r.bankDay.Format(time.DateOnly), decimal(r.amountMinor), r.bankName, r.bankText)
		}
		_, err := e.bank.Import(e.admin(), bankingapp.Upload{Name: "statement.csv", Data: []byte(b.String())}, e.accountID)
		require.NoError(t, err)
	case "CAMT.053 file":
		var b strings.Builder
		b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<Document xmlns="urn:iso:std:iso:20022:tech:xsd:camt.053.001.02"><BkToCstmrStmt><GrpHdr><MsgId>M-1</MsgId></GrpHdr><Stmt><Id>S-1</Id>
<Acct><Id><IBAN>` + matrixIBAN + `</IBAN></Id><Ccy>EUR</Ccy></Acct>`)
		for i, r := range e.records {
			cd, amount, party := "CRDT", r.amountMinor, "Dbtr"
			if amount < 0 {
				cd, amount, party = "DBIT", -amount, "Cdtr"
			}
			fmt.Fprintf(&b, `<Ntry><Amt Ccy="EUR">%s</Amt><CdtDbtInd>%s</CdtDbtInd><Sts>BOOK</Sts><BookgDt><Dt>%s</Dt></BookgDt>
<AcctSvcrRef>CAMT-REF-%d</AcctSvcrRef><NtryDtls><TxDtls><RltdPties><%s><Nm>%s</Nm></%s></RltdPties>
<RmtInf><Ustrd>%s</Ustrd></RmtInf></TxDtls></NtryDtls></Ntry>`, decimal(amount), cd, r.bankDay.Format(time.DateOnly), i, party, r.bankName, party, r.bankText)
		}
		b.WriteString(`</Stmt></BkToCstmrStmt></Document>`)
		_, err := e.bank.Import(e.admin(), bankingapp.Upload{Name: "statement.xml", Data: []byte(b.String())}, e.accountID)
		require.NoError(t, err)
	case "MT940 file":
		var b strings.Builder
		b.WriteString("{1:F01EXAMPLEXXXXX0000000000}{2:I940EXAMPLEXXXXXN}{4:\n:20:STMT-1\n:25:" + matrixIBAN + "\n:28C:00001\n:60F:C260101EUR0,00\n")
		for i, r := range e.records {
			cd, amount := "C", r.amountMinor
			if amount < 0 {
				cd, amount = "D", -amount
			}
			fmt.Fprintf(&b, ":61:%s%s%s%sNTRFNONREF//MT-REF-%d\n:86:/NAME/%s/REMI/%s\n", r.bankDay.Format("060102"), r.bankDay.Format("0102"), cd,
				strings.Replace(decimal(amount), ".", ",", 1), i, r.bankName, r.bankText)
		}
		b.WriteString(":62F:C260301EUR0,00\n-}")
		_, err := e.bank.Import(e.admin(), bankingapp.Upload{Name: "statement.sta", Data: []byte(b.String())}, e.accountID)
		require.NoError(t, err)
	case "live connection":
		e.disconnect(&e.keyConn)
		if e.conn == "" {
			_, err := e.bank.StartConsent(e.admin(), "NL", "Example Bank", "")
			require.NoError(t, err)
			c, err := e.bank.CompleteConsent(e.admin(), e.feed.state, "code-1")
			require.NoError(t, err)
			_, err = e.bank.ChooseAccounts(e.admin(), c.ID, []string{"ext-main"}, false)
			require.NoError(t, err)
			e.conn = c.ID
		}
		_, err := e.bank.SyncNow(e.admin(), e.conn)
		require.NoError(t, err)
	case "Revolut connection":
		// An account is read through one connection at a time: switching
		// provider removes the other connection first.
		e.disconnect(&e.conn)
		if e.keyConn == "" {
			c, err := e.bank.ConnectKey(e.admin(), "revolut-api-key")
			require.NoError(t, err)
			_, err = e.bank.ChooseAccounts(e.admin(), c.ID, []string{"rev-main"}, false)
			require.NoError(t, err)
			e.keyConn = c.ID
		}
		_, err := e.bank.SyncNow(e.admin(), e.keyConn)
		require.NoError(t, err)
	default:
		t.Fatalf("no source %q", source)
	}
}

// disconnect removes the connection *id names, if any.
func (e *bankMatrixEnv) disconnect(id *string) {
	if *id != "" {
		require.NoError(e.t, e.bank.Disconnect(e.admin(), *id))
		*id = ""
	}
}

// keyed says the row carries the source's link or key.
func (e *bankMatrixEnv) keyed(source, rowID string) bool {
	switch source {
	case "bookkeeping import":
		return e.shop.count(`SELECT count(*) FROM moneybird_import_links WHERE kind = 'financial_mutation' AND target_id = ?`, rowID) > 0
	case "statement file", "CAMT.053 file", "MT940 file":
		format := map[string]string{"statement file": "csv", "CAMT.053 file": "camt", "MT940 file": "mt940"}[source]
		return e.shop.count(`SELECT count(*) FROM bank_transactions t JOIN bank_imports i ON i.id = t.import_id
				WHERE t.id = ? AND t.source = 'file' AND i.format = ?`, rowID, format)+
			e.shop.count(`SELECT count(*) FROM bank_transaction_sources s JOIN bank_imports i ON i.id = s.import_id
				WHERE s.transaction_id = ? AND s.source = 'file' AND i.format = ?`, rowID, format) > 0
	case "live connection", "Revolut connection":
		provider := map[string]string{"live connection": "enablebanking", "Revolut connection": "revolut"}[source]
		return e.shop.count(`SELECT count(*) FROM bank_transactions t JOIN bank_imports i ON i.id = t.import_id
				WHERE t.id = ? AND t.source = 'api' AND i.provider = ?`, rowID, provider)+
			e.shop.count(`SELECT count(*) FROM bank_transaction_sources s JOIN bank_imports i ON i.id = s.import_id
				WHERE s.transaction_id = ? AND s.source = 'api' AND i.provider = ?`, rowID, provider) > 0
	}
	return false
}

func (e *bankMatrixEnv) rows() []string {
	var ids []string
	require.NoError(e.t, tenant.WithTenant(e.shop.ctx, e.shop.db, func(ctx context.Context) error {
		return tx(ctx).Raw(`SELECT id::text FROM bank_transactions WHERE account_id = ? ORDER BY id`, e.accountID).Scan(&ids).Error
	}))
	return ids
}

// booked is what the account's ledger account holds once the journal
// caught up.
func (e *bankMatrixEnv) booked() int64 {
	_, err := e.post.SyncAll(e.shop.ctx, false)
	require.NoError(e.t, err)
	ledgerID := e.shop.value(`SELECT ledger_account_id::text FROM financial_accounts WHERE id = ?`, e.accountID)
	return ledgerBalance(e.t, e.shop.ctx, e.shop.db, ledgerID)
}

var bankSources = []string{"bookkeeping import", "statement file", "CAMT.053 file", "MT940 file", "live connection"}

func oneBankRecord() bankRecord {
	return bankRecord{booksDay: time.Date(2026, 2, 10, 0, 0, 0, 0, time.UTC), bankDay: time.Date(2026, 2, 11, 0, 0, 0, 0, time.UTC),
		amountMinor: 1000, booksName: "Example Shop B.V.", booksText: "Invoice 2026-0001",
		bankName: "EXAMPLE SHOP BV", bankText: "invoice 2026-0001"}
}

func TestDedupeMatrix_BankTransactions(t *testing.T) {
	t.Parallel()
	for _, a := range bankSources {
		for _, b := range bankSources {
			t.Run(a+" then "+b, func(t *testing.T) {
				t.Parallel()
				e := newBankMatrixEnv(t, oneBankRecord())
				e.deliver(a)
				e.deliver(b)
				rows := e.rows()
				require.Len(t, rows, 1, "one row for the one transaction")
				assert.True(t, e.keyed(a, rows[0]), "%s's key is on the row", a)
				assert.True(t, e.keyed(b, rows[0]), "%s's key is on the row", b)
				assert.Equal(t, int64(1000), e.booked(), "the journal counts it once")
			})
		}
	}
	// Two genuine transactions alike in all but their bank id: both stay,
	// whichever source brings them first.
	bakery := bankRecord{booksDay: time.Date(2026, 2, 12, 0, 0, 0, 0, time.UTC), bankDay: time.Date(2026, 2, 12, 0, 0, 0, 0, time.UTC),
		amountMinor: -450, booksName: "Bakery", bankName: "Bakery"}
	for _, a := range bankSources {
		for _, b := range bankSources {
			t.Run("two equal rows: "+a+" then "+b, func(t *testing.T) {
				t.Parallel()
				e := newBankMatrixEnv(t, bakery, bakery)
				e.deliver(a)
				e.deliver(b)
				rows := e.rows()
				require.Len(t, rows, 2, "two genuine rows stay two")
				for _, s := range []string{a, b} {
					for _, r := range rows {
						assert.True(t, e.keyed(s, r), "%s's key is on each row", s)
					}
				}
				assert.Equal(t, int64(-900), e.booked())
			})
		}
	}
}

// Switching an account's live connection from one API provider to another
// (#119): the new provider's rows adopt the old one's, one row each with
// both keys, and two genuine equal transactions stay two.
func TestDedupeMatrix_BankProviderSwitch(t *testing.T) {
	t.Parallel()
	bakery := bankRecord{booksDay: time.Date(2026, 2, 12, 0, 0, 0, 0, time.UTC), bankDay: time.Date(2026, 2, 12, 0, 0, 0, 0, time.UTC),
		amountMinor: -450, booksName: "Bakery", bankName: "Bakery"}
	for _, order := range [][2]string{{"Revolut connection", "live connection"}, {"live connection", "Revolut connection"}} {
		a, b := order[0], order[1]
		t.Run(a+" then "+b, func(t *testing.T) {
			t.Parallel()
			e := newBankMatrixEnv(t, oneBankRecord())
			e.deliver(a)
			e.deliver(b)
			rows := e.rows()
			require.Len(t, rows, 1, "one row for the one transaction")
			assert.True(t, e.keyed(a, rows[0]), "%s's key is on the row", a)
			assert.True(t, e.keyed(b, rows[0]), "%s's key is on the row", b)
			assert.Equal(t, 1, e.shop.count(`SELECT count(*) FROM bank_transaction_sources WHERE transaction_id = ?`, rows[0]),
				"the second provider's key is kept with the row")
			assert.Equal(t, int64(1000), e.booked(), "the journal counts it once")

			// Reading again with the second provider adds nothing.
			e.deliver(b)
			assert.Len(t, e.rows(), 1)
		})
		t.Run("two equal rows: "+a+" then "+b, func(t *testing.T) {
			t.Parallel()
			e := newBankMatrixEnv(t, bakery, bakery)
			e.deliver(a)
			e.deliver(b)
			rows := e.rows()
			require.Len(t, rows, 2, "two genuine rows stay two")
			for _, s := range []string{a, b} {
				for _, r := range rows {
					assert.True(t, e.keyed(s, r), "%s's key is on each row", s)
				}
			}
			assert.Equal(t, int64(-900), e.booked())
		})
	}
	// The same provider read again through a new connection is one feed:
	// its own keys skip what it brought before.
	t.Run("Revolut connection, reconnected", func(t *testing.T) {
		t.Parallel()
		e := newBankMatrixEnv(t, bakery, bakery)
		e.deliver("Revolut connection")
		e.disconnect(&e.keyConn)
		e.deliver("Revolut connection")
		assert.Len(t, e.rows(), 2)
		assert.Equal(t, int64(-900), e.booked())
	})
}

// Rows two providers stored twice before readings named their provider
// (#119) are offered on the duplicates page, as two file formats' are;
// two rows of one provider are not.
func TestBankDuplicates_acrossProvidersAndFormats(t *testing.T) {
	t.Parallel()
	r := oneBankRecord()
	env := func() (*bankMatrixEnv, func(string, banking.FeedProvider, string), func() int) {
		e := newBankMatrixEnv(t, r)
		repo := repositories.NewBankingRepo(e.shop.db)
		store := func(format string, provider banking.FeedProvider, key string) {
			now := time.Now().UTC()
			row := banking.Transaction{TenantID: e.shop.tid, AccountID: e.accountID, BookingDate: r.bankDay, AmountMinor: r.amountMinor,
				CounterpartyName: r.bankName, Description: r.bankText, Source: banking.SourceAPI, DedupeKey: key, CreatedAt: now, UpdatedAt: now}
			if format != bankingapp.FormatAPI {
				row.Source = banking.SourceFile
			}
			require.NoError(t, tenant.WithTenant(e.shop.ctx, e.shop.db, func(ctx context.Context) error {
				_, err := repo.AddImported(ctx, &banking.Import{TenantID: e.shop.tid, AccountID: e.accountID, Format: format, Provider: provider,
					CreatedAt: now}, []banking.Transaction{row}, nil)
				return err
			}))
		}
		pairs := func() int {
			got, err := e.bank.Duplicates(e.admin(), e.accountID)
			require.NoError(t, err)
			return len(got)
		}
		return e, store, pairs
	}

	_, store, pairs := env()
	store(bankingapp.FormatAPI, banking.FeedRevolut, "rev-1")
	store(bankingapp.FormatAPI, banking.FeedRevolut, "rev-2")
	assert.Equal(t, 0, pairs(), "one provider's two rows are its own repeats")
	store(bankingapp.FormatAPI, banking.FeedEnableBanking, "eb-1")
	assert.Equal(t, 1, pairs(), "another provider's row is offered against one of them")

	_, store, pairs = env()
	store("csv", "", "csv-1")
	assert.Equal(t, 0, pairs())
	store("camt", "", "camt-1")
	assert.Equal(t, 1, pairs(), "a CAMT row is offered against a CSV row")
}
