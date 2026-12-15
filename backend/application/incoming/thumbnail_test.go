package incoming_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appincoming "github.com/adirkuhn/commerceos/application/incoming"
	"github.com/adirkuhn/commerceos/domain/incoming"
)

var ubl = []byte(`<Invoice xmlns="urn:oasis:names:specification:ubl:schema:xsd:Invoice-2"></Invoice>`)

// memThumbs keeps thumbnails by file hash; a file is in use while one of
// docs' documents has it.
type memThumbs struct {
	docs  *memDocs
	urls  map[string]string
	saves int
	// lose makes the next save find one saved by another request.
	lose bool
}

func (m *memThumbs) Thumbnail(_ context.Context, sha string) (string, bool, error) {
	u, ok := m.urls[sha]
	return u, ok, nil
}

func (m *memThumbs) SaveThumbnail(_ context.Context, sha, url, replacing string) (bool, error) {
	if m.lose {
		m.lose = false
		return false, nil
	}
	if m.urls[sha] != replacing {
		return false, nil
	}
	m.urls[sha] = url
	m.saves++
	return true, nil
}

func (m *memThumbs) ForgetThumbnails(_ context.Context, shas []string) ([]string, error) {
	var out []string
	for _, sha := range shas {
		inUse := false
		for _, d := range m.docs.byID {
			for _, a := range d.Attachments {
				inUse = inUse || a.SHA256 == sha
			}
		}
		if u, ok := m.urls[sha]; ok && !inUse {
			out = append(out, u)
			delete(m.urls, sha)
		}
	}
	return out, nil
}

// fakeMaker draws a file as its name; err fails every call.
type fakeMaker struct {
	made []string
	err  error
}

func (f *fakeMaker) Make(_ context.Context, file appincoming.File) ([]byte, error) {
	if f.err != nil {
		return nil, f.err
	}
	f.made = append(f.made, file.ContentType)
	return []byte("jpeg of " + file.Name), nil
}

type thumbDeps struct {
	deps
	thumbs *memThumbs
	maker  *fakeMaker
}

func newThumbDeps() thumbDeps {
	d := newDeps()
	return thumbDeps{deps: d, thumbs: &memThumbs{docs: d.repo, urls: map[string]string{}}, maker: &fakeMaker{}}
}

func (d thumbDeps) svc(t *testing.T) *appincoming.Service {
	return d.deps.svc(t).WithThumbnails(d.thumbs, d.maker)
}

func (d thumbDeps) upload(t *testing.T, files ...appincoming.Upload) *incoming.Document {
	t.Helper()
	doc, err := d.svc(t).Create(shopCtx(), incoming.PurchaseInvoice, "", files)
	require.NoError(t, err)
	return doc
}

func TestThumbnail_MadeOnceFromTheFirstPictureFileAndKept(t *testing.T) {
	d := newThumbDeps()
	doc := d.upload(t, appincoming.Upload{Name: "invoice.xml", Data: ubl}, appincoming.Upload{Name: "invoice.pdf", Data: pdf})

	got, err := d.svc(t).Thumbnail(shopCtx(), doc.ID)

	require.NoError(t, err)
	assert.Equal(t, "image/jpeg", got.ContentType)
	assert.Equal(t, []byte("jpeg of invoice.pdf"), got.Data, "the XML e-invoice has no picture; the PDF next to it does")
	assert.Equal(t, []string{"application/pdf"}, d.maker.made)
	sha := doc.Attachments[1].SHA256
	require.Contains(t, d.thumbs.urls, sha)
	assert.Equal(t, got.Data, d.files.files[d.thumbs.urls[sha]], "kept in the file storage")

	again, err := d.svc(t).Thumbnail(shopCtx(), doc.ID)

	require.NoError(t, err)
	assert.Equal(t, got.Data, again.Data)
	assert.Len(t, d.maker.made, 1, "the kept thumbnail is read back, not made again")
}

func TestThumbnail_NoneForAnXMLOnlyDocument(t *testing.T) {
	d := newThumbDeps()
	doc := d.upload(t, appincoming.Upload{Name: "invoice.xml", Data: ubl})

	_, err := d.svc(t).Thumbnail(shopCtx(), doc.ID)

	assert.ErrorIs(t, err, incoming.ErrNoThumbnail)
	assert.Empty(t, d.maker.made)
}

func TestThumbnail_NoneWithoutTheService(t *testing.T) {
	d := newThumbDeps()
	doc := d.upload(t, appincoming.Upload{Name: "invoice.pdf", Data: pdf})

	_, err := d.deps.svc(t).Thumbnail(shopCtx(), doc.ID)

	assert.ErrorIs(t, err, incoming.ErrNoThumbnail)
}

func TestThumbnail_UnknownDocumentIsNotFound(t *testing.T) {
	d := newThumbDeps()

	_, err := d.svc(t).Thumbnail(shopCtx(), "doc-404")

	assert.ErrorIs(t, err, incoming.ErrNotFound)
}

func TestThumbnail_MadeAgainWhenTheKeptFileIsGone(t *testing.T) {
	d := newThumbDeps()
	doc := d.upload(t, appincoming.Upload{Name: "invoice.pdf", Data: pdf})
	_, err := d.svc(t).Thumbnail(shopCtx(), doc.ID)
	require.NoError(t, err)
	sha := doc.Attachments[0].SHA256
	lost := d.thumbs.urls[sha]
	delete(d.files.files, lost)

	got, err := d.svc(t).Thumbnail(shopCtx(), doc.ID)

	require.NoError(t, err)
	assert.Equal(t, []byte("jpeg of invoice.pdf"), got.Data)
	assert.Len(t, d.maker.made, 2)
	assert.NotEqual(t, lost, d.thumbs.urls[sha], "the new file takes the lost one's place")
	assert.Equal(t, got.Data, d.files.files[d.thumbs.urls[sha]])
}

func TestThumbnail_AnotherRequestSavedFirst_OwnFileDropped(t *testing.T) {
	d := newThumbDeps()
	doc := d.upload(t, appincoming.Upload{Name: "invoice.pdf", Data: pdf})
	d.thumbs.lose = true
	before := len(d.files.files)

	got, err := d.svc(t).Thumbnail(shopCtx(), doc.ID)

	require.NoError(t, err)
	assert.Equal(t, []byte("jpeg of invoice.pdf"), got.Data, "still answered")
	assert.Len(t, d.files.files, before, "the file it saved is deleted again")
}

func TestThumbnail_MakerFailureKeepsNothing(t *testing.T) {
	d := newThumbDeps()
	doc := d.upload(t, appincoming.Upload{Name: "invoice.pdf", Data: pdf})
	d.maker.err = incoming.ErrThumbnailUnavailable
	before := len(d.files.files)

	_, err := d.svc(t).Thumbnail(shopCtx(), doc.ID)

	assert.ErrorIs(t, err, incoming.ErrThumbnailUnavailable)
	assert.Empty(t, d.thumbs.urls)
	assert.Len(t, d.files.files, before)
}

func TestThumbnail_ForgottenWithTheDocument(t *testing.T) {
	d := newThumbDeps()
	doc := d.upload(t, appincoming.Upload{Name: "invoice.pdf", Data: pdf})
	_, err := d.svc(t).Thumbnail(shopCtx(), doc.ID)
	require.NoError(t, err)
	thumb := d.thumbs.urls[doc.Attachments[0].SHA256]

	require.NoError(t, d.svc(t).Delete(shopCtx(), doc.ID))

	assert.Empty(t, d.thumbs.urls)
	assert.NotContains(t, d.files.files, thumb)
	assert.Contains(t, d.files.deleted, thumb)
}

func TestThumbnail_ForgottenWithTheFile(t *testing.T) {
	d := newThumbDeps()
	doc := d.upload(t, appincoming.Upload{Name: "invoice.pdf", Data: pdf})
	_, err := d.svc(t).Thumbnail(shopCtx(), doc.ID)
	require.NoError(t, err)
	thumb := d.thumbs.urls[doc.Attachments[0].SHA256]

	_, err = d.svc(t).DeleteAttachment(shopCtx(), doc.ID, doc.Attachments[0].ID)

	require.NoError(t, err)
	assert.Empty(t, d.thumbs.urls)
	assert.Contains(t, d.files.deleted, thumb)
}

func TestThumbnail_KeptWhileAnotherDocumentHasTheSameFile(t *testing.T) {
	d := newThumbDeps()
	first := d.upload(t, appincoming.Upload{Name: "invoice.pdf", Data: pdf})
	d.upload(t, appincoming.Upload{Name: "copy.pdf", Data: pdf})
	_, err := d.svc(t).Thumbnail(shopCtx(), first.ID)
	require.NoError(t, err)

	require.NoError(t, d.svc(t).Delete(shopCtx(), first.ID))

	assert.Len(t, d.thumbs.urls, 1, "the other document still shows it")
}
