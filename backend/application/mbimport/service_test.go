package mbimport_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	appmb "github.com/adirkuhn/commerceos/application/mbimport"
	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/mbimport"
	"github.com/adirkuhn/commerceos/domain/vat"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

const tenantID = "11111111-1111-1111-1111-111111111111"

func ownerCtx() context.Context {
	return tenant.WithRole(tenant.WithTenantID(context.Background(), tenantID), tenant.RoleCustomerOwner)
}

// anyTx answers any number of tenant transactions.
func anyTx(t *testing.T) *gorm.DB {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	mock.MatchExpectationsInOrder(false)
	for i := 0; i < 30000; i++ {
		mock.ExpectBegin()
		mock.ExpectExec(`SELECT set_config`).WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectCommit()
	}
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	require.NoError(t, err)
	return db
}

// --- fakes ---

type outbox struct {
	mu       sync.Mutex
	subjects []string
	payloads []string
}

func (o *outbox) Enqueue(_ context.Context, subject, _ string, payload []byte, _ time.Time) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.subjects = append(o.subjects, subject)
	o.payloads = append(o.payloads, string(payload))
	return nil
}

type sealer struct{}

func (sealer) Seal(p string) ([]byte, error) { return []byte("sealed:" + p), nil }
func (sealer) Open(b []byte) (string, error) { return strings.TrimPrefix(string(b), "sealed:"), nil }

type store struct {
	jobs         []*mbimport.Job
	links        map[string]string
	merged       map[string]bool
	problems     map[string]mbimport.Problem
	order        []string
	reviews      map[string]mbimport.Review
	rorder       []string
	claims       int
	refuseClaims bool
	token        *mbimport.SavedToken
}

func newStore() *store {
	return &store{links: map[string]string{}, merged: map[string]bool{}, problems: map[string]mbimport.Problem{},
		reviews: map[string]mbimport.Review{}}
}

func (s *store) AddReview(_ context.Context, admin string, r mbimport.Review) error {
	key := admin + "/" + r.Kind + "/" + string(r.SourceID)
	if _, ok := s.reviews[key]; !ok {
		s.reviews[key] = r
		s.rorder = append(s.rorder, key)
	}
	return nil
}
func (s *store) Review(_ context.Context, admin, kind string, source mbimport.ID) (*mbimport.Review, error) {
	r, ok := s.reviews[admin+"/"+kind+"/"+string(source)]
	if !ok {
		return nil, mbimport.ErrNotFound
	}
	return &r, nil
}
func (s *store) SaveReview(_ context.Context, admin string, r mbimport.Review) error {
	s.reviews[admin+"/"+r.Kind+"/"+string(r.SourceID)] = r
	return nil
}
func (s *store) PendingReviews(_ context.Context, admin string, limit int) ([]mbimport.Review, int, error) {
	var out []mbimport.Review
	for _, k := range s.rorder {
		if r := s.reviews[k]; strings.HasPrefix(k, admin+"/") && r.Pending() {
			out = append(out, r)
		}
	}
	n := len(out)
	if len(out) > limit {
		out = out[:limit]
	}
	return out, n, nil
}
func (s *store) Summary(_ context.Context, admin string) (mbimport.Summary, error) {
	var out mbimport.Summary
	for k := range s.links {
		if !strings.HasPrefix(k, admin+"/customer/") && !strings.HasPrefix(k, admin+"/supplier/") {
			continue
		}
		if s.merged[k] {
			out.Merged++
		} else {
			out.Created++
		}
	}
	_, out.ToReview, _ = s.PendingReviews(context.Background(), admin, 0)
	return out, nil
}

func (s *store) Latest(context.Context) (*mbimport.Job, error) {
	if len(s.jobs) == 0 {
		return nil, mbimport.ErrNotFound
	}
	j := *s.jobs[len(s.jobs)-1]
	j.Progress = append([]mbimport.StepProgress(nil), j.Progress...)
	return &j, nil
}
func (s *store) Create(_ context.Context, j *mbimport.Job) error {
	j.ID = fmt.Sprintf("job-%d", len(s.jobs)+1)
	c := *j
	s.jobs = append(s.jobs, &c)
	return nil
}
func (s *store) Save(ctx context.Context, j *mbimport.Job) error {
	if err := ctx.Err(); err != nil {
		return err // as a database would
	}
	for i, x := range s.jobs {
		if x.ID == j.ID {
			c := *j
			c.Progress = append([]mbimport.StepProgress(nil), j.Progress...)
			s.jobs[i] = &c
		}
	}
	return nil
}
func (s *store) Due(_ context.Context, now time.Time) ([]mbimport.Job, error) {
	var out []mbimport.Job
	for _, j := range s.jobs {
		if j.State == mbimport.Queued && !j.NextRunAt.After(now) {
			c := *j
			c.Progress = append([]mbimport.StepProgress(nil), j.Progress...)
			out = append(out, c)
		}
	}
	return out, nil
}
func (s *store) StoredToken(context.Context) (*mbimport.SavedToken, error) { return s.token, nil }
func (s *store) SaveToken(_ context.Context, t mbimport.SavedToken) error {
	s.token = &t
	return nil
}
func (s *store) DeleteToken(context.Context) error {
	s.token = nil
	return nil
}
func (s *store) Claim(_ context.Context, id string, now time.Time) (bool, error) {
	s.claims++
	if s.refuseClaims {
		return false, nil
	}
	for _, j := range s.jobs {
		if j.ID == id && ((j.State == mbimport.Queued && !j.NextRunAt.After(now)) ||
			(j.State == mbimport.Running && j.UpdatedAt.Before(now.Add(-mbimport.StaleAfter)))) {
			j.State, j.UpdatedAt = mbimport.Running, now
			return true, nil
		}
	}
	return false, nil
}
func (s *store) Target(_ context.Context, admin, kind string, source mbimport.ID) (string, bool, error) {
	id, ok := s.links[admin+"/"+kind+"/"+string(source)]
	return id, ok, nil
}
func (s *store) Links(_ context.Context, admin, kind string) ([]mbimport.Link, error) {
	var out []mbimport.Link
	prefix := admin + "/" + kind + "/"
	for k, v := range s.links {
		if strings.HasPrefix(k, prefix) {
			out = append(out, mbimport.Link{Kind: kind, SourceID: mbimport.ID(strings.TrimPrefix(k, prefix)), TargetID: v, Merged: s.merged[k]})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].SourceID < out[j].SourceID })
	return out, nil
}
func (s *store) SaveLink(_ context.Context, admin string, l mbimport.Link) error {
	s.links[admin+"/"+l.Kind+"/"+string(l.SourceID)] = l.TargetID
	s.merged[admin+"/"+l.Kind+"/"+string(l.SourceID)] = l.Merged
	return nil
}
func (s *store) AddProblem(_ context.Context, jobID string, p mbimport.Problem) error {
	key := jobID + "/" + p.Step + "/" + string(p.SourceID)
	if _, ok := s.problems[key]; !ok {
		s.order = append(s.order, key)
	}
	s.problems[key] = p
	return nil
}
func (s *store) Problems(_ context.Context, jobID string, limit int) ([]mbimport.Problem, int, error) {
	var notes, problems []mbimport.Problem
	for _, k := range s.order {
		if !strings.HasPrefix(k, jobID+"/") {
			continue
		}
		if p := s.problems[k]; p.Note {
			notes = append(notes, p)
		} else {
			problems = append(problems, p)
		}
	}
	n := len(problems)
	out := append(notes, problems...)
	if len(out) > limit {
		out = out[:limit]
	}
	return out, n, nil
}

// reader serves an administration from memory.
type reader struct {
	token    string
	admins   []mbimport.Administration
	lists    map[string][]string
	records  map[string][]string // synced kinds
	gets     map[string]string
	files    map[string]string
	fail     error
	onList   func() error
	requests int
	// calls counts requests by what they read: "get:<path>", "fetch:<kind>",
	// "download".
	calls       map[string]int
	downloadErr error
	// fetchErr fails FetchByIDs.
	fetchErr error
}

func (r *reader) count(key string) {
	r.requests++
	if r.calls == nil {
		r.calls = map[string]int{}
	}
	r.calls[key]++
}

func (r *reader) Administrations(context.Context) ([]mbimport.Administration, error) {
	if r.token != "good" {
		return nil, mbimport.ErrTokenRejected
	}
	return r.admins, nil
}
func raws(list []string) []json.RawMessage {
	var out []json.RawMessage
	for _, s := range list {
		out = append(out, json.RawMessage(s))
	}
	return out
}
func (r *reader) List(_ context.Context, _, path string) ([]json.RawMessage, error) {
	r.requests++
	if r.onList != nil {
		if err := r.onList(); err != nil {
			return nil, err
		}
	}
	if r.fail != nil {
		return nil, r.fail
	}
	return raws(r.lists[path]), nil
}
func (r *reader) Get(_ context.Context, _, path string) (json.RawMessage, error) {
	r.count("get:" + path)
	s, ok := r.gets[path]
	if !ok {
		return nil, mbimport.ErrNotInMoneybird
	}
	return json.RawMessage(s), nil
}
func (r *reader) SyncIDs(_ context.Context, _, kind string) ([]mbimport.Version, error) {
	r.requests++
	var out []mbimport.Version
	for _, s := range r.records[kind] {
		var v struct {
			ID mbimport.ID `json:"id"`
		}
		_ = json.Unmarshal([]byte(s), &v)
		out = append(out, mbimport.Version{ID: v.ID, Version: 1})
	}
	return out, nil
}

// SyncIDsIn lists the records of a kind dated in period ("YYYYMM..YYYYMM").
func (r *reader) SyncIDsIn(_ context.Context, _, kind, period string) ([]mbimport.Version, error) {
	r.count("syncin:" + kind + ":" + period)
	from, to, _ := strings.Cut(period, "..")
	var out []mbimport.Version
	for _, s := range r.records[kind] {
		var v struct {
			ID   mbimport.ID `json:"id"`
			Date string      `json:"date"`
		}
		_ = json.Unmarshal([]byte(s), &v)
		month := strings.ReplaceAll(v.Date, "-", "")
		if len(month) >= 6 && month[:6] >= from && month[:6] <= to {
			out = append(out, mbimport.Version{ID: v.ID, Version: 1})
		}
	}
	return out, nil
}
func (r *reader) FetchByIDs(_ context.Context, _, kind string, ids []mbimport.ID) ([]json.RawMessage, error) {
	r.count("fetch:" + kind)
	if r.fetchErr != nil {
		return nil, r.fetchErr
	}
	if len(ids) > 100 {
		return nil, fmt.Errorf("moneybird reads at most 100 records at a time, asked %d", len(ids))
	}
	want := map[mbimport.ID]bool{}
	for _, id := range ids {
		want[id] = true
	}
	var out []json.RawMessage
	for _, s := range r.records[kind] {
		var v struct {
			ID mbimport.ID `json:"id"`
		}
		_ = json.Unmarshal([]byte(s), &v)
		if want[v.ID] {
			out = append(out, json.RawMessage(s))
		}
	}
	return out, nil
}
func (r *reader) Download(_ context.Context, _, path string) ([]byte, string, error) {
	r.count("download")
	if r.downloadErr != nil {
		return nil, "", r.downloadErr
	}
	s, ok := r.files[path]
	if !ok {
		return nil, "", mbimport.ErrNotInMoneybird
	}
	return []byte(s), "application/pdf", nil
}

type source struct{ r *reader }

func (s source) Open(token string) appmb.Reader { s.r.token = token; return s.r }

// targets records what the shop was asked to take in.
type targets struct {
	// waiting are the payments recorded that wait for their bank
	// transaction, as "doc:date:amount"; matched what MatchRecorded and
	// MatchPart matched, as "tx>..."; booked the payments BookPurchasePaymentOn
	// booked; filled the categories FillPurchaseCategories gave.
	waiting   map[string]bool
	matched   []string
	booked    []string
	filled    map[string]map[int]string
	updated   map[string]appmb.Asset
	matchedTx map[string]bool
	rates     []string
	chartSet  bool
	chart     []ledger.Account
	codes     []vat.Code
	customers []mbimport.Known
	suppliers []mbimport.Known
	invoices  []appmb.SalesInvoice
	purchases []appmb.Purchase
	payments  []string
	accounts  []appmb.FinancialAccount
	txs       []appmb.Transaction
	assets    []appmb.Asset
	entries   []appmb.JournalEntry
	merges    []string
	refuse    map[string]error
	added     []vat.Code
	originals map[string]string
	// orders are the shop's orders by number; orderQueries the keys each
	// OrdersByKeys call asked for.
	orders       map[string]appmb.OrderMatch
	orderQueries [][]string
	// stored are documents already here, by reference, with what linking
	// one finds; lookups what ExistingPurchase was asked (admin/id/total),
	// linked the documents a purchase was linked to.
	stored  map[string]storedDoc
	lookups []string
	linked  []string
	// sales are invoices already here, by number; saleLookups what each
	// ExistingSales call was asked (admin/id/number/total), saleLinks the
	// invoices a sale was linked to.
	sales       map[string]appmb.ExistingSale
	saleLookups [][]string
	saleLinks   []string
	// bankRows are rows on the accounts from the bank, by the import's
	// transaction they are; txLookups what each ExistingTransactions call
	// was asked (id/account/date/amount), adopted the rows taken in so.
	bankRows  map[mbimport.ID]string
	txLookups [][]string
	adopted   []string
}

func (t *targets) ExistingTransactions(_ context.Context, in []appmb.TransactionCandidate) (map[mbimport.ID]string, error) {
	var asked []string
	out := map[mbimport.ID]string{}
	for _, c := range in {
		asked = append(asked, fmt.Sprintf("%s/%s/%s/%d", c.SourceID, c.AccountID, c.Date.Format(time.DateOnly), c.AmountMinor))
		if id, ok := t.bankRows[c.SourceID]; ok {
			out[c.SourceID] = id
		}
	}
	t.txLookups = append(t.txLookups, asked)
	return out, nil
}

func (t *targets) AdoptTransaction(_ context.Context, id string) error {
	t.adopted = append(t.adopted, id)
	return nil
}

func (t *targets) ExistingSales(_ context.Context, admin string, in []appmb.SaleCandidate) (map[mbimport.ID]appmb.ExistingSale, error) {
	var asked []string
	out := map[mbimport.ID]appmb.ExistingSale{}
	for _, c := range in {
		total := "?"
		if c.TotalMinor != nil {
			total = fmt.Sprint(*c.TotalMinor)
		}
		asked = append(asked, fmt.Sprintf("%s/%s/%s/%s", admin, c.SourceID, c.Number, total))
		if e, ok := t.sales[c.Number]; ok {
			out[c.SourceID] = e
		}
	}
	t.saleLookups = append(t.saleLookups, asked)
	return out, nil
}

func (t *targets) LinkSale(_ context.Context, id string) error {
	t.saleLinks = append(t.saleLinks, id)
	return nil
}

type storedDoc struct {
	id     string
	linked appmb.LinkedPurchase
}

func (t *targets) ExistingPurchase(_ context.Context, admin string, sourceID mbimport.ID, in appmb.Purchase) (string, error) {
	total := "?"
	if in.TotalMinor != nil {
		total = fmt.Sprint(*in.TotalMinor)
	}
	t.lookups = append(t.lookups, fmt.Sprintf("%s/%s/%s", admin, sourceID, total))
	return t.stored[in.Reference].id, nil
}
func (t *targets) LinkPurchase(_ context.Context, id string, in appmb.Purchase) (appmb.LinkedPurchase, error) {
	t.linked = append(t.linked, id)
	return t.stored[in.Reference].linked, nil
}

func (t *targets) OrdersByKeys(_ context.Context, keys []string) (map[string]appmb.OrderMatch, error) {
	t.orderQueries = append(t.orderQueries, keys)
	out := map[string]appmb.OrderMatch{}
	for _, k := range keys {
		if m, ok := t.orders[k]; ok {
			out[k] = m
		}
	}
	return out, nil
}

func (t *targets) AddVATCode(_ context.Context, c vat.Code) (string, error) {
	c.ID = fmt.Sprintf("vat-added-%d", len(t.added)+1)
	t.added = append(t.added, c)
	t.codes = append(t.codes, c)
	return c.ID, nil
}
func (t *targets) SetUpChart(context.Context) (bool, error) {
	if t.chartSet {
		return false, nil
	}
	t.chartSet = true
	t.chart = append(t.chart, ledger.Account{ID: "role-debtors", Code: "1300", Name: "Debtors", Type: ledger.CurrentAssets, Role: ledger.RoleDebtors, Taxonomy: "BVorDebHad"})
	return true, nil
}
func (t *targets) AttachInvoiceOriginal(_ context.Context, id string, pdf []byte) error {
	if t.originals == nil {
		t.originals = map[string]string{}
	}
	t.originals[id] = string(pdf)
	return nil
}

func (t *targets) MergeCustomer(_ context.Context, id string, p mbimport.Party) error {
	t.merges = append(t.merges, "customer:"+id+":"+p.Name())
	return nil
}
func (t *targets) MergeSupplier(_ context.Context, id string, p mbimport.Party) error {
	t.merges = append(t.merges, "supplier:"+id+":"+p.Name())
	return nil
}

func (t *targets) Chart(context.Context) ([]ledger.Account, bool, error) {
	return t.chart, t.chartSet, nil
}
func (t *targets) AddAccount(_ context.Context, a ledger.Account) (string, error) {
	a.ID = "acc-" + a.Code
	t.chart = append(t.chart, a)
	return a.ID, nil
}
func (t *targets) VATCodes(context.Context) ([]vat.Code, string, error) { return t.codes, "NL", nil }
func (t *targets) Customers(context.Context) ([]mbimport.Known, error)  { return t.customers, nil }
func (t *targets) CreateCustomer(_ context.Context, p mbimport.Party) (string, error) {
	id := fmt.Sprintf("cust-%d", len(t.customers)+1)
	t.customers = append(t.customers, mbimport.Known{ID: id, Name: p.Name(), Email: p.Email, Phone: p.Phone, VATNumber: p.VATNumber, KVKNumber: p.KVKNumber})
	return id, nil
}
func (t *targets) Suppliers(context.Context) ([]mbimport.Known, error) { return t.suppliers, nil }
func (t *targets) CreateSupplier(_ context.Context, p mbimport.Party) (string, error) {
	id := fmt.Sprintf("sup-%d", len(t.suppliers)+1)
	t.suppliers = append(t.suppliers, mbimport.Known{ID: id, Name: p.Name(), Email: p.Email, Phone: p.Phone, VATNumber: p.VATNumber, KVKNumber: p.KVKNumber})
	return id, nil
}
func (t *targets) RecordSalesInvoice(_ context.Context, in appmb.SalesInvoice) (string, error) {
	if err := t.refuse[in.Number]; err != nil {
		return "", err
	}
	for _, have := range t.invoices {
		if have.Number == in.Number {
			return "", fmt.Errorf("recordExternalInvoice: %w", invoices.ErrExternalNumberTaken)
		}
	}
	t.invoices = append(t.invoices, in)
	return fmt.Sprintf("inv-%d", len(t.invoices)), nil
}
func (t *targets) RecordInvoicePayment(_ context.Context, id string, p appmb.Payment) error {
	return t.recordPayment(id, p)
}

func (t *targets) recordPayment(id string, p appmb.Payment) error {
	key := fmt.Sprintf("%s:%s:%d", id, p.Date.Format(time.DateOnly), p.AmountMinor)
	if p.LedgerAccountID != nil {
		t.payments = append(t.payments, key+"@"+*p.LedgerAccountID)
		return nil
	}
	t.payments = append(t.payments, key)
	if t.waiting == nil {
		t.waiting = map[string]bool{}
	}
	t.waiting[key] = true
	return nil
}

func (t *targets) TransactionMatched(_ context.Context, tx string) (bool, error) {
	return t.matchedTx[tx], nil
}
func (t *targets) MatchRecorded(_ context.Context, tx string, kind appmb.DocumentKind, doc string, p appmb.Payment) (bool, error) {
	key := fmt.Sprintf("%s:%s:%d", doc, p.Date.Format(time.DateOnly), p.AmountMinor)
	if !t.waiting[key] {
		return false, nil
	}
	delete(t.waiting, key)
	t.match(tx, fmt.Sprintf("recorded %s %s", kind, key))
	return true, nil
}
func (t *targets) MatchPart(_ context.Context, tx string, part appmb.TransactionPart) error {
	if part.DocumentID != "" {
		t.match(tx, fmt.Sprintf("pays %s %s %d", part.Kind, part.DocumentID, part.AmountMinor))
		return nil
	}
	t.match(tx, fmt.Sprintf("category %s %d", part.LedgerAccountID, part.AmountMinor))
	return nil
}
func (t *targets) match(tx, what string) {
	if t.matchedTx == nil {
		t.matchedTx = map[string]bool{}
	}
	t.matchedTx[tx] = true
	t.matched = append(t.matched, tx+">"+what)
}
func (t *targets) FillPurchaseCategories(_ context.Context, doc string, accounts map[int]string) (int, error) {
	if t.filled == nil {
		t.filled = map[string]map[int]string{}
	}
	t.filled[doc] = accounts
	return len(accounts), nil
}
func (t *targets) BookPurchasePaymentOn(_ context.Context, doc string, p appmb.Payment) (bool, error) {
	key := fmt.Sprintf("%s:%s:%d", doc, p.Date.Format(time.DateOnly), p.AmountMinor)
	if !t.waiting[key] {
		return false, nil
	}
	delete(t.waiting, key)
	t.booked = append(t.booked, key+"@"+*p.LedgerAccountID)
	return true, nil
}
func (t *targets) UpdateAsset(_ context.Context, id string, in appmb.Asset) error {
	if t.updated == nil {
		t.updated = map[string]appmb.Asset{}
	}
	t.updated[id] = in
	return nil
}
func (t *targets) ShopCurrency(context.Context) (string, error) { return "EUR", nil }
func (t *targets) KeepRate(_ context.Context, currency string, date time.Time, micros int64) error {
	t.rates = append(t.rates, fmt.Sprintf("%s:%s:%d", currency, date.Format(time.DateOnly), micros))
	return nil
}

// Unpack keeps PDFs, opens a mail ("EML:" then the files it carries, cut
// by "|") and refuses a GIF.
func (t *targets) Unpack(name, _ string, data []byte) ([]appmb.File, string, error) {
	s := string(data)
	switch {
	case strings.HasPrefix(s, "GIF"):
		return nil, "image/gif", errs.New("INCOMING_FILE_TYPE", "a document's file is a PDF, PNG, JPEG or XML file")
	case strings.HasPrefix(s, "EML:"):
		var out []appmb.File
		for i, part := range strings.Split(strings.TrimPrefix(s, "EML:"), "|") {
			if part != "" {
				out = append(out, appmb.File{Name: fmt.Sprintf("mail-%d.pdf", i), Data: []byte(part)})
			}
		}
		return out, "message/rfc822", nil
	}
	return []appmb.File{{Name: name, Data: data}}, "application/pdf", nil
}
func (t *targets) RecordPurchase(_ context.Context, in appmb.Purchase) (string, error) {
	t.purchases = append(t.purchases, in)
	return fmt.Sprintf("doc-%d", len(t.purchases)), nil
}
func (t *targets) RecordPurchasePayment(_ context.Context, id string, p appmb.Payment) error {
	return t.recordPayment(id, p)
}
func (t *targets) FinancialAccount(_ context.Context, in appmb.FinancialAccount) (string, error) {
	t.accounts = append(t.accounts, in)
	return fmt.Sprintf("bank-%d", len(t.accounts)), nil
}
func (t *targets) RecordTransaction(_ context.Context, account string, in appmb.Transaction) (string, error) {
	t.txs = append(t.txs, in)
	return fmt.Sprintf("tx-%d", len(t.txs)), nil
}
func (t *targets) PostJournalEntry(_ context.Context, in appmb.JournalEntry) (string, error) {
	if err := t.refuse[in.Description]; err != nil {
		return "", err
	}
	t.entries = append(t.entries, in)
	return fmt.Sprintf("entry-%d", len(t.entries)), nil
}
func (t *targets) CreateAsset(_ context.Context, in appmb.Asset) (string, error) {
	t.assets = append(t.assets, in)
	return fmt.Sprintf("asset-%d", len(t.assets)), nil
}

// --- the administration ---

func administration() *reader {
	return &reader{
		admins: []mbimport.Administration{{ID: "100", Name: "Example Shop B.V."}},
		lists: map[string][]string{
			"ledger_accounts": {
				`{"id": 1, "name": "Omzet", "account_type": "revenue", "account_id": "8000", "taxonomy_item": {"code": "WOmzNopOlh"}}`,
				`{"id": 2, "name": "Marketing", "account_type": "expenses", "account_id": "4700"}`,
				`{"id": 3, "name": "Inventaris", "account_type": "non_current_assets", "account_id": "0100"}`,
				`{"id": 4, "name": "Bank", "account_type": "bank_account"}`,
			},
			"tax_rates": {
				`{"id": 21, "name": "21% btw", "percentage": "21.0", "tax_rate_type": "sales_invoice"}`,
				`{"id": 22, "name": "21% btw inkoop", "percentage": "21.0", "tax_rate_type": "purchase_invoice"}`,
				`{"id": 23, "name": "6% btw", "percentage": "6.0", "tax_rate_type": "sales_invoice"}`,
			},
			"financial_accounts": {
				`{"id": 50, "type": "FinancialAccount::BankAccount", "name": "Zakelijk", "identifier": "NL91 ABNA 0417 1643 00", "currency": "EUR"}`,
				`{"id": 51, "type": "FinancialAccount::PaymentServiceAccount", "name": "Provider"}`,
			},
			"assets": {
				`{"id": 70, "name": "Laptop", "ledger_account_id": 3, "purchase_date": "2026-01-15", "purchase_value": "1200.0", "value_change_plan": {"active": true, "lifespan_in_years": "3.0", "residual_value": "0.0"}, "disposal": null}`,
			},
		},
		records: map[string][]string{
			"sales_invoices": {
				`{"id": 10, "contact_id": 30, "invoice_id": "2026-0001", "state": "paid", "invoice_date": "2026-02-01", "due_date": "2026-02-15", "currency": "EUR", "prices_are_incl_tax": false,
				  "details": [{"ledger_account_id": 1, "tax_rate_id": 21, "amount_decimal": "2.0", "description": "Carne Seca", "price": "12.5"}],
				  "payments": [{"id": 1, "payment_date": "2026-02-10", "price": "30.25"}]}`,
				`{"id": 11, "contact_id": 30, "state": "draft", "details": []}`,
				`{"id": 12, "contact_id": 30, "invoice_id": "2026-0002", "state": "open", "invoice_date": "2026-03-01", "details": [{"tax_rate_id": 23, "amount_decimal": "1", "description": "Service", "price": "10"}]}`,
			},
			"documents/purchase_invoices": {
				`{"id": 40, "contact_id": 31, "reference": "INV-9", "date": "2026-02-03", "state": "open", "currency": "EUR",
				  "details": [{"ledger_account_id": 2, "tax_rate_id": 22, "amount_decimal": "1", "description": "Ads", "price": "100"}],
				  "payments": [], "attachments": [{"id": 90, "filename": "inv-9.pdf", "content_type": "application/pdf"}]}`,
			},
			"documents/receipts": {},
			"contacts": {
				`{"id": 30, "company_name": "Example Shop B.V.", "tax_number": "NL123456782B01"}`,
				`{"id": 31, "company_name": "Beispiel GmbH", "email": "info@example.com"}`,
				`{"id": 32, "firstname": "Jan", "lastname": "Voorbeeld", "email": "jan@example.com"}`,
			},
			"financial_mutations": {
				`{"id": 60, "financial_account_id": 50, "date": "2026-02-10", "amount": "30.25", "message": "2026-0001", "contra_account_name": "Example Shop B.V."}`,
				`{"id": 61, "financial_account_id": 51, "date": "2026-02-11", "amount": "5"}`,
			},
		},
		gets: map[string]string{
			"contacts/30": `{"id": 30, "company_name": "Example Shop B.V.", "tax_number": "NL123456782B01"}`,
			"contacts/31": `{"id": 31, "company_name": "Beispiel GmbH", "email": "info@example.com"}`,
		},
		files: map[string]string{
			"sales_invoices/10/download_pdf":                         "%PDF-10",
			"documents/purchase_invoices/40/attachments/90/download": "%PDF-40",
		},
	}
}

func shop() *targets {
	return &targets{chartSet: true,
		chart: []ledger.Account{{ID: "rev", Code: "8000", Name: "Omzet", Type: ledger.Revenue, Taxonomy: "WOmzNopOlh"}},
		codes: []vat.Code{
			{ID: "sales_high", Kind: vat.Sales, RateBasisPoints: 2100, Active: true},
			{ID: "purchase_high", Kind: vat.Purchase, RateBasisPoints: 2100, Active: true},
		}}
}

type fixture struct {
	svc    *appmb.Service
	store  *store
	reader *reader
	shop   *targets
	outbox *outbox
	now    *time.Time
}

func setUp(t *testing.T) *fixture {
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	f := &fixture{store: newStore(), reader: administration(), shop: shop(), outbox: &outbox{}, now: &now}
	f.svc = newService(t, f)
	return f
}

// newService wires the service to the fixture's fakes as they are now.
func newService(t *testing.T, f *fixture) *appmb.Service {
	return appmb.NewService(appmb.Deps{DB: anyTx(t), Store: f.store, Source: source{f.reader}, Sealer: sealer{},
		Targets: f.shop, Outbox: f.outbox, Now: func() time.Time { return *f.now }})
}

func (f *fixture) job() *mbimport.Job { return f.store.jobs[len(f.store.jobs)-1] }

// --- tests ---

func TestStart_checks_the_owner_the_token_the_chart_and_the_administration(t *testing.T) {
	f := setUp(t)
	staff := tenant.WithRole(tenant.WithTenantID(context.Background(), tenantID), tenant.RoleCustomerAdmin)
	_, err := f.svc.Start(staff, "good", "100")
	assert.ErrorIs(t, err, mbimport.ErrOwnerOnly)
	_, err = f.svc.Start(ownerCtx(), "  ", "100")
	assert.ErrorIs(t, err, mbimport.ErrTokenRequired)
	_, err = f.svc.Start(ownerCtx(), "bad", "100")
	assert.ErrorIs(t, err, mbimport.ErrTokenRejected)
	_, err = f.svc.Start(ownerCtx(), "good", "999")
	assert.ErrorIs(t, err, mbimport.ErrUnknownAdministration)

	j, err := f.svc.Start(ownerCtx(), "good", "100")
	require.NoError(t, err)
	assert.Equal(t, mbimport.Queued, j.State)
	assert.Equal(t, []byte("sealed:good"), f.job().SealedToken, "kept sealed")
	assert.Equal(t, []string{"integrations.moneybird_import.token_saved", "integrations.moneybird_import.started"}, f.outbox.subjects)
	for _, p := range f.outbox.payloads {
		assert.NotContains(t, p, "Example Shop", "no administration data in events")
		assert.NotContains(t, p, "good", "never the token")
	}

	_, err = f.svc.Start(ownerCtx(), "good", "100")
	assert.ErrorIs(t, err, mbimport.ErrRunning)
}

func TestRunDue_imports_the_whole_administration(t *testing.T) {
	f := setUp(t)
	_, err := f.svc.Start(ownerCtx(), "good", "100")
	require.NoError(t, err)

	require.NoError(t, f.svc.RunDue(context.Background()))

	j := f.job()
	assert.Equal(t, mbimport.Done, j.State, j.LastError)
	assert.Nil(t, j.SealedToken, "forgotten when done")

	// Accounts: matched by RGS code, the rest added; the bank's own left out.
	codes := []string{}
	for _, a := range f.shop.chart {
		codes = append(codes, a.Code)
	}
	assert.Equal(t, []string{"8000", "4700", "0100"}, codes)

	// The sent invoices with their numbers, lines, original and payment;
	// the draft skipped. Lines map VAT and the revenue category.
	require.Len(t, f.shop.invoices, 2)
	inv := f.shop.invoices[0]
	assert.Equal(t, "2026-0001", inv.Number)
	assert.Equal(t, "cust-1", *inv.CustomerID)
	assert.Equal(t, []appmb.Line{{Description: "Carne Seca", QuantityMilli: 2000, UnitPriceMinor: 1250, UnitPriceE4: 125000, VATCodeID: str("sales_high"), LedgerAccountID: str("rev"),
		NetMinor: i64(2500), VATMinor: i64(525)}}, inv.Lines, "the amounts Moneybird charged, worked out from the price without its totals")
	assert.Nil(t, inv.Original, "the PDF comes in at the end")
	assert.Equal(t, map[string]string{"inv-1": "%PDF-10"}, f.shop.originals, "the second has no PDF in Moneybird")
	assert.Equal(t, "vat-added-1", *f.shop.invoices[1].Lines[0].VATCodeID, "6% had no code: one was added")
	require.Len(t, f.shop.added, 1)
	assert.Equal(t, vat.Code{ID: "vat-added-1", Name: "6% btw", Kind: vat.Sales, RateBasisPoints: 600, Boxes: []string{"1b"}, Active: true}, f.shop.added[0])
	assert.Equal(t, "cust-1", *f.shop.invoices[1].CustomerID, "the same contact, made once")

	// The purchase invoice: its supplier, cost category, file and VAT.
	require.Len(t, f.shop.purchases, 1)
	p := f.shop.purchases[0]
	assert.Equal(t, "purchase_invoice", p.Kind)
	assert.Equal(t, "sup-1", *p.SupplierID)
	assert.Equal(t, "acc-4700", *p.Lines[0].LedgerAccountID)
	assert.Equal(t, "purchase_high", *p.Lines[0].VATCodeID)
	assert.Equal(t, int64(1000000), p.Lines[0].UnitPriceE4, "the exact price, to 4 decimals")
	assert.Equal(t, []appmb.File{{Name: "inv-9.pdf", Data: []byte("%PDF-40")}}, p.Files)

	// The contact no document named becomes a customer; the others are not
	// made twice.
	names := []string{}
	for _, c := range f.shop.customers {
		names = append(names, c.Name)
	}
	assert.Equal(t, []string{"Example Shop B.V.", "Jan Voorbeeld"}, names)

	assert.Equal(t, []string{"inv-1:2026-02-10:3025"}, f.shop.payments)
	assert.Equal(t, []appmb.FinancialAccount{{Name: "Zakelijk", IBAN: "NL91ABNA0417164300", Currency: "EUR"}}, f.shop.accounts)
	require.Len(t, f.shop.txs, 1, "only the bank account's")
	assert.Equal(t, int64(3025), f.shop.txs[0].AmountMinor)
	assert.Equal(t, []appmb.Asset{{Name: "Laptop", AssetAccountID: "acc-0100", PurchaseDate: time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC),
		CostMinor: 120000, LifeMonths: 36}}, f.shop.assets)

	st, err := f.svc.Status(ownerCtx())
	require.NoError(t, err)
	byKind := map[string]mbimport.StepProgress{}
	for _, s := range st.Job.Progress {
		byKind[s.Kind] = s
	}
	assert.Equal(t, mbimport.StepProgress{Kind: mbimport.StepSalesInvoices, Total: 3, Done: 3}, byKind[mbimport.StepSalesInvoices])
	assert.Equal(t, mbimport.StepProgress{Kind: mbimport.StepTaxRates, Total: 3, Done: 3}, byKind[mbimport.StepTaxRates])
	assert.Equal(t, mbimport.StepProgress{Kind: mbimport.StepOriginals, Total: 2, Done: 2}, byKind[mbimport.StepOriginals])
	assert.Zero(t, st.ProblemCount, "a clean import has no problems")
	require.Len(t, st.Problems, 1)
	assert.Equal(t, mbimport.ID("23"), st.Problems[0].SourceID)
	assert.Equal(t, `created VAT code 6% "6% btw", sales`, st.Problems[0].Message)
	assert.True(t, st.Problems[0].Note, "adding a VAT code is a note, not a problem")

	assert.Contains(t, f.outbox.subjects, "integrations.moneybird_import.finished")
	for _, p := range f.outbox.payloads {
		assert.NotContains(t, p, "good", "never the token")
		assert.NotContains(t, p, "Voorbeeld")
	}
}

func str(s string) *string { return &s }

func TestRunDue_again_skips_what_came_in(t *testing.T) {
	f := setUp(t)
	_, err := f.svc.Start(ownerCtx(), "good", "100")
	require.NoError(t, err)
	require.NoError(t, f.svc.RunDue(context.Background()))
	invoices, purchases, customers := len(f.shop.invoices), len(f.shop.purchases), len(f.shop.customers)

	_, err = f.svc.Start(ownerCtx(), "good", "100")
	require.NoError(t, err)
	require.NoError(t, f.svc.RunDue(context.Background()))

	assert.Equal(t, mbimport.Done, f.job().State)
	assert.Len(t, f.shop.invoices, invoices)
	assert.Len(t, f.shop.purchases, purchases)
	assert.Len(t, f.shop.customers, customers)
}

func TestRunDue_a_refused_record_is_a_problem_not_a_failure(t *testing.T) {
	f := setUp(t)
	f.shop.refuse = map[string]error{"2026-0002": invoices.ErrNumberTaken}
	_, err := f.svc.Start(ownerCtx(), "good", "100")
	require.NoError(t, err)
	require.NoError(t, f.svc.RunDue(context.Background()))

	assert.Equal(t, mbimport.Done, f.job().State)
	st, err := f.svc.Status(ownerCtx())
	require.NoError(t, err)
	msgs := []string{}
	for _, p := range st.Problems {
		msgs = append(msgs, p.Step+":"+string(p.SourceID)+":"+p.Message)
	}
	sort.Strings(msgs)
	assert.Contains(t, msgs, "sales_invoices:12:"+invoices.ErrNumberTaken.Error())
}

func TestRunDue_waits_and_tries_again_then_gives_up_on_a_refused_token(t *testing.T) {
	f := setUp(t)
	_, err := f.svc.Start(ownerCtx(), "good", "100")
	require.NoError(t, err)
	f.reader.fail = errors.New("connection reset")

	require.NoError(t, f.svc.RunDue(context.Background()))
	j := f.job()
	assert.Equal(t, mbimport.Queued, j.State)
	assert.Equal(t, f.now.Add(time.Minute), j.NextRunAt)
	assert.Equal(t, "Moneybird could not be read; the import tries again later", j.LastError)
	assert.NotNil(t, j.SealedToken)

	require.NoError(t, f.svc.RunDue(context.Background()))
	assert.Equal(t, 1, f.job().Failures, "not due yet")

	*f.now = f.now.Add(time.Minute)
	f.reader.fail = mbimport.ErrTokenRejected
	require.NoError(t, f.svc.RunDue(context.Background()))
	j = f.job()
	assert.Equal(t, mbimport.Failed, j.State)
	assert.Nil(t, j.SealedToken)
	assert.Contains(t, f.outbox.subjects, "integrations.moneybird_import.failed")

	f.reader.fail = nil
	_, err = f.svc.Resume(ownerCtx(), "good")
	require.NoError(t, err)
	require.NoError(t, f.svc.RunDue(context.Background()))
	assert.Equal(t, mbimport.Done, f.job().State)
}

func TestRunDue_saves_and_goes_on_next_run_when_out_of_time(t *testing.T) {
	f := setUp(t)
	_, err := f.svc.Start(ownerCtx(), "good", "100")
	require.NoError(t, err)
	// Every request takes five minutes: the first checkpoint ends the run.
	base := *f.now
	calls := 0
	f.svc = appmb.NewService(appmb.Deps{DB: anyTx(t), Store: f.store, Source: source{f.reader}, Sealer: sealer{}, Targets: f.shop,
		Outbox: f.outbox, Now: func() time.Time { calls++; return base.Add(time.Duration(calls) * 5 * time.Minute) }})

	require.NoError(t, f.svc.RunDue(context.Background()))
	j := f.job()
	assert.Equal(t, mbimport.Queued, j.State, "paused, not failed")
	assert.Equal(t, 0, j.Failures)
	assert.NotNil(t, j.SealedToken)
	assert.Equal(t, 4, j.Progress[0].Total)
}

func TestCancel_stops_the_import_and_forgets_the_token(t *testing.T) {
	f := setUp(t)
	_, err := f.svc.Start(ownerCtx(), "good", "100")
	require.NoError(t, err)

	j, err := f.svc.Cancel(ownerCtx())
	require.NoError(t, err)
	assert.Equal(t, mbimport.Cancelled, j.State)
	assert.Nil(t, f.job().SealedToken)
	require.NoError(t, f.svc.RunDue(context.Background()))
	assert.Empty(t, f.shop.invoices, "a cancelled import does not run")
	_, err = f.svc.Cancel(ownerCtx())
	assert.ErrorIs(t, err, mbimport.ErrNotCancellable)

	_, err = f.svc.Resume(ownerCtx(), "bad")
	assert.ErrorIs(t, err, mbimport.ErrTokenRejected)
}

func TestStatus_before_any_import(t *testing.T) {
	f := setUp(t)
	_, err := f.svc.Status(ownerCtx())
	assert.ErrorIs(t, err, mbimport.ErrNotFound)
	list, err := f.svc.Administrations(ownerCtx(), "good")
	require.NoError(t, err)
	assert.Equal(t, "100", list[0].ID)
}

// --- merging contacts ---

func TestRunDue_merges_contacts_into_records_already_here(t *testing.T) {
	f := setUp(t)
	// Here already: a customer with the shop's phone written otherwise.
	f.shop.customers = []mbimport.Known{{ID: "here-1", Name: "Example Bakery", Phone: "+31 (0)20 123 4567"}}
	f.reader.records["sales_invoices"] = nil
	f.reader.records["documents/purchase_invoices"] = nil
	f.reader.records["financial_mutations"] = nil
	f.reader.records["contacts"] = []string{
		`{"id": 33, "company_name": "Example Bakery B.V.", "phone": "020-1234567", "address1": "Voorbeeldstraat 1"}`,
		// Twice in Moneybird: the same email.
		`{"id": 34, "firstname": "Jan", "lastname": "Voorbeeld", "email": "jan@example.com"}`,
		`{"id": 35, "firstname": "J.", "lastname": "Voorbeeld", "email": " JAN@example.com"}`,
	}
	_, err := f.svc.Start(ownerCtx(), "good", "100")
	require.NoError(t, err)
	require.NoError(t, f.svc.RunDue(context.Background()))
	assert.Equal(t, mbimport.Done, f.job().State, f.job().LastError)

	require.Len(t, f.shop.customers, 2, "one new customer for the two Moneybird contacts")
	assert.Equal(t, []string{"customer:here-1:Example Bakery B.V.", "customer:cust-2:J. Voorbeeld"}, f.shop.merges)
	assert.Equal(t, "here-1", f.store.links["100/customer/33"])
	assert.Equal(t, "cust-2", f.store.links["100/customer/35"])

	st, err := f.svc.Status(ownerCtx())
	require.NoError(t, err)
	assert.Equal(t, mbimport.Summary{Merged: 2, Created: 1}, st.Summary)
}

func TestRunDue_holds_a_contact_with_only_the_same_company_name(t *testing.T) {
	f := setUp(t)
	f.shop.customers = []mbimport.Known{{ID: "here-1", Name: "Example Shop BV"}}
	// The invoice's contact has no VAT number this time: only the name.
	f.reader.gets["contacts/30"] = `{"id": 30, "company_name": "example shop b.v.", "city": "Amsterdam"}`
	f.reader.records["contacts"] = f.reader.records["contacts"][1:]
	_, err := f.svc.Start(ownerCtx(), "good", "100")
	require.NoError(t, err)
	require.NoError(t, f.svc.RunDue(context.Background()))

	assert.Empty(t, f.shop.invoices, "the invoices wait for the decision")
	assert.Len(t, f.shop.customers, 2, "nothing made for the held contact")
	st, err := f.svc.Status(ownerCtx())
	require.NoError(t, err)
	assert.Equal(t, 1, st.Summary.ToReview)
	require.Len(t, st.Reviews, 1)
	assert.Equal(t, "here-1", st.Reviews[0].CandidateID)
	assert.Equal(t, "Amsterdam", st.Reviews[0].Party.City)
	assert.Equal(t, 1, st.ReviewCount)
	assert.Equal(t, "Example Shop BV", st.Candidates[appmb.CandidateKey("customer", "here-1")].Name, "shown side by side")
	held := 0
	for _, pr := range st.Problems {
		if strings.Contains(pr.Message, "same name") {
			held++
		}
	}
	assert.Equal(t, 2, held, "both invoices name the held contact")

	staff := tenant.WithRole(tenant.WithTenantID(context.Background(), tenantID), tenant.RoleCustomerAdmin)
	_, err = f.svc.Decide(staff, mbimport.PartyCustomer, "30", mbimport.DecideMerge)
	assert.ErrorIs(t, err, mbimport.ErrOwnerOnly)
	_, err = f.svc.Decide(ownerCtx(), mbimport.PartyCustomer, "99", mbimport.DecideMerge)
	assert.ErrorIs(t, err, mbimport.ErrNotFound)

	rv, err := f.svc.Decide(ownerCtx(), mbimport.PartyCustomer, "30", mbimport.DecideMerge)
	require.NoError(t, err)
	assert.Equal(t, mbimport.DecideMerge, rv.Decision)
	assert.Equal(t, []string{"customer:here-1:example shop b.v."}, f.shop.merges)
	assert.Equal(t, "here-1", f.store.links["100/customer/30"])
	_, err = f.svc.Decide(ownerCtx(), mbimport.PartyCustomer, "30", mbimport.DecideCreate)
	assert.ErrorIs(t, err, mbimport.ErrReviewDecided)
	assert.Contains(t, f.outbox.subjects, "integrations.moneybird_import.contact_decided")
	for _, pl := range f.outbox.payloads {
		assert.NotContains(t, pl, "example shop", "no contact data in events")
	}

	// Run again: the waiting invoices come in for the merged customer.
	_, err = f.svc.Start(ownerCtx(), "good", "100")
	require.NoError(t, err)
	require.NoError(t, f.svc.RunDue(context.Background()))
	require.Len(t, f.shop.invoices, 2)
	assert.Equal(t, "here-1", *f.shop.invoices[0].CustomerID)
	st, err = f.svc.Status(ownerCtx())
	require.NoError(t, err)
	assert.Equal(t, 0, st.Summary.ToReview)
}

func TestDecide_create_adds_the_contact_as_new(t *testing.T) {
	f := setUp(t)
	f.shop.suppliers = []mbimport.Known{{ID: "sup-here", Name: "Beispiel"}}
	f.reader.gets["contacts/31"] = `{"id": 31, "company_name": "Beispiel GmbH"}`
	f.reader.records["contacts"] = nil
	_, err := f.svc.Start(ownerCtx(), "good", "100")
	require.NoError(t, err)
	require.NoError(t, f.svc.RunDue(context.Background()))
	assert.Empty(t, f.shop.purchases)

	_, err = f.svc.Decide(ownerCtx(), mbimport.PartySupplier, "31", "maybe")
	assert.ErrorIs(t, err, mbimport.ErrBadDecision)
	_, err = f.svc.Decide(ownerCtx(), mbimport.PartySupplier, "31", mbimport.DecideCreate)
	require.NoError(t, err)
	assert.Empty(t, f.shop.merges)
	require.Len(t, f.shop.suppliers, 2)
	assert.Equal(t, "sup-2", f.store.links["100/supplier/31"])
}

func TestRunDue_skips_zero_payments(t *testing.T) {
	f := setUp(t)
	f.reader.records["sales_invoices"][0] = strings.Replace(f.reader.records["sales_invoices"][0],
		`"payments": [{"id": 1, "payment_date": "2026-02-10", "price": "30.25"}]`,
		`"payments": [{"id": 1, "payment_date": "2026-02-10", "price": "30.25"}, {"id": 2, "payment_date": "2026-02-10", "price": "0.0"}]`, 1)
	f.reader.records["documents/purchase_invoices"][0] = strings.Replace(f.reader.records["documents/purchase_invoices"][0],
		`"payments": []`, `"payments": [{"id": 3, "payment_date": "2026-02-04", "price": "0"}]`, 1)
	_, err := f.svc.Start(ownerCtx(), "good", "100")
	require.NoError(t, err)
	require.NoError(t, f.svc.RunDue(context.Background()))

	assert.Equal(t, []string{"inv-1:2026-02-10:3025"}, f.shop.payments, "a zero payment (Moneybird's mark on a 0.00 invoice) is no payment")
	st, err := f.svc.Status(ownerCtx())
	require.NoError(t, err)
	assert.Zero(t, st.ProblemCount)
}

func TestRunDue_a_refused_file_leaves_the_purchase_in(t *testing.T) {
	f := setUp(t)
	f.reader.records["documents/purchase_invoices"][0] = strings.Replace(f.reader.records["documents/purchase_invoices"][0],
		`"attachments": [{"id": 90, "filename": "inv-9.pdf", "content_type": "application/pdf"}]`,
		`"attachments": [{"id": 90, "filename": "inv-9.pdf", "content_type": "application/pdf"}, {"id": 91, "filename": "logo.gif", "content_type": "image/gif"}]`, 1)
	f.reader.files["documents/purchase_invoices/40/attachments/91/download"] = "GIF89a"
	_, err := f.svc.Start(ownerCtx(), "good", "100")
	require.NoError(t, err)
	require.NoError(t, f.svc.RunDue(context.Background()))

	require.Len(t, f.shop.purchases, 1, "the purchase comes in")
	assert.Equal(t, []appmb.File{{Name: "inv-9.pdf", Data: []byte("%PDF-40")}}, f.shop.purchases[0].Files, "without the refused file")
	st, err := f.svc.Status(ownerCtx())
	require.NoError(t, err)
	require.Equal(t, 1, st.ProblemCount)
	var msg string
	for _, p := range st.Problems {
		if !p.Note {
			msg = p.Message
		}
	}
	assert.Equal(t, `file "logo.gif" (image/gif) not taken: a document's file is a PDF, PNG, JPEG or XML file`, msg)
}

func TestRunDue_a_scheduler_stopping_hands_the_import_back(t *testing.T) {
	f := setUp(t)
	_, err := f.svc.Start(ownerCtx(), "good", "100")
	require.NoError(t, err)
	ctx, stop := context.WithCancel(context.Background())
	f.reader.onList = func() error { stop(); return ctx.Err() }

	require.NoError(t, f.svc.RunDue(ctx))

	j := f.job()
	assert.Equal(t, mbimport.Queued, j.State, "not left running: the next scheduler takes it up at once")
	assert.Equal(t, *f.now, j.NextRunAt)
	assert.Zero(t, j.Failures, "a stop is not a failure")
	assert.Empty(t, j.LastError)
}

func TestRunDue_takes_the_files_out_of_a_kept_mail(t *testing.T) {
	f := setUp(t)
	f.reader.records["documents/purchase_invoices"][0] = strings.Replace(f.reader.records["documents/purchase_invoices"][0],
		`"attachments": [{"id": 90, "filename": "inv-9.pdf", "content_type": "application/pdf"}]`,
		`"attachments": [{"id": 90, "filename": "inv-9.pdf", "content_type": "application/pdf"},
			{"id": 91, "filename": "mail.eml", "content_type": "message/rfc822"}, {"id": 92, "filename": "empty.eml", "content_type": "message/rfc822"}]`, 1)
	// The mail carries the invoice again and a delivery note.
	f.reader.files["documents/purchase_invoices/40/attachments/91/download"] = "EML:%PDF-40|%PDF-note"
	f.reader.files["documents/purchase_invoices/40/attachments/92/download"] = "EML:"
	_, err := f.svc.Start(ownerCtx(), "good", "100")
	require.NoError(t, err)
	require.NoError(t, f.svc.RunDue(context.Background()))

	require.Len(t, f.shop.purchases, 1)
	assert.Equal(t, []appmb.File{{Name: "inv-9.pdf", Data: []byte("%PDF-40")}, {Name: "mail-1.pdf", Data: []byte("%PDF-note")}},
		f.shop.purchases[0].Files, "the mail's files, the invoice not twice")
	st, err := f.svc.Status(ownerCtx())
	require.NoError(t, err)
	assert.Zero(t, st.ProblemCount, "%+v", st.Problems)
}

func TestRunDue_books_a_foreign_document_at_Moneybirds_rate(t *testing.T) {
	f := setUp(t)
	f.reader.records["documents/purchase_invoices"][0] = strings.Replace(strings.Replace(f.reader.records["documents/purchase_invoices"][0],
		`"currency": "EUR",`, `"currency": "USD", "total_price_incl_tax": "121.0", "total_price_incl_tax_base": "111.32",`, 1),
		`"payments": []`, `"payments": [{"id": 5, "payment_date": "2026-02-20", "price": "121.0", "price_base": "110.0"}]`, 1)
	_, err := f.svc.Start(ownerCtx(), "good", "100")
	require.NoError(t, err)
	require.NoError(t, f.svc.RunDue(context.Background()))

	require.Len(t, f.shop.purchases, 1)
	p := f.shop.purchases[0]
	require.NotNil(t, p.FXRateMicros, "booked at the rate Moneybird booked it at")
	assert.Equal(t, int64(1_086_957), *p.FXRateMicros, "121.00 USD = 111.32 EUR")
	assert.Equal(t, []string{"USD:2026-02-20:1100000"}, f.shop.rates, "the payment day's rate, for the payment's booking")
	assert.Nil(t, f.shop.invoices[0].FXRateMicros, "a document in the shop's currency has none")
	st, err := f.svc.Status(ownerCtx())
	require.NoError(t, err)
	assert.Zero(t, st.ProblemCount, "%+v", st.Problems)
}
