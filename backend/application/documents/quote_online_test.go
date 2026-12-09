package documents_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	appdocuments "github.com/adirkuhn/commerceos/application/documents"
	appnotifications "github.com/adirkuhn/commerceos/application/notifications"
	appquotes "github.com/adirkuhn/commerceos/application/quotes"
	"github.com/adirkuhn/commerceos/domain/docsend"
	notificationsDomain "github.com/adirkuhn/commerceos/domain/notifications"
	"github.com/adirkuhn/commerceos/domain/quotes"
	"github.com/adirkuhn/commerceos/domain/workflows"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// memOnline keeps quotes' answering in memory and, like the repository,
// shows the answer on the quote read next.
type memOnline struct {
	byQuote map[string]*quotes.Online
	quotes  stubQuotes
}

func (m *memOnline) Online(_ context.Context, id string) (*quotes.Online, error) {
	if o, ok := m.byQuote[id]; ok {
		c := *o
		return &c, nil
	}
	return &quotes.Online{QuoteID: id}, nil
}

func (m *memOnline) SaveOnline(_ context.Context, o *quotes.Online) error {
	c := *o
	m.byQuote[o.QuoteID] = &c
	if q := m.quotes[o.QuoteID]; q != nil {
		q.Answer, q.LinkExpiresAt = o.Answer, o.LinkExpiresAt
	}
	return nil
}

func (m *memOnline) ByTokenHash(ctx context.Context, hash []byte) (*quotes.Online, error) {
	if !tenant.IsSuperAdmin(ctx) {
		return nil, errors.New("looked up without bypassing RLS")
	}
	for _, o := range m.byQuote {
		if bytes.Equal(o.TokenHash, hash) {
			c := *o
			return &c, nil
		}
	}
	return nil, quotes.ErrLinkNotFound
}

type notes struct {
	got []appnotifications.CreateNotificationInput
}

func (n *notes) Execute(_ context.Context, in appnotifications.CreateNotificationInput) (*notificationsDomain.Notification, error) {
	n.got = append(n.got, in)
	return &notificationsDomain.Notification{}, nil
}

type orderer struct {
	got []appquotes.ConvertQuoteInput
	err error
}

func (o *orderer) Execute(_ context.Context, in appquotes.ConvertQuoteInput) (*appquotes.ConvertQuoteResult, error) {
	o.got = append(o.got, in)
	return &appquotes.ConvertQuoteResult{SalesOrderID: "so-9"}, o.err
}

type onlineFixture struct {
	fixture
	online *memOnline
	notes  *notes
	orders *orderer
	quote  *quotes.Quote
	now    *time.Time
}

var warehouse = "wh-1"

func onlineSetup(t *testing.T, settings workflows.QuoteSettings) onlineFixture {
	day := time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC)
	q := &quotes.Quote{ID: "q-7", Number: 7, QuoteDate: day, Customer: &quotes.CustomerRef{ID: "c-1"}, CurrencyCode: "EUR",
		Lines: []quotes.Line{{ProductID: "p-1", SKUID: "s-1", Quantity: 2, UnitPriceMinorUnits: 1210}}}
	qs := stubQuotes{"q-7": q, "q-draft": {ID: "q-draft", QuoteDate: day}}
	now := sendNow
	of := onlineFixture{online: &memOnline{byQuote: map[string]*quotes.Online{}, quotes: qs}, notes: &notes{}, orders: &orderer{}, quote: q, now: &now}
	of.fixture = setup(t, func(d *appdocuments.Deps) {
		d.DB, d.Quotes, d.QuoteSends = looseDB(t), qs, newMemSends()
		d.Workflows = stubWorkflows{{ID: "wf", Name: "Std", IsDefault: true, Quotes: settings}}
		d.QuoteOnline, d.Notifier, d.QuoteOrders, d.OnlineURL = of.online, of.notes, of.orders, "https://shop.example.com/"
		d.Now = func() time.Time { return *of.now }
	})
	return of
}

// looseDB answers any number of transactions, committed or rolled back.
func looseDB(t *testing.T) *gorm.DB {
	t.Helper()
	conn, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { conn.Close() })
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{})
	require.NoError(t, err)
	mock.MatchExpectationsInOrder(false)
	for range 60 {
		mock.ExpectBegin()
		mock.ExpectExec(`SELECT set_config`).WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectCommit()
		mock.ExpectRollback()
	}
	return db
}

var signing = workflows.QuoteSettings{Signing: true, LinkDays: 30}

func shopCtx() context.Context {
	return tenant.WithUserID(tenant.WithTenantID(context.Background(), "t-1"), "user-1")
}

func drawing(t *testing.T) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 80, 30))
	for x := 5; x < 75; x++ {
		img.Set(x, 15, color.Black)
	}
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

var linkPattern = regexp.MustCompile(`https://shop\.example\.com/q/([A-Za-z0-9_-]+)`)

// sendOnline emails q-7 to be answered online and returns its token.
func (f onlineFixture) sendOnline(t *testing.T) string {
	t.Helper()
	_, err := f.svc.SendDocument(shopCtx(), appdocuments.SendQuote, "q-7", docsend.Request{Method: docsend.Email,
		Recipients: []string{"jan@example.com"}, Subject: "Offerte", Body: "Zie {link}", Online: true})
	require.NoError(t, err)
	last := f.mail.sent[len(f.mail.sent)-1]
	m := linkPattern.FindStringSubmatch(last.HTMLBody)
	require.Len(t, m, 2, last.HTMLBody)
	return m[1]
}

func TestSendOnline_EmailCarriesANewLink(t *testing.T) {
	f := onlineSetup(t, signing)

	token := f.sendOnline(t)

	html := f.mail.sent[0].HTMLBody
	assert.Contains(t, html, "<p>Zie https://shop.example.com/q/"+token, "{link} filled in")
	assert.Contains(t, html, "Ver e responder ao orçamento", "a button in the quote's language")
	o := f.online.byQuote["q-7"]
	assert.Equal(t, quotes.HashToken(token), o.TokenHash, "only the hash is kept")
	assert.Equal(t, sendNow.Add(30*24*time.Hour), *o.LinkExpiresAt)
	assert.Equal(t, "t-1", o.TenantID)
	assert.Contains(t, f.outbox.Subjects(), "quotes.quote.link_created")
	for _, e := range f.outbox.Events {
		assert.NotContains(t, fmt.Sprint(e.Payload), token, "the link is not recorded")
	}

	second := f.sendOnline(t)
	assert.NotEqual(t, token, second)
	_, err := f.svc.OpenQuote(context.Background(), token)
	assert.ErrorIs(t, err, quotes.ErrLinkNotFound, "a new send replaces the last link")
}

func TestSendOnline_Refused(t *testing.T) {
	off := onlineSetup(t, workflows.StandardQuoteSettings)
	_, err := off.svc.SendDocument(shopCtx(), appdocuments.SendQuote, "q-7", docsend.Request{Method: docsend.Email,
		Recipients: []string{"jan@example.com"}, Subject: "x", Online: true})
	assert.ErrorIs(t, err, quotes.ErrSigningOff)
	assert.Empty(t, off.mail.sent)

	on := onlineSetup(t, signing)
	_, err = on.svc.SendDocument(shopCtx(), appdocuments.SendQuote, "q-7", docsend.Request{Method: docsend.Manual, Online: true})
	assert.ErrorIs(t, err, docsend.ErrOnlineByEmail)
}

func TestSendOnline_PlannedMakesItsLinkWhenItGoesOut(t *testing.T) {
	f := onlineSetup(t, signing)
	at := sendNow.Add(time.Hour)
	snd, err := f.svc.SendDocument(shopCtx(), appdocuments.SendQuote, "q-7", docsend.Request{Method: docsend.Email,
		Recipients: []string{"jan@example.com"}, Subject: "x", Body: "Hi", ScheduledFor: &at, Online: true})
	require.NoError(t, err)
	assert.Empty(t, f.online.byQuote, "no link yet")
	assert.Empty(t, f.mail.sent)

	*f.now = at
	require.NoError(t, f.svc.SendPlannedDocument(shopCtx(), appdocuments.SendQuote, "q-7", snd.ID))

	require.Len(t, f.mail.sent, 1)
	m := linkPattern.FindStringSubmatch(f.mail.sent[0].HTMLBody)
	require.Len(t, m, 2)
	assert.Equal(t, quotes.HashToken(m[1]), f.online.byQuote["q-7"].TokenHash)
	assert.Equal(t, at.Add(30*24*time.Hour), *f.online.byQuote["q-7"].LinkExpiresAt, "valid from when it went out")
}

func TestQuoteOnlineEmail_FromTheWorkflow(t *testing.T) {
	f := onlineSetup(t, signing)

	got, err := f.svc.QuoteOnlineEmail(shopCtx(), "q-7")

	require.NoError(t, err)
	assert.Equal(t, "Orçamento Q-0007 de Example Shop B.V.", got.Subject)
	assert.Contains(t, got.Body, "orçamento Q-0007 no valor de")
	assert.Equal(t, []string{"billing@example.com"}, got.To)
}

func TestOpenQuote(t *testing.T) {
	f := onlineSetup(t, signing)
	token := f.sendOnline(t)

	got, err := f.svc.OpenQuote(context.Background(), token)

	require.NoError(t, err)
	assert.Equal(t, "Q-0007", got.Document.Number)
	assert.Equal(t, "pt-BR", got.Document.Language)
	assert.True(t, got.Answerable())
	for _, bad := range []string{"", "nope", token + "x"} {
		_, err := f.svc.OpenQuote(context.Background(), bad)
		assert.ErrorIs(t, err, quotes.ErrLinkNotFound)
	}
}

func TestOpenQuote_GoneWhenSigningIsSwitchedOff(t *testing.T) {
	f := onlineSetup(t, signing)
	token := f.sendOnline(t)
	off := setup(t, func(d *appdocuments.Deps) {
		d.DB, d.Quotes, d.QuoteOnline = looseDB(t), f.online.quotes, f.online
		d.Workflows = stubWorkflows{{ID: "wf", IsDefault: true, Quotes: workflows.StandardQuoteSettings}}
		d.Now = func() time.Time { return sendNow }
	})

	_, err := off.svc.OpenQuote(context.Background(), token)
	assert.ErrorIs(t, err, quotes.ErrLinkNotFound)
}

func TestAcceptQuote(t *testing.T) {
	f := onlineSetup(t, signing)
	token := f.sendOnline(t)
	f.mail.sent = nil

	got, err := f.svc.AcceptQuote(context.Background(), token, appdocuments.AnswerInput{Name: "Jan Voorbeeld", Email: "jan@example.com",
		Signature: drawing(t), IP: "192.0.2.1", UserAgent: "test-browser"})

	require.NoError(t, err)
	assert.Equal(t, quotes.StatusAccepted, got.Status)
	assert.False(t, got.Answerable())
	o := f.online.byQuote["q-7"]
	assert.Equal(t, quotes.Accepted, o.Answer)
	assert.Equal(t, "192.0.2.1", o.Customer.IP)

	require.Len(t, f.notes.got, 1)
	assert.Equal(t, notificationsDomain.TypeQuoteAccepted, f.notes.got[0].Type)
	assert.Equal(t, "Q-0007", f.notes.got[0].Params["number"])
	require.Len(t, f.mail.sent, 1, "the shop has no email address here; the customer gets it")
	assert.Equal(t, "jan@example.com", f.mail.sent[0].To)
	assert.Contains(t, f.mail.sent[0].Subject, "Orçamento assinado Q-0007")
	require.Len(t, f.r.doc.Signatures, 1, "the signed PDF")
	assert.Equal(t, "Jan Voorbeeld", f.r.doc.Signatures[0].Name)
	assert.Empty(t, f.orders.got, "no order unless the workflow says so")
	assert.Contains(t, f.outbox.Subjects(), "quotes.quote.accepted")
	for _, e := range f.outbox.Events {
		assert.NotContains(t, fmt.Sprint(e.Payload), "Jan Voorbeeld", "no personal data in events")
		assert.NotContains(t, fmt.Sprint(e.Payload), "192.0.2.1")
	}

	_, err = f.svc.AcceptQuote(context.Background(), token, appdocuments.AnswerInput{Name: "x", Email: "x@example.com", Signature: drawing(t)})
	assert.ErrorIs(t, err, quotes.ErrQuoteAnswered, "answered once")
	_, err = f.svc.RejectQuote(context.Background(), token, "")
	assert.ErrorIs(t, err, quotes.ErrQuoteAnswered)
}

func TestAcceptQuote_RefusedWithoutASignature(t *testing.T) {
	f := onlineSetup(t, signing)
	token := f.sendOnline(t)

	_, err := f.svc.AcceptQuote(context.Background(), token, appdocuments.AnswerInput{Name: "Jan", Email: "jan@example.com", Signature: "data:image/png;base64,"})

	assert.ErrorIs(t, err, quotes.ErrSignature)
	assert.False(t, f.online.byQuote["q-7"].Answered())
}

func TestAcceptQuote_ShopSignatureShowsOnceAccepted(t *testing.T) {
	f := onlineSetup(t, workflows.QuoteSettings{Signing: true, LinkDays: 30, ShopSignsFirst: true})
	_, err := f.svc.SignQuoteAsShop(shopCtx(), "q-7", "Example Shop B.V.", drawing(t))
	require.NoError(t, err)
	_, err = f.svc.QuotePDF(shopCtx(), "q-7")
	require.NoError(t, err)
	assert.Empty(t, f.r.doc.Signatures, "not before the customer signed")
	assert.Equal(t, "user-1", f.online.byQuote["q-7"].Shop.SignedBy)

	token := f.sendOnline(t)
	_, err = f.svc.AcceptQuote(context.Background(), token, appdocuments.AnswerInput{Name: "Jan Voorbeeld", Email: "jan@example.com", Signature: drawing(t)})
	require.NoError(t, err)

	require.Len(t, f.r.doc.Signatures, 2)
	assert.True(t, f.r.doc.Signatures[0].Shop)
	assert.False(t, f.r.doc.Signatures[1].Shop)
}

func TestSignQuoteAsShop_Refused(t *testing.T) {
	f := onlineSetup(t, signing)
	_, err := f.svc.SignQuoteAsShop(shopCtx(), "q-7", "Example Shop", drawing(t))
	assert.ErrorIs(t, err, quotes.ErrShopSignsFirst, "the workflow does not let the shop sign")

	g := onlineSetup(t, workflows.QuoteSettings{Signing: true, LinkDays: 30, ShopSignsFirst: true})
	_, err = g.svc.SignQuoteAsShop(shopCtx(), "q-draft", "Example Shop", drawing(t))
	assert.ErrorIs(t, err, quotes.ErrQuoteIsDraft)
}

func TestAcceptQuote_OrderedWhenTheWorkflowSaysSo(t *testing.T) {
	f := onlineSetup(t, workflows.QuoteSettings{Signing: true, LinkDays: 30, AutoOrder: true, OrderWarehouseID: &warehouse})
	token := f.sendOnline(t)

	_, err := f.svc.AcceptQuote(context.Background(), token, appdocuments.AnswerInput{Name: "Jan Voorbeeld", Email: "jan@example.com", Signature: drawing(t)})

	require.NoError(t, err)
	assert.Equal(t, []appquotes.ConvertQuoteInput{{QuoteID: "q-7", WarehouseID: "wh-1"}}, f.orders.got)
}

func TestAcceptQuote_AFailedOrderIsToldNotFatal(t *testing.T) {
	f := onlineSetup(t, workflows.QuoteSettings{Signing: true, LinkDays: 30, AutoOrder: true, OrderWarehouseID: &warehouse})
	f.orders.err = fmt.Errorf("convertQuote: %w", quotes.ErrLineUnavailable)
	token := f.sendOnline(t)

	_, err := f.svc.AcceptQuote(context.Background(), token, appdocuments.AnswerInput{Name: "Jan Voorbeeld", Email: "jan@example.com", Signature: drawing(t)})

	require.NoError(t, err, "the acceptance stands")
	require.Len(t, f.notes.got, 2)
	assert.Equal(t, notificationsDomain.TypeQuoteOrderFailed, f.notes.got[1].Type)
	assert.Equal(t, "a product on the quote is no longer active", f.notes.got[1].Params["error"])
}

func TestRejectQuote(t *testing.T) {
	f := onlineSetup(t, signing)
	token := f.sendOnline(t)
	f.mail.sent = nil

	got, err := f.svc.RejectQuote(context.Background(), token, " Te duur ")

	require.NoError(t, err)
	assert.Equal(t, quotes.StatusRejected, got.Status)
	assert.Equal(t, "Te duur", f.online.byQuote["q-7"].RejectReason)
	require.Len(t, f.notes.got, 1)
	assert.Equal(t, notificationsDomain.TypeQuoteRejected, f.notes.got[0].Type)
	assert.Empty(t, f.mail.sent)
	for _, e := range f.outbox.Events {
		assert.NotContains(t, fmt.Sprint(e.Payload), "Te duur", "the reason is not recorded")
	}
}

func TestAnswer_RefusedOnceTheOfferRanOut(t *testing.T) {
	f := onlineSetup(t, signing)
	token := f.sendOnline(t)
	until := sendNow.AddDate(0, 0, -1)
	f.quote.ValidUntil = &until

	got, err := f.svc.OpenQuote(context.Background(), token)
	require.NoError(t, err, "still shown")
	assert.False(t, got.Answerable())
	_, err = f.svc.RejectQuote(context.Background(), token, "")
	assert.ErrorIs(t, err, quotes.ErrLinkNotFound)
}

func TestQuoteAnswering(t *testing.T) {
	f := onlineSetup(t, signing)
	f.sendOnline(t)
	f.quote.SentAt = &sendNow

	got, err := f.svc.QuoteAnswering(shopCtx(), "q-7")

	require.NoError(t, err)
	assert.Equal(t, quotes.StatusSent, got.Status)
	assert.True(t, got.Settings.Signing)
	assert.NotNil(t, got.Online.LinkExpiresAt)
}

func TestPreviewQuote(t *testing.T) {
	f := onlineSetup(t, signing)

	got, err := f.svc.PreviewQuote(shopCtx(), "q-7")
	require.NoError(t, err)
	assert.Equal(t, "Q-0007", got.Document.Number)
	assert.True(t, got.Answerable())

	_, err = f.svc.PreviewQuote(shopCtx(), "q-draft")
	assert.ErrorIs(t, err, quotes.ErrQuoteIsDraft)
}
