package banking_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bankingapp "github.com/adirkuhn/commerceos/application/banking"
	"github.com/adirkuhn/commerceos/domain/bankfeed"
	"github.com/adirkuhn/commerceos/domain/bankfile"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/events"
)

// bookkeepingRows puts rows on the account as a bookkeeping import does:
// typed in, no key, no bank reference.
func bookkeepingRows(fd feedDeps, accountID string, rows ...banking.Transaction) []string {
	var ids []string
	for _, t := range rows {
		t.ID, t.AccountID, t.TenantID, t.Source = fd.repo.next("tx"), accountID, tenantID, banking.SourceManual
		t.CreatedAt = now.AddDate(0, -1, 0)
		fd.repo.txs[t.ID] = t
		ids = append(ids, t.ID)
	}
	return ids
}

func linkedMain(t *testing.T, fd feedDeps) banking.Account {
	t.Helper()
	a, err := fd.repo.AccountByIBAN(context.Background(), "NL91ABNA0417164300")
	require.NoError(t, err)
	require.NotNil(t, a)
	return *a
}

func countEvents(fd feedDeps, subject string) int {
	n := 0
	for _, e := range fd.outbox.Events {
		if e.Subject == subject {
			n++
		}
	}
	return n
}

func TestSync_AdoptsRowsABookkeepingImportBroughtIn(t *testing.T) {
	svc, fd := setupFeeds(t, true)
	c := connect(t, svc, fd)
	acc := linkedMain(t, fd)
	day := func(d int) time.Time { return time.Date(2026, 11, d, 0, 0, 0, 0, time.UTC) }
	old := bookkeepingRows(fd, acc.ID,
		banking.Transaction{BookingDate: day(20), AmountMinor: 12500, Description: "Payment from Acme Payments"},
		banking.Transaction{BookingDate: day(21), AmountMinor: -4000, CounterpartyName: "Hosting Co", Description: "invoice 77"},
	)
	fd.bank.txs["ext-main"] = []bankfeed.Transaction{
		{ExternalID: "b1", BookingDate: day(21), AmountMinor: 12500, Currency: "EUR", Description: "ACME Payment from Acme Pay"},
		{ExternalID: "b2", BookingDate: day(21), AmountMinor: -4000, Currency: "EUR", CounterpartyName: "HOSTING CO", Description: "inv 77"},
		{ExternalID: "b3", BookingDate: day(23), AmountMinor: 999, Currency: "EUR", Description: "new after the import"},
	}

	res, err := svc.SyncNow(adminCtx(), c.ID)
	require.NoError(t, err)
	assert.Equal(t, 1, res.Added, "only the row the import did not have is added")
	assert.Equal(t, 2, res.Adopted)
	assert.Len(t, fd.repo.txs, 3)
	for _, id := range old {
		assert.Contains(t, []string{"b1", "b2"}, fd.repo.txs[id].BankReference, "the stored row takes the bank's reference")
	}
	assert.Equal(t, 2, countEvents(fd, events.BankTransactionAdopted.Subject))

	again, err := svc.SyncNow(adminCtx(), c.ID)
	require.NoError(t, err)
	assert.Equal(t, 0, again.Added)
	assert.Equal(t, 0, again.Adopted)
	assert.Equal(t, 3, again.Skipped, "the adopted rows are known by the bank's key now")
	assert.Len(t, fd.repo.txs, 3)

	sum, err := svc.GetAccount(adminCtx(), acc.ID)
	require.NoError(t, err)
	assert.Equal(t, int64(12500-4000+999), sum.BalanceMinor)
}

func TestSync_TwoEqualBankRowsAreBothKeptAgainstOneStoredRow(t *testing.T) {
	svc, fd := setupFeeds(t, true)
	c := connect(t, svc, fd)
	acc := linkedMain(t, fd)
	day := time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC)
	bookkeepingRows(fd, acc.ID, banking.Transaction{BookingDate: day, AmountMinor: 450, CounterpartyName: "Bakery"})
	fd.bank.txs["ext-main"] = []bankfeed.Transaction{
		{ExternalID: "x1", BookingDate: day, AmountMinor: 450, Currency: "EUR", CounterpartyName: "Bakery"},
		{ExternalID: "x2", BookingDate: day, AmountMinor: 450, Currency: "EUR", CounterpartyName: "Bakery"},
	}
	res, err := svc.SyncNow(adminCtx(), c.ID)
	require.NoError(t, err)
	assert.Equal(t, 1, res.Adopted)
	assert.Equal(t, 1, res.Added)
	assert.Len(t, fd.repo.txs, 2)
}

func TestImport_FileAdoptsAHandTypedRow(t *testing.T) {
	svc, d := setup(t)
	a, err := svc.CreateAccount(shopCtx(), banking.AccountInput{Name: "Main", Kind: banking.KindBank, IBAN: "NL91ABNA0417164300", Currency: "EUR", Active: true})
	require.NoError(t, err)
	_, err = svc.CreateTransaction(shopCtx(), a.ID, banking.TransactionInput{BookingDate: time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC),
		AmountMinor: -1500, CounterpartyName: "Office supplies", Description: "paper"})
	require.NoError(t, err)
	csv := "Date,Amount,Name,Description\n2026-12-01,-15.00,OFFICE SUPPLIES BV,paper order\n2026-12-01,20.00,Someone,refund\n"
	require.NoError(t, svc.SaveMapping(shopCtx(), a.ID, csvMapping()))
	imps, err := svc.Import(shopCtx(), bankingapp.Upload{Name: "s.csv", Data: []byte(csv)}, a.ID)
	require.NoError(t, err)
	require.Len(t, imps, 1)
	assert.Equal(t, 1, imps[0].Added)
	assert.Equal(t, 1, imps[0].Adopted)
	assert.Len(t, d.repo.txs, 2)
}

func TestChooseAccounts_StartAfterExisting(t *testing.T) {
	svc, fd := setupFeeds(t, true)
	made, err := svc.CreateAccount(shopCtx(), banking.AccountInput{Name: "Main", Kind: banking.KindBank, IBAN: "NL91ABNA0417164300", Currency: "EUR", Active: true})
	require.NoError(t, err)
	last := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
	bookkeepingRows(fd, made.ID, banking.Transaction{BookingDate: last.AddDate(0, -6, 0), AmountMinor: 100},
		banking.Transaction{BookingDate: last, AmountMinor: 200})

	_, err = svc.StartConsent(adminCtx(), "nl", "Example Bank", "")
	require.NoError(t, err)
	_, err = svc.CompleteConsent(adminCtx(), fd.bank.state, "code-1")
	require.NoError(t, err)
	list, err := svc.ListConnections(adminCtx())
	require.NoError(t, err)
	require.Len(t, list, 1)
	var offer banking.OfferedAccount
	for _, o := range list[0].Offers {
		if o.ExternalID == "ext-main" {
			offer = o
		}
	}
	require.NotNil(t, offer.Existing, "the offer says the account already holds transactions")
	assert.Equal(t, 2, offer.Existing.Span.Count)
	require.NotNil(t, offer.Existing.Overlap)
	assert.Equal(t, banking.FirstSyncFrom(now), offer.Existing.Overlap.From)
	assert.Equal(t, last, offer.Existing.Overlap.To)
	assert.Equal(t, last.AddDate(0, 0, 1), offer.Existing.StartAfter)

	c, err := svc.ChooseAccounts(adminCtx(), list[0].ID, []string{"ext-main"}, true)
	require.NoError(t, err)
	require.Len(t, c.Accounts, 1)
	require.NotNil(t, c.Accounts[0].StartFrom)
	_, err = svc.SyncNow(adminCtx(), c.ID)
	require.NoError(t, err)
	assert.Equal(t, last.AddDate(0, 0, 1), fd.bank.since["ext-main"])
}

func TestDuplicatesAndMerge(t *testing.T) {
	svc, fd := setupFeeds(t, true)
	made, err := svc.CreateAccount(shopCtx(), banking.AccountInput{Name: "Main", Kind: banking.KindBank, Currency: "EUR", Active: true})
	require.NoError(t, err)
	day := time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC)
	ids := bookkeepingRows(fd, made.ID, banking.Transaction{BookingDate: day, AmountMinor: 700, Description: "order 5 shop", LinkedMinor: 700})
	api := banking.Transaction{ID: "tx-api", TenantID: tenantID, AccountID: made.ID, Source: banking.SourceAPI, DedupeKey: "k-api",
		BookingDate: day.AddDate(0, 0, 1), AmountMinor: 700, Description: "SHOP order 5", CreatedAt: now}
	fd.repo.txs[api.ID] = api

	pairs, err := svc.Duplicates(shopCtx(), made.ID)
	require.NoError(t, err)
	require.Len(t, pairs, 1)
	assert.Equal(t, ids[0], pairs[0].Keep.ID, "the matched row is kept")
	assert.Equal(t, "tx-api", pairs[0].Drop.ID)

	kept, err := svc.Merge(shopCtx(), pairs[0].Keep.ID, pairs[0].Drop.ID)
	require.NoError(t, err)
	assert.Equal(t, ids[0], kept.ID)
	assert.Len(t, fd.repo.txs, 1)
	assert.Equal(t, memSource{tx: ids[0], source: banking.SourceAPI}, fd.repo.sources[made.ID+"k-api"], "the bank's key moves onto the row kept")
	assert.Equal(t, 1, countEvents(fd, events.BankTransactionMerged.Subject))
	assert.Equal(t, 1, countEvents(fd, events.BankTransactionDeleted.Subject), "the removed row's journal entry is reversed through its event")

	_, err = svc.Merge(shopCtx(), ids[0], ids[0])
	assert.ErrorIs(t, err, banking.ErrMergeSame)
	_, err = svc.Merge(shopCtx(), ids[0], "missing")
	assert.ErrorIs(t, err, banking.ErrTransactionNotFound)
}

func TestMerge_RefusesBothMatched(t *testing.T) {
	svc, fd := setupFeeds(t, true)
	made, err := svc.CreateAccount(shopCtx(), banking.AccountInput{Name: "Main", Kind: banking.KindBank, Currency: "EUR", Active: true})
	require.NoError(t, err)
	day := time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC)
	ids := bookkeepingRows(fd, made.ID, banking.Transaction{BookingDate: day, AmountMinor: 700, LinkedMinor: 700})
	api := banking.Transaction{ID: "tx-api", TenantID: tenantID, AccountID: made.ID, Source: banking.SourceAPI, DedupeKey: "k",
		BookingDate: day, AmountMinor: 700, LinkedMinor: 300}
	fd.repo.txs[api.ID] = api
	_, err = svc.Merge(shopCtx(), ids[0], api.ID)
	assert.ErrorIs(t, err, banking.ErrMergeBothMatched)
	assert.Len(t, fd.repo.txs, 2)
}

// balanceBank is a bank that also reports balances.
type balanceBank struct {
	*fakeBank
	balance bankfeed.Balance
	// none: the bank gives no booked balance, only balance.Types.
	none *bool
}

func (b balanceBank) Balance(context.Context, string) (bankfeed.Balance, bool, error) {
	if b.none != nil && *b.none {
		return bankfeed.Balance{Types: b.balance.Types}, false, nil
	}
	return b.balance, true, nil
}

// #328: a bank that gives no booked balance is said so, with the types it
// gave; once it gives one, the check is back and the types are gone.
func TestSync_ABankWithoutABookedBalanceIsSaidSo(t *testing.T) {
	svc, fd := setupFeeds(t, true)
	none := true
	bank := balanceBank{fakeBank: fd.bank, none: &none,
		balance: bankfeed.Balance{AmountMinor: 2000, Currency: "EUR", On: now, Types: []string{"ITAV", "XPCD"}}}
	svc.WithFeeds(bankingapp.Feeds{
		Consent: func(context.Context, bankingapp.EnableBankingApp) (bankfeed.ConsentLink, error) { return bank, nil },
		Secret:  secret, RedirectURL: "https://shop.example.com/cb",
	}, fd.conns, fd.settings, fd.notifier)
	c := connect(t, svc, fd)
	acc := linkedMain(t, fd)

	_, err := svc.SyncNow(adminCtx(), c.ID)
	require.NoError(t, err)
	chk, err := svc.BalanceCheck(shopCtx(), acc.ID)
	require.NoError(t, err)
	assert.Nil(t, chk, "nothing to compare")
	types, err := svc.UnusableBalanceTypes(shopCtx(), acc.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{"ITAV", "XPCD"}, types)

	none = false
	_, err = svc.SyncNow(adminCtx(), c.ID)
	require.NoError(t, err)
	chk, err = svc.BalanceCheck(shopCtx(), acc.ID)
	require.NoError(t, err)
	require.NotNil(t, chk)
	types, err = svc.UnusableBalanceTypes(shopCtx(), acc.ID)
	require.NoError(t, err)
	assert.Empty(t, types)
}

func TestSync_KeepsTheReportedBalanceForTheCheck(t *testing.T) {
	svc, fd := setupFeeds(t, true)
	bank := balanceBank{fakeBank: fd.bank, balance: bankfeed.Balance{AmountMinor: 2000, Currency: "EUR", On: now}}
	svc.WithFeeds(bankingapp.Feeds{
		Consent: func(context.Context, bankingapp.EnableBankingApp) (bankfeed.ConsentLink, error) { return bank, nil },
		Secret:  secret, RedirectURL: "https://shop.example.com/cb",
	}, fd.conns, fd.settings, fd.notifier)
	c := connect(t, svc, fd)
	acc := linkedMain(t, fd)

	none, err := svc.BalanceCheck(shopCtx(), acc.ID)
	require.NoError(t, err)
	assert.Nil(t, none, "no check before the bank reported a balance")

	_, err = svc.SyncNow(adminCtx(), c.ID)
	require.NoError(t, err)
	chk, err := svc.BalanceCheck(shopCtx(), acc.ID)
	require.NoError(t, err)
	require.NotNil(t, chk)
	assert.Equal(t, int64(2000), chk.Reported.AmountMinor)
	assert.Equal(t, int64(2500), chk.OwnMinor, "the one transaction read")
	assert.Equal(t, int64(500), chk.Difference)
}

func csvMapping() bankfile.CSVMapping {
	amount, name, desc := 1, 2, 3
	return bankfile.CSVMapping{Delimiter: ',', DateFormat: "yyyy-mm-dd", SkipRows: 1, Date: 0, Amount: &amount, Counterparty: &name, Description: &desc}
}

// A bookkeeping import run after the bank was read finds the rows the
// bank brought (one to one: of two equal rows each finds one), and
// adopting one adds nothing.
func TestFindExisting_BookkeepingImportAfterTheBank(t *testing.T) {
	svc, fd := setupFeeds(t, true)
	c := connect(t, svc, fd)
	acc := linkedMain(t, fd)
	day := func(d int) time.Time { return time.Date(2026, 11, d, 0, 0, 0, 0, time.UTC) }
	fd.bank.txs["ext-main"] = []bankfeed.Transaction{
		{ExternalID: "b1", BookingDate: day(21), AmountMinor: 12500, Currency: "EUR", Description: "ACME Payment from Acme Pay"},
		{ExternalID: "b2", BookingDate: day(22), AmountMinor: 450, Currency: "EUR", CounterpartyName: "Bakery"},
		{ExternalID: "b3", BookingDate: day(22), AmountMinor: 450, Currency: "EUR", CounterpartyName: "Bakery"},
	}
	_, err := svc.SyncNow(adminCtx(), c.ID)
	require.NoError(t, err)
	require.Len(t, fd.repo.txs, 3)

	in := []banking.Transaction{
		{AccountID: acc.ID, Source: banking.SourceManual, BookingDate: day(20), AmountMinor: 12500, Description: "Payment from Acme Payments"},
		{AccountID: acc.ID, Source: banking.SourceManual, BookingDate: day(22), AmountMinor: 450, CounterpartyName: "Bakery"},
		{AccountID: acc.ID, Source: banking.SourceManual, BookingDate: day(22), AmountMinor: 450, CounterpartyName: "Bakery"},
		{AccountID: acc.ID, Source: banking.SourceManual, BookingDate: day(28), AmountMinor: 450, CounterpartyName: "Bakery"},
	}
	matches, err := svc.FindExisting(adminCtx(), in)
	require.NoError(t, err)
	require.Len(t, matches, 3, "the row a week later is not the bank's")
	seen := map[string]bool{}
	for i, m := range matches {
		assert.Equal(t, i, m.Index)
		assert.False(t, seen[m.ID], "each bank row found once")
		seen[m.ID] = true
		assert.Equal(t, banking.SourceAPI, fd.repo.txs[m.ID].Source)
	}

	require.NoError(t, svc.Adopt(adminCtx(), matches[0].ID))
	assert.Len(t, fd.repo.txs, 3, "nothing added")
	assert.Equal(t, 1, countEvents(fd, events.BankTransactionAdopted.Subject))
}

func TestFindExisting_WithoutSourcesFindsNothing(t *testing.T) {
	svc, _ := setup(t)
	m, err := svc.FindExisting(shopCtx(), []banking.Transaction{{AmountMinor: 1}})
	require.NoError(t, err)
	assert.Empty(t, m)
}

// A CAMT statement of days a CSV export already brought adopts its rows;
// the same CSV again only skips them.
func TestImport_AnotherFormatAdoptsTheRowsOfAFile(t *testing.T) {
	svc, d := setup(t)
	a, err := svc.CreateAccount(shopCtx(), banking.AccountInput{Name: "Main", Kind: banking.KindBank, IBAN: "NL91ABNA0417164300", Currency: "EUR", Active: true})
	require.NoError(t, err)
	require.NoError(t, svc.SaveMapping(shopCtx(), a.ID, csvMapping()))
	csv := "Date,Amount,Name,Description\n2026-11-01,-4.50,Bakery,bread\n2026-11-01,-4.50,Bakery,bread\n"
	imps, err := svc.Import(shopCtx(), bankingapp.Upload{Name: "s.csv", Data: []byte(csv)}, a.ID)
	require.NoError(t, err)
	require.Equal(t, 2, imps[0].Added)

	camt := `<?xml version="1.0" encoding="UTF-8"?>
<Document xmlns="urn:iso:std:iso:20022:tech:xsd:camt.053.001.02"><BkToCstmrStmt><GrpHdr><MsgId>M</MsgId></GrpHdr><Stmt><Id>S</Id>
<Acct><Id><IBAN>NL91ABNA0417164300</IBAN></Id><Ccy>EUR</Ccy></Acct>
<Ntry><Amt Ccy="EUR">4.50</Amt><CdtDbtInd>DBIT</CdtDbtInd><Sts>BOOK</Sts><BookgDt><Dt>2026-11-01</Dt></BookgDt><AcctSvcrRef>R1</AcctSvcrRef>
<NtryDtls><TxDtls><RltdPties><Cdtr><Nm>BAKERY</Nm></Cdtr></RltdPties><RmtInf><Ustrd>bread</Ustrd></RmtInf></TxDtls></NtryDtls></Ntry>
<Ntry><Amt Ccy="EUR">4.50</Amt><CdtDbtInd>DBIT</CdtDbtInd><Sts>BOOK</Sts><BookgDt><Dt>2026-11-01</Dt></BookgDt><AcctSvcrRef>R2</AcctSvcrRef>
<NtryDtls><TxDtls><RltdPties><Cdtr><Nm>BAKERY</Nm></Cdtr></RltdPties><RmtInf><Ustrd>bread</Ustrd></RmtInf></TxDtls></NtryDtls></Ntry>
</Stmt></BkToCstmrStmt></Document>`
	imps, err = svc.Import(shopCtx(), bankingapp.Upload{Name: "s.xml", Data: []byte(camt)}, a.ID)
	require.NoError(t, err)
	assert.Equal(t, 0, imps[0].Added)
	assert.Equal(t, 2, imps[0].Adopted)
	assert.Len(t, d.repo.txs, 2)

	imps, err = svc.Import(shopCtx(), bankingapp.Upload{Name: "s.csv", Data: []byte(csv)}, a.ID)
	require.NoError(t, err)
	assert.Equal(t, 2, imps[0].Skipped)
	assert.Len(t, d.repo.txs, 2)
}
