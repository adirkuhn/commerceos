package quotebulk_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appdocuments "github.com/adirkuhn/commerceos/application/documents"
	"github.com/adirkuhn/commerceos/application/quotebulk"
	"github.com/adirkuhn/commerceos/domain/bulk"
	"github.com/adirkuhn/commerceos/domain/docsend"
	"github.com/adirkuhn/commerceos/domain/quotes"
)

// shop is quotes in memory with the documents they send.
type shop struct {
	quotes  map[string]*quotes.Quote
	emails  map[string][]string
	sent    []string
	keys    []string
	deleted []string
	next    int64
}

func newShop() *shop {
	return &shop{
		quotes: map[string]*quotes.Quote{
			"draft": {ID: "draft"}, "final": {ID: "final", Number: 3}, "bare": {ID: "bare", Number: 4},
		},
		emails: map[string][]string{"draft": {"a@example.com"}, "final": {"b@example.com"}},
		next:   10,
	}
}

type getter struct{ s *shop }

func (g getter) Execute(_ context.Context, id string) (*quotes.Quote, error) {
	q, ok := g.s.quotes[id]
	if !ok {
		return nil, quotes.ErrQuoteNotFound
	}
	c := *q
	return &c, nil
}

type finaliser struct{ s *shop }

func (f finaliser) Execute(_ context.Context, id string) (*quotes.Quote, error) {
	q, ok := f.s.quotes[id]
	if !ok {
		return nil, quotes.ErrQuoteNotFound
	}
	if !q.IsDraft() {
		return nil, quotes.ErrAlreadyFinal
	}
	q.Number = f.s.next
	f.s.next++
	return q, nil
}

type deleter struct{ s *shop }

func (d deleter) Execute(_ context.Context, id string) error {
	delete(d.s.quotes, id)
	d.s.deleted = append(d.s.deleted, id)
	return nil
}

type docs struct{ s *shop }

func (d docs) DocumentEmail(_ context.Context, _ appdocuments.SendKind, id string) (*appdocuments.DocumentEmail, error) {
	return &appdocuments.DocumentEmail{To: d.s.emails[id], Subject: "Quote " + id, Body: "Hello"}, nil
}

func (d docs) SendDocument(_ context.Context, _ appdocuments.SendKind, id string, in docsend.Request) (*docsend.Send, error) {
	if d.s.quotes[id].IsDraft() {
		return nil, quotes.ErrQuoteIsDraft
	}
	d.s.sent = append(d.s.sent, id+":"+string(in.Method)+":"+in.Subject)
	d.s.keys = append(d.s.keys, in.IdempotencyKey)
	return &docsend.Send{DocumentID: id}, nil
}

func (d docs) QuotePDF(_ context.Context, id string) (*appdocuments.File, error) {
	if id == "bare" {
		return nil, errors.New("cannot draw")
	}
	return &appdocuments.File{Name: "quote-" + id + ".pdf", Data: []byte("%PDF")}, nil
}

func service(s *shop) *quotebulk.Service {
	return quotebulk.New(getter{s}, finaliser{s}, deleter{s}, docs{s}).
		WithClock(func() time.Time { return time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC) })
}

func codes(out []bulk.Outcome) map[string]string {
	m := map[string]string{}
	for _, o := range out {
		m[o.ID] = o.Code()
	}
	return m
}

func TestSend_FinalisesDraftsAndSkipsWhoHasNoAddress(t *testing.T) {
	s := newShop()

	out, err := service(s).Send(context.Background(), []string{"draft", "final", "bare", "gone"}, true, "run-1")

	require.NoError(t, err)
	assert.Equal(t, map[string]string{"draft": "", "final": "", "bare": "BULK_NO_EMAIL", "gone": "QUOTE_NOT_FOUND"}, codes(out))
	assert.Equal(t, []string{"draft:email:Quote draft", "final:email:Quote final"}, s.sent)
	assert.Equal(t, []string{"run-1:draft", "run-1:final"}, s.keys, "one run, one key per quote")
	assert.Equal(t, int64(10), s.quotes["draft"].Number, "made final first")
}

func TestSend_WithoutFinalisingADraftIsReported(t *testing.T) {
	s := newShop()

	out, err := service(s).Send(context.Background(), []string{"draft"}, false, "")

	require.NoError(t, err)
	assert.Equal(t, "QUOTE_IS_DRAFT", out[0].Code())
	assert.Empty(t, s.sent)
}

func TestMarkSent(t *testing.T) {
	s := newShop()

	out, err := service(s).MarkSent(context.Background(), []string{"bare", "draft"}, true, "")

	require.NoError(t, err)
	assert.True(t, out[0].OK() && out[1].OK())
	assert.Equal(t, []string{"bare:manual:", "draft:manual:"}, s.sent)
}

func TestFinalise(t *testing.T) {
	s := newShop()

	out, err := service(s).Finalise(context.Background(), []string{"draft", "final"})

	require.NoError(t, err)
	assert.Equal(t, map[string]string{"draft": "", "final": "QUOTE_ALREADY_FINAL"}, codes(out))
}

func TestDelete_OnlyDrafts(t *testing.T) {
	s := newShop()

	out, err := service(s).Delete(context.Background(), []string{"draft", "final"})

	require.NoError(t, err)
	assert.Equal(t, map[string]string{"draft": "", "final": "BULK_NOT_DRAFT"}, codes(out))
	assert.Equal(t, []string{"draft"}, s.deleted)
}

func TestPDFs(t *testing.T) {
	s := newShop()

	f, out, err := service(s).PDFs(context.Background(), []string{"draft", "bare"})

	require.NoError(t, err)
	require.NotNil(t, f)
	assert.Equal(t, "quotes-2026-12-02.zip", f.Name)
	assert.Equal(t, map[string]string{"draft": "", "bare": "INTERNAL"}, codes(out))

	f, _, err = service(s).PDFs(context.Background(), []string{"bare"})
	require.NoError(t, err)
	assert.Nil(t, f, "none printed: no file")
}

func TestEmptySelectionIsRefused(t *testing.T) {
	_, err := service(newShop()).Send(context.Background(), nil, true, "")
	assert.ErrorIs(t, err, bulk.ErrEmpty)
	_, _, err = service(newShop()).PDFs(context.Background(), []string{" "})
	assert.ErrorIs(t, err, bulk.ErrEmpty)
}
