package messagecenter

import (
	"crypto/sha256"
	"encoding/hex"

	"github.com/adirkuhn/commerceos/domain/locale"
)

// SettlementRefreshKey is the once-per-shop step that gives the packing
// changes templates a shop never edited the words that take the items
// added with a price off the refund (#335) -- recorded as given like a
// default's key. A template it edited keeps its words.
const SettlementRefreshKey = "items-changed-settlement:2026-12"

// previousDefaultTexts are the fingerprints (TextFingerprint) of the
// built-in words a shop got before #335, by default and language: a
// template still holding them was never edited.
var previousDefaultTexts = map[string]map[string]locale.Locale{
	DefaultItemRefunded: {
		"2cc7accdbc9a5be6fb8c9d2d2079bf348f121762ea5d859e88a7f33687510689": locale.English,
		"c8bec72e02a85002615d0e9e336694b973001231ebf4dcad8649effc460ac0c7": locale.Dutch,
		"62cdcb271bed3465a74629017e8cc68ccc90704b53ec30bc7e262856d59a296b": locale.Portuguese,
	},
	DefaultItemReplaced: {
		"05ffe72d676cc2dae98f3a6b8cb2a746c86352833988d4217e2aeee459bd6abb": locale.English,
		"f0e52ea551418dc9bfca3a6b0a283c23107634f3f1e1bb65dbe242739f4bedab": locale.Dutch,
		"57b5af966b4214db550d1e07060c8cd43ecba88e44d33bba64e89e61fea7b4b7": locale.Portuguese,
	},
	DefaultItemsRefundedReplaced: {
		"65e6fc8d2b8a70cbb8728bea6677d8e9af07ac56d4f10dd8840773a088de152b": locale.English,
		"532efe42f59ce41270678c6f8189a8c5c077b6a7767a9326748e8b3139f38dc1": locale.Dutch,
		"f44d68e93082de941d693387830b2b4acea8587e03c0f7740873f0f0ede409ec": locale.Portuguese,
	},
}

// TextFingerprint identifies a template's words (no visual design).
func TextFingerprint(t TemplateText) string {
	sum := sha256.Sum256([]byte(t.Subject + "\x00" + t.Body + "\x00" + t.TextBody))
	return hex.EncodeToString(sum[:])
}

// RefreshedDefaultText is the current built-in words for text when text
// is still the previous built-in words of default key (in that same
// language), so a shop that never edited it gets the new words; false
// when it was edited, has a design of its own or was never replaced.
func RefreshedDefaultText(key string, text TemplateText) (TemplateText, bool) {
	if len(text.Design) > 0 {
		return TemplateText{}, false
	}
	lang, ok := previousDefaultTexts[key][TextFingerprint(text)]
	if !ok {
		return TemplateText{}, false
	}
	current, ok := DefaultTexts(key)[lang]
	return current, ok
}
