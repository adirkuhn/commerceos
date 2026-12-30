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

// RefundTextsRefreshKey is the once-per-shop step that gives the refund
// templates a shop never edited the words that name the refunded item,
// what is left of the order and the credit note (#342).
const RefundTextsRefreshKey = "refund-texts:2026-12"

// TextRefreshKeys are every once-per-shop words refresh, oldest first:
// a shop that has not had one gets the built-in words of every default
// it never edited (RefreshedDefaultText).
var TextRefreshKeys = []string{SettlementRefreshKey, RefundTextsRefreshKey, EmailLookRefreshKey, OutForDeliveryTodayRefreshKey, PickupPointRefreshKey}

// previousDefaultTexts are the fingerprints (TextFingerprint) of the
// built-in words a shop got before they last changed -- #335 for the
// packing changes, #342 for the refunds -- by default and language: a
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
	DefaultRefundIssued: {
		"297fb6484b3d6c228cf0ebae09339c48edfa76976564308d62b745e09b770850": locale.English,
		"6912d89e5d892a96787015e395360d3873798f4bb1aabd50cb33f242ee2ad352": locale.Dutch,
		"b88fb81c0f3adffb314d2bc6a2eae12ecded3243809cafaa23188b5fca05bd42": locale.Portuguese,
	},
	DefaultRefundReview: {
		"a010d41b31a47e54d585b1af01ad51f47c2336b227aa1a461660d377db918127": locale.English,
		"bc7394aa3c690a6782e074135f91c60ff82fedb741ed50dd171a410e9234fa3f": locale.Dutch,
		"b1ba66cd1bbabe1e7a61e7938eb8ee43242361a2cbfd88d9d2459a05bc3d54c4": locale.Portuguese,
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
	fingerprint := TextFingerprint(text)
	lang, ok := previousDefaultTexts[key][fingerprint]
	if !ok {
		lang, ok = customerEmailsBefore387[key][fingerprint]
	}
	if !ok {
		lang, ok = outForDeliveryBefore406[key][fingerprint]
	}
	if !ok {
		lang, ok = pickupReadyBefore407[key][fingerprint]
	}
	if !ok {
		return TemplateText{}, false
	}
	current, ok := DefaultTexts(key)[lang]
	return current, ok
}
