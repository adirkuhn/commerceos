package messagecenter_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appmc "github.com/adirkuhn/commerceos/application/messagecenter"
	"github.com/adirkuhn/commerceos/domain/events"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

type memLook struct {
	l     mcDomain.EmailLook
	saves int
}

func (m *memLook) Get(context.Context) (mcDomain.EmailLook, error) { return m.l, nil }
func (m *memLook) Save(_ context.Context, l mcDomain.EmailLook) error {
	m.l, m.saves = l, m.saves+1
	return nil
}

type memStorage struct {
	names []string
	err   error
}

func (s *memStorage) Save(_ context.Context, tenantID, name string, data io.Reader) (string, error) {
	if s.err != nil {
		return "", s.err
	}
	_, _ = io.ReadAll(data)
	s.names = append(s.names, name)
	return "https://cdn.example/" + tenantID + "/" + name, nil
}

var (
	logoPNG  = append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 32)...)
	logoJPEG = append([]byte("\xff\xd8\xff\xe0\x00\x10JFIF\x00"), make([]byte, 32)...)
)

func newLookUC(t *testing.T, txs int) (*appmc.EmailLookUseCase, *memLook, *memStorage, *eventrecordtest.Outbox, context.Context) {
	repo, storage, outbox := &memLook{}, &memStorage{}, &eventrecordtest.Outbox{}
	return appmc.NewEmailLookUseCase(newMockGormDB(t, txs), repo, storage, outbox), repo, storage, outbox, tenant.AsTenant(context.Background(), "tenant-1")
}

// #387: the colour is saved in lower case and recorded; the same again
// changes nothing; anything but #rrggbb is refused.
func TestEmailLook_color(t *testing.T) {
	uc, repo, _, outbox, ctx := newLookUC(t, 3)

	got, err := uc.Update(ctx, appmc.EmailLookUpdate{Color: "#00A86B"})
	require.NoError(t, err)
	assert.Equal(t, "#00a86b", got.Color)
	require.Len(t, outbox.Events, 1)
	assert.Equal(t, events.EmailLookUpdated.Subject, outbox.Events[0].Subject)
	assert.Equal(t, [2]any{"", "#00a86b"}, outbox.Events[0].Changes()["color"])

	_, err = uc.Update(ctx, appmc.EmailLookUpdate{Color: "#00a86b"})
	require.NoError(t, err)
	assert.Equal(t, 1, repo.saves)

	for _, bad := range []string{"red", "#fff", "#00a86b;x", "url(javascript:x)"} {
		_, err = uc.Update(ctx, appmc.EmailLookUpdate{Color: bad})
		assert.ErrorIs(t, err, mcDomain.ErrBrandColorInvalid, bad)
	}
	assert.Equal(t, 1, repo.saves)
}

// The logo is a PNG or JPG CommerceOS stored itself; its address is the
// one the storage gave, never one a client sent.
func TestEmailLook_logo(t *testing.T) {
	uc, repo, storage, outbox, ctx := newLookUC(t, 3)

	got, err := uc.UploadLogo(ctx, bytes.NewReader(logoPNG))
	require.NoError(t, err)
	require.Len(t, storage.names, 1)
	assert.True(t, strings.HasPrefix(storage.names[0], "message-images/"), storage.names[0])
	assert.True(t, strings.HasSuffix(storage.names[0], ".png"))
	assert.Equal(t, "https://cdn.example/tenant-1/"+storage.names[0], got.LogoURL)
	assert.Equal(t, got.LogoURL, repo.l.LogoURL)
	require.Len(t, outbox.Events, 1)
	assert.Equal(t, [2]any{"", got.LogoURL}, outbox.Events[0].Changes()["logo_url"])

	got, err = uc.UploadLogo(ctx, bytes.NewReader(logoJPEG))
	require.NoError(t, err)
	assert.True(t, strings.HasSuffix(got.LogoURL, ".jpg"))

	got, err = uc.Update(ctx, appmc.EmailLookUpdate{RemoveLogo: true})
	require.NoError(t, err)
	assert.Empty(t, got.LogoURL)
	assert.Len(t, outbox.Events, 3)
}

func TestEmailLook_logoRefused(t *testing.T) {
	uc, repo, storage, _, ctx := newLookUC(t, 0)

	for name, data := range map[string][]byte{
		"webp": append([]byte("RIFF\x00\x00\x00\x00WEBPVP8 "), make([]byte, 32)...),
		"gif":  []byte("GIF89a" + strings.Repeat("\x00", 32)),
		"svg":  []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`),
		"text": []byte("hello"),
	} {
		_, err := uc.UploadLogo(ctx, bytes.NewReader(data))
		assert.ErrorIs(t, err, mcDomain.ErrLogoTypeUnsupported, name)
	}
	_, err := uc.UploadLogo(ctx, bytes.NewReader(append(logoPNG, make([]byte, 1<<20)...)))
	assert.ErrorIs(t, err, mcDomain.ErrLogoTooLarge)
	assert.Empty(t, storage.names)
	assert.Zero(t, repo.saves)
}

func TestEmailLook_storageFailure(t *testing.T) {
	uc, repo, storage, _, ctx := newLookUC(t, 0)
	storage.err = errors.New("bucket down")
	_, err := uc.UploadLogo(ctx, bytes.NewReader(logoPNG))
	assert.ErrorContains(t, err, "bucket down")
	assert.Zero(t, repo.saves)
}
