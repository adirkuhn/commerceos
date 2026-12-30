package integrations

import (
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"path"
	"regexp"
	"strings"
)

// WooImagesFingerprint is what a Woo product's images show -- which media,
// in which order, with which alt texts -- as one value (#389): the same
// fingerprint as last sent means nothing to send. The shop's image ids
// and where a media file is stored are not part of it. "" for no images.
func WooImagesFingerprint(images []WooProductImage) string {
	if len(images) == 0 {
		return ""
	}
	h := sha256.New()
	for _, img := range images {
		who := img.MediaID
		if who == "" {
			who = img.URL
		}
		h.Write([]byte(who + "\x00" + img.Alt + "\x00"))
	}
	return hex.EncodeToString(h.Sum(nil))
}

// copySuffix is what WordPress adds to an uploaded file's name: -<n> for
// a name already taken, -scaled for a large original it shrank.
var copySuffix = regexp.MustCompile(`^(-\d+)?(-scaled)?$`)

// WooImageIsFile reports whether the shop's image at src is an upload of
// the media file at mediaURL: the same file name, maybe with WordPress's
// -<n> or -scaled (#389). A resized copy (-300x300) is not the original.
func WooImageIsFile(src, mediaURL string) bool {
	stem := fileStem(mediaURL)
	got := fileStem(src)
	if stem == "" || !strings.HasPrefix(got, stem) {
		return false
	}
	return copySuffix.MatchString(got[len(stem):])
}

// fileStem is the file name in u without its extension; "" none.
func fileStem(u string) string {
	p := u
	if parsed, err := url.Parse(u); err == nil {
		p = parsed.Path
	}
	base := path.Base(p)
	if base == "." || base == "/" {
		return ""
	}
	return strings.TrimSuffix(base, path.Ext(base))
}
