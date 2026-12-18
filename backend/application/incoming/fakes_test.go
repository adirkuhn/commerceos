package incoming_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"sort"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/domain/incoming"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/domain/vat"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

const tenantID = "11111111-1111-1111-1111-111111111111"

func shopCtx() context.Context { return tenant.WithTenantID(context.Background(), tenantID) }

// mockDB answers up to n tenant transactions (begin, set_config, commit).
func mockDB(t *testing.T, n int) *gorm.DB {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	mock.MatchExpectationsInOrder(false)
	for i := 0; i < n; i++ {
		mock.ExpectBegin()
		mock.ExpectExec(`SELECT set_config`).WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectCommit()
	}
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	require.NoError(t, err)
	return db
}

type memDocs struct {
	byID  map[string]incoming.Document
	order []string
	seq   int
	err   error
	// held are Held's refusals, by document.
	held map[string]error
}

func newMemDocs() *memDocs { return &memDocs{byID: map[string]incoming.Document{}} }

func (m *memDocs) next(p string) string { m.seq++; return fmt.Sprintf("%s-%d", p, m.seq) }

func (m *memDocs) Create(_ context.Context, d *incoming.Document) error {
	if m.err != nil {
		return m.err
	}
	d.ID = m.next("doc")
	m.byID[d.ID] = clone(*d)
	m.order = append(m.order, d.ID)
	return nil
}

func (m *memDocs) Update(_ context.Context, d *incoming.Document) error {
	old, ok := m.byID[d.ID]
	if !ok {
		return incoming.ErrNotFound
	}
	c := clone(*d)
	c.Payments, c.Attachments = old.Payments, old.Attachments
	m.byID[d.ID] = c
	return nil
}

func (m *memDocs) Delete(_ context.Context, id string) error {
	if _, ok := m.byID[id]; !ok {
		return incoming.ErrNotFound
	}
	delete(m.byID, id)
	return nil
}

func (m *memDocs) Held(_ context.Context, id string) error { return m.held[id] }

func (m *memDocs) Get(_ context.Context, id string) (*incoming.Document, error) {
	d, ok := m.byID[id]
	if !ok {
		return nil, incoming.ErrNotFound
	}
	c := clone(d)
	return &c, nil
}

func (m *memDocs) List(_ context.Context, f incoming.Filter) ([]incoming.Document, error) {
	var out []incoming.Document
	for i := len(m.order) - 1; i >= 0; i-- {
		d, ok := m.byID[m.order[i]]
		if ok && (f.Kind == "" || d.Kind == f.Kind) {
			out = append(out, clone(d))
		}
	}
	return out, nil
}

func (m *memDocs) AddPayment(_ context.Context, p *incoming.Payment) error {
	d := m.byID[p.DocumentID]
	p.ID = m.next("pay")
	d.Payments = append(d.Payments, *p)
	m.byID[d.ID] = d
	return nil
}

func (m *memDocs) DeletePayment(_ context.Context, docID, payID string) error {
	d := m.byID[docID]
	for i, p := range d.Payments {
		if p.ID == payID {
			d.Payments = append(d.Payments[:i:i], d.Payments[i+1:]...)
			m.byID[docID] = d
			return nil
		}
	}
	return incoming.ErrPaymentNotFound
}

func (m *memDocs) BookPayment(_ context.Context, p incoming.Payment) error {
	d := m.byID[p.DocumentID]
	for i, x := range d.Payments {
		if x.ID == p.ID {
			d.Payments[i] = p
			m.byID[d.ID] = d
			return nil
		}
	}
	return incoming.ErrPaymentNotFound
}

func (m *memDocs) AddAttachment(_ context.Context, a *incoming.Attachment) error {
	if m.err != nil {
		return m.err
	}
	d, ok := m.byID[a.DocumentID]
	if !ok {
		return incoming.ErrNotFound
	}
	a.ID = m.next("att")
	d.Attachments = append(d.Attachments, *a)
	m.byID[d.ID] = d
	return nil
}

func (m *memDocs) DeleteAttachment(_ context.Context, docID, attID string) error {
	d := m.byID[docID]
	for i, a := range d.Attachments {
		if a.ID == attID {
			d.Attachments = append(d.Attachments[:i:i], d.Attachments[i+1:]...)
			m.byID[docID] = d
			return nil
		}
	}
	return incoming.ErrAttachmentNotFound
}

func (m *memDocs) Candidates(_ context.Context, d incoming.Document) ([]incoming.Document, error) {
	var out []incoming.Document
	for _, id := range m.order {
		if c, ok := m.byID[id]; ok && c.ID != d.ID {
			out = append(out, clone(c))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (m *memDocs) Shared(_ context.Context, files []string) (incoming.Shared, error) {
	want := map[string]bool{}
	for _, f := range files {
		want[f] = true
	}
	out := incoming.Shared{}
	for _, d := range m.byID {
		seen := map[string]bool{}
		for _, a := range d.Attachments {
			if want[a.SHA256] && !seen[a.SHA256] {
				seen[a.SHA256] = true
				out[a.SHA256]++
			}
		}
	}
	return out, nil
}

func (m *memDocs) FindByReceivingRecord(_ context.Context, rec string) (*incoming.Document, error) {
	for _, d := range m.byID {
		if d.ReceivingRecordID != nil && *d.ReceivingRecordID == rec {
			c := clone(d)
			return &c, nil
		}
	}
	return nil, incoming.ErrNotFound
}

func clone(d incoming.Document) incoming.Document {
	d.Lines = append([]incoming.Line(nil), d.Lines...)
	d.Payments = append([]incoming.Payment(nil), d.Payments...)
	d.Attachments = append([]incoming.Attachment(nil), d.Attachments...)
	return d
}

type memFiles struct {
	files   map[string][]byte
	deleted []string
	n       int
}

func newMemFiles() *memFiles { return &memFiles{files: map[string][]byte{}} }

func (m *memFiles) Save(_ context.Context, tenantID, name string, r io.Reader) (string, error) {
	b, err := io.ReadAll(r)
	if err != nil {
		return "", err
	}
	m.n++
	url := fmt.Sprintf("mem://%s/%d-%s", tenantID, m.n, name)
	m.files[url] = b
	return url, nil
}

func (m *memFiles) Delete(_ context.Context, url string) error {
	delete(m.files, url)
	m.deleted = append(m.deleted, url)
	return nil
}

func (m *memFiles) Get(_ context.Context, url string) (io.ReadCloser, error) {
	b, ok := m.files[url]
	if !ok {
		return nil, errors.New("gone")
	}
	return io.NopCloser(bytes.NewReader(b)), nil
}

type stubVAT struct{ codes []vat.Code }

func (s stubVAT) List(context.Context) ([]vat.Code, error)    { return s.codes, nil }
func (s stubVAT) CreateAll(context.Context, []vat.Code) error { return nil }

func codes() stubVAT {
	return stubVAT{codes: []vat.Code{
		{ID: "p21", Kind: vat.Purchase, RateBasisPoints: 2100, Active: true},
		{ID: "p9", Kind: vat.Purchase, RateBasisPoints: 900, Active: true},
		{ID: "s21", Kind: vat.Sales, RateBasisPoints: 2100, Active: true},
		{ID: "old", Kind: vat.Purchase, RateBasisPoints: 1900, Active: false},
	}}
}

type stubShop struct{ s settingsDomain.TenantSettings }

func (s stubShop) Get(context.Context) (*settingsDomain.TenantSettings, error)  { return &s.s, nil }
func (s stubShop) Upsert(context.Context, *settingsDomain.TenantSettings) error { return nil }
