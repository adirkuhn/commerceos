package thumbnail_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appincoming "github.com/adirkuhn/commerceos/application/incoming"
	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/domain/ocr"
	"github.com/adirkuhn/commerceos/infrastructure/thumbnail"
)

// fakeOCR renders every PDF as page, or fails with err.
type fakeOCR struct {
	ocr.Service
	page        []byte
	err         error
	gotPage     int
	gotMaxSide  int
	gotFileType string
}

func (f *fakeOCR) RenderAt(_ context.Context, file ocr.File, page, maxSide int) (ocr.Page, error) {
	f.gotPage, f.gotMaxSide, f.gotFileType = page, maxSide, file.ContentType
	if f.err != nil {
		return ocr.Page{}, f.err
	}
	return ocr.Page{PNG: f.page, Count: 3}, nil
}

func pngOf(t *testing.T, w, h int, c color.Color) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))
	return buf.Bytes()
}

func decodeJPEG(t *testing.T, data []byte) image.Image {
	t.Helper()
	img, err := jpeg.Decode(bytes.NewReader(data))
	require.NoError(t, err, "a JPEG")
	return img
}

func TestMake_ImageIsScaledIntoTheBox(t *testing.T) {
	m := thumbnail.New(&fakeOCR{})

	out, err := m.Make(context.Background(), appincoming.File{ContentType: "image/png", Data: pngOf(t, 1200, 2400, color.Black)})

	require.NoError(t, err)
	b := decodeJPEG(t, out).Bounds()
	assert.Equal(t, thumbnail.MaxHeight, b.Dy(), "a tall receipt fills the height")
	assert.Equal(t, thumbnail.MaxHeight/2, b.Dx())
}

func TestMake_WideImageFillsTheWidth(t *testing.T) {
	m := thumbnail.New(&fakeOCR{})

	out, err := m.Make(context.Background(), appincoming.File{ContentType: "image/png", Data: pngOf(t, 1600, 800, color.Black)})

	require.NoError(t, err)
	b := decodeJPEG(t, out).Bounds()
	assert.Equal(t, thumbnail.Width, b.Dx())
	assert.Equal(t, thumbnail.Width/2, b.Dy())
}

func TestMake_SmallImageIsNotBlownUp(t *testing.T) {
	m := thumbnail.New(&fakeOCR{})

	out, err := m.Make(context.Background(), appincoming.File{ContentType: "image/png", Data: pngOf(t, 100, 50, color.Black)})

	require.NoError(t, err)
	assert.Equal(t, image.Rect(0, 0, 100, 50), decodeJPEG(t, out).Bounds())
}

func TestMake_TransparencyIsWhite(t *testing.T) {
	m := thumbnail.New(&fakeOCR{})

	out, err := m.Make(context.Background(), appincoming.File{ContentType: "image/png", Data: pngOf(t, 40, 40, color.Transparent)})

	require.NoError(t, err)
	r, g, b, _ := decodeJPEG(t, out).At(20, 20).RGBA()
	assert.Greater(t, r>>8, uint32(240))
	assert.Greater(t, g>>8, uint32(240))
	assert.Greater(t, b>>8, uint32(240))
}

func TestMake_PDFFirstPageIsRenderedByTheOCRService(t *testing.T) {
	o := &fakeOCR{page: pngOf(t, 340, 480, color.White)}
	m := thumbnail.New(o)

	out, err := m.Make(context.Background(), appincoming.File{Name: "invoice.pdf", ContentType: "application/pdf", Data: []byte("%PDF-1.4")})

	require.NoError(t, err)
	assert.Equal(t, 1, o.gotPage)
	assert.Equal(t, "application/pdf", o.gotFileType)
	assert.Equal(t, thumbnail.MaxHeight, o.gotMaxSide, "rendered small, not at preview size")
	b := decodeJPEG(t, out).Bounds()
	assert.LessOrEqual(t, b.Dx(), thumbnail.Width)
	assert.LessOrEqual(t, b.Dy(), thumbnail.MaxHeight)
}

func TestMake_PDFWithoutTheOCRServiceIsUnavailable(t *testing.T) {
	m := thumbnail.New(&fakeOCR{err: ocr.ErrUnavailable})

	_, err := m.Make(context.Background(), appincoming.File{ContentType: "application/pdf", Data: []byte("%PDF-1.4")})

	assert.ErrorIs(t, err, incoming.ErrThumbnailUnavailable)
}

func TestMake_UnreadablePDFHasNone(t *testing.T) {
	for _, e := range []error{ocr.ErrUnsupported, ocr.ErrNoPage} {
		m := thumbnail.New(&fakeOCR{err: e})

		_, err := m.Make(context.Background(), appincoming.File{ContentType: "application/pdf", Data: []byte("%PDF-1.4")})

		assert.ErrorIs(t, err, incoming.ErrNoThumbnail)
	}
}

func TestMake_OtherFilesHaveNone(t *testing.T) {
	m := thumbnail.New(&fakeOCR{})

	_, err := m.Make(context.Background(), appincoming.File{ContentType: "application/xml", Data: []byte("<Invoice/>")})
	assert.ErrorIs(t, err, incoming.ErrNoThumbnail)

	_, err = m.Make(context.Background(), appincoming.File{ContentType: "image/png", Data: []byte("not a png")})
	assert.ErrorIs(t, err, incoming.ErrNoThumbnail)
}

func TestMake_HugeImageIsRefusedBeforeDecoding(t *testing.T) {
	// A PNG header claiming 20000 x 20000 pixels, without the pixels.
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, image.NewGray(image.Rect(0, 0, 1, 1))))
	data := buf.Bytes()
	data[16], data[17], data[18], data[19] = 0, 0, 0x4e, 0x20
	data[20], data[21], data[22], data[23] = 0, 0, 0x4e, 0x20
	binary.BigEndian.PutUint32(data[29:33], crc32.ChecksumIEEE(data[12:29]))
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	require.NoError(t, err)
	require.Equal(t, 20000, cfg.Width)
	m := thumbnail.New(&fakeOCR{})

	_, err = m.Make(context.Background(), appincoming.File{ContentType: "image/png", Data: data})

	assert.ErrorIs(t, err, incoming.ErrNoThumbnail)
}
