package pms

import (
	"context"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/adirkuhn/commerceos/domain/dedupe"
)

// A product can reach the shop from more than one source: typed in, a web
// shop's catalogue import, a purchase line made into a product. Before a
// source stores a SKU it looks for the same one already here, from any
// source: the same SKU code as codes compare (SKUKey), else the same
// barcode as GTINs compare (GTINKey, only a barcode with a valid check
// digit). Either links the source to the stored SKU. Two products with
// only the same name (NameKey) are for the shop to judge.

// SKUKey is how SKU codes compare: upper-cased, only letters and digits
// ("ab-12" is "AB12"). The database's party_key() is the same, for the
// index codes are looked up by.
func SKUKey(code string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(code) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// GTINKey is a barcode as GTINs compare: an EAN-8, UPC-A (12), EAN-13 or
// GTIN-14 with a valid check digit, written as 14 digits (UPC-A
// 012345678905 and EAN-13 0012345678905 are one). "" for anything else:
// a shop's own code is compared as a SKU code, never as a GTIN. The
// database's gtin_key() writes the 14 digits (without the check).
func GTINKey(barcode string) string {
	s := strings.TrimSpace(barcode)
	switch len(s) {
	case 8, 12, 13, 14:
	default:
		return ""
	}
	sum := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < '0' || c > '9' {
			return ""
		}
		if i == len(s)-1 {
			break
		}
		// Weights 3,1,3,... counted from the digit before the check.
		d := int(c - '0')
		if (len(s)-2-i)%2 == 0 {
			d *= 3
		}
		sum += d
	}
	if (10-sum%10)%10 != int(s[len(s)-1]-'0') {
		return ""
	}
	if strings.Trim(s, "0") == "" {
		return ""
	}
	return strings.Repeat("0", 14-len(s)) + s
}

// NameKey is how product names compare: lower-cased letters and digits
// only. "" for a name too short to tell products apart.
func NameKey(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	if b.Len() < 4 {
		return ""
	}
	return b.String()
}

// SKUCandidate is a SKU a source is about to store.
type SKUCandidate struct {
	SKUCode string
	Barcode string
}

// StoredSKU is a stored SKU as dedupe compares and lists it, with its
// product.
type StoredSKU struct {
	ID          string
	ProductID   string
	ProductName string
	// ProductCreatedAt is when its product was made (read for the list).
	ProductCreatedAt time.Time
	SKUCode          string
	Barcode          string
	// Aliases are the other barcodes it scans by.
	Aliases []string
}

func (s StoredSKU) gtins() []string {
	var out []string
	for _, c := range append([]string{s.Barcode}, s.Aliases...) {
		if k := GTINKey(c); k != "" {
			out = append(out, k)
		}
	}
	return out
}

// SKUKeys are the SKU code and GTIN keys of a batch, for one read of the
// SKUs they may be.
func SKUKeys(in []SKUCandidate) (codes, gtins []string) {
	seenC, seenG := map[string]bool{}, map[string]bool{}
	for _, c := range in {
		if k := SKUKey(c.SKUCode); k != "" && !seenC[k] {
			seenC[k] = true
			codes = append(codes, k)
		}
		if k := GTINKey(c.Barcode); k != "" && !seenG[k] {
			seenG[k] = true
			gtins = append(gtins, k)
		}
	}
	return codes, gtins
}

// MatchExistingSKUs maps the candidates of a batch to the stored SKUs
// they are: the one SKU with the same SKU code key, else the one with the
// same GTIN. A key two stored SKUs share links nothing (the shop merges
// them first). Each stored SKU is matched once per batch.
func MatchExistingSKUs(in []SKUCandidate, stored []StoredSKU) []dedupe.Match {
	byCode, byGTIN := map[string][]string{}, map[string][]string{}
	for _, s := range stored {
		if k := SKUKey(s.SKUCode); k != "" {
			byCode[k] = appendNew(byCode[k], s.ID)
		}
		for _, g := range s.gtins() {
			byGTIN[g] = appendNew(byGTIN[g], s.ID)
		}
	}
	claimed := map[string]bool{}
	var out []dedupe.Match
	for i, c := range in {
		id := ""
		if ids := byCode[SKUKey(c.SKUCode)]; SKUKey(c.SKUCode) != "" && len(ids) == 1 {
			id = ids[0]
		} else if g := GTINKey(c.Barcode); g != "" && len(byGTIN[g]) == 1 {
			id = byGTIN[g][0]
		}
		if id != "" && !claimed[id] {
			claimed[id] = true
			out = append(out, dedupe.Match{Index: i, ID: id})
		}
	}
	return out
}

func appendNew(ids []string, id string) []string {
	for _, x := range ids {
		if x == id {
			return ids
		}
	}
	return append(ids, id)
}

// Why two products may be one.
const (
	ReasonSameSKU     = "same_sku"
	ReasonSameBarcode = "same_barcode"
	ReasonSameName    = "same_name"
)

// ProductPair is two products that may be one. Strong when they share a
// SKU code or barcode; same name alone is weak.
type ProductPair struct {
	KeepID, DropID string
	Reasons        []string
	Strong         bool
}

// maxSameName is how many products may share a name and still be listed
// as pairs: more is a family of products (sizes, colours), not a twin.
const maxSameName = 3

// SuspectedProducts pairs the stored products that may be one: two of
// their SKUs share a SKU code key or a GTIN (strong), or the products
// share a name key (weak; never when more than maxSameName share it).
// Keep is the older product (created is each product's order of
// creation, oldest first).
func SuspectedProducts(skus []StoredSKU, created map[string]int) []ProductPair {
	type key struct{ a, b string }
	reasons := map[key]map[string]bool{}
	add := func(x, y, reason string) {
		if x == y {
			return
		}
		if created[y] < created[x] || (created[y] == created[x] && y < x) {
			x, y = y, x
		}
		k := key{x, y}
		if reasons[k] == nil {
			reasons[k] = map[string]bool{}
		}
		reasons[k][reason] = true
	}
	group := func(keyOf func(StoredSKU) []string, reason string, limit int) {
		by := map[string][]string{}
		for _, s := range skus {
			for _, k := range keyOf(s) {
				if k != "" {
					by[k] = appendNew(by[k], s.ProductID)
				}
			}
		}
		for _, ps := range by {
			if len(ps) < 2 || (limit > 0 && len(ps) > limit) {
				continue
			}
			for i := range ps {
				for j := i + 1; j < len(ps); j++ {
					add(ps[i], ps[j], reason)
				}
			}
		}
	}
	group(func(s StoredSKU) []string { return []string{SKUKey(s.SKUCode)} }, ReasonSameSKU, 0)
	group(StoredSKU.gtins, ReasonSameBarcode, 0)
	group(func(s StoredSKU) []string { return []string{NameKey(s.ProductName)} }, ReasonSameName, maxSameName)
	out := make([]ProductPair, 0, len(reasons))
	order := []string{ReasonSameSKU, ReasonSameBarcode, ReasonSameName}
	for k, rs := range reasons {
		p := ProductPair{KeepID: k.a, DropID: k.b}
		for _, r := range order {
			if rs[r] {
				p.Reasons = append(p.Reasons, r)
			}
		}
		p.Strong = rs[ReasonSameSKU] || rs[ReasonSameBarcode]
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Strong != out[j].Strong {
			return out[i].Strong
		}
		if created[out[i].DropID] != created[out[j].DropID] {
			return created[out[i].DropID] > created[out[j].DropID]
		}
		return out[i].DropID < out[j].DropID
	})
	return out
}

// SuggestSKUPairs matches each SKU of a duplicate product to the existing
// product's SKU it is: the same SKU code key, else the same GTIN. A SKU
// with no such twin is left for the shop to match.
func SuggestSKUPairs(source, target []SKU) []SKUMergePair {
	byCode, byGTIN := map[string]string{}, map[string]string{}
	for _, t := range target {
		if k := SKUKey(t.SKUCode); k != "" {
			byCode[k] = t.ID
		}
		if g := GTINKey(t.Barcode); g != "" {
			byGTIN[g] = t.ID
		} else if t.Barcode != "" {
			byGTIN["raw:"+t.Barcode] = t.ID
		}
	}
	var out []SKUMergePair
	for _, s := range source {
		id := byCode[SKUKey(s.SKUCode)]
		if id == "" || SKUKey(s.SKUCode) == "" {
			id = ""
			if g := GTINKey(s.Barcode); g != "" {
				id = byGTIN[g]
			} else if s.Barcode != "" {
				id = byGTIN["raw:"+s.Barcode]
			}
		}
		if id != "" {
			out = append(out, SKUMergePair{SourceSKUID: s.ID, TargetSKUID: id})
		}
	}
	return out
}

// SKUDedupeStore reads stored SKUs as dedupe compares them. Every call
// runs in the caller's tenant transaction.
type SKUDedupeStore interface {
	// SKUsByKeys are the SKUs whose SKU code key is one of codes, or
	// whose barcode (or a barcode alias) has one of gtins as its 14
	// digits: index scans.
	SKUsByKeys(ctx context.Context, codes, gtins []string) ([]StoredSKU, error)
	// AllSKUs are every SKU, with its product's name and its barcode
	// aliases; created maps each product to its order of creation.
	AllSKUs(ctx context.Context) (skus []StoredSKU, created map[string]int, err error)
	// Channels maps each of the products to the channels (providers) it
	// is listed on.
	Channels(ctx context.Context, productIDs []string) (map[string][]string, error)
}
