package api_test

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

// A PUT replaces the whole record. If a property may be left out of a
// PUT body, the handler has to guess whether "left out" means "clear it"
// or "keep it", and the guess has quietly cleared saved data before. So
// every property of a PUT body is required; a value that may be empty is
// marked nullable and sent as null. A partial update is a PATCH.
//
// putOptionalAllowed lists the PUT bodies, or the parts of them (a key
// ending in ": <property prefix>"), that may still leave properties out,
// each with the reason. Keep it short.
var putOptionalAllowed = map[string]string{
	"collections PUT /collections/{collectionId}: product_ids":                        "left out means null, the products stay as they are: an admin tab still on the bundle from before #246 can save during a deploy (#247)",
	"theme PUT /theme-editor/draft/documents/{kind}/{key}":                            "a theme draft is a free-form section tree saved whole as one JSON document; a block's settings are the ones it has",
	"theme PUT /theme-editor/draft/settings":                                          "theme draft settings are saved whole as one JSON document; a setting left out takes the theme's default",
	"integrations PUT /integrations/connections/{id}/bol-product-content/{productId}": "Bol catalogue attributes, saved whole as one document; an attribute left out is not offered to Bol",
	"invoices PUT /invoices/{id}/external":                                            "a multipart upload: a file left out keeps the stored original, drop_file removes it",
	"oms PUT /sales-orders/{id}: billing.":                                            "an address is replaced as a whole as sent",
	"oms PUT /sales-orders/{id}: shipping.":                                           "an address is replaced as a whole as sent",
	"senders PUT /sender-identities/{id}: address.":                                   "an address is replaced as a whole as sent",
	"shipping PUT /shipping/addresses: return_address.":                               "an address is replaced as a whole as sent",
	"shipping PUT /shipping/addresses: sender_address.":                               "an address is replaced as a whole as sent",
	"workflows PUT /invoice-workflows/{id}: ":                                         "per-language texts: a language left out uses the standard text",
}

// allowed says whether the optional property p of the PUT body key is on
// the allowlist, for the whole body or for the part it belongs to.
func allowed(key, p string) bool {
	if _, ok := putOptionalAllowed[key]; ok {
		return true
	}
	for k := range putOptionalAllowed {
		prefix, part, found := strings.Cut(k, ": ")
		if !found || prefix != key {
			continue
		}
		if part == "" {
			if lang := p[strings.LastIndex(p, ".")+1:]; strings.Contains(p, ".") && (lang == "en" || lang == "nl" || lang == "pt-BR") {
				return true
			}
			continue
		}
		if strings.HasPrefix(p, part) {
			return true
		}
	}
	return false
}

func TestPutBodiesRequireEveryProperty(t *testing.T) {
	specs, err := filepath.Glob("*/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if len(specs) == 0 {
		t.Fatal("no OpenAPI specs found")
	}
	var problems []string
	for _, file := range specs {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		loader := openapi3.NewLoader()
		doc, err := loader.LoadFromData(raw)
		if err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		pkg := filepath.Dir(file)
		for path, item := range doc.Paths.Map() {
			op := item.Put
			if op == nil || op.RequestBody == nil || op.RequestBody.Value == nil {
				continue
			}
			for _, media := range op.RequestBody.Value.Content {
				if media.Schema == nil {
					continue
				}
				key := pkg + " PUT " + path
				for _, p := range optionalProps(media.Schema, "", map[*openapi3.Schema]bool{}) {
					if allowed(key, p) {
						continue
					}
					problems = append(problems, key+": "+p)
				}
			}
		}
	}
	sort.Strings(problems)
	if len(problems) > 0 {
		t.Errorf("%d PUT body properties are optional; make them required (nullable when empty is allowed):\n%s",
			len(problems), strings.Join(problems, "\n"))
	}
}

func TestPutOptionalAllowlistHasReasons(t *testing.T) {
	for key, reason := range putOptionalAllowed {
		if strings.TrimSpace(reason) == "" {
			t.Errorf("%s is allowed without a reason", key)
		}
	}
}

// optionalProps lists the properties of an object schema, and of the
// objects nested in it, that are not required. The parts of an allOf
// count as one object: a property one part declares may be required by
// another. Array items are left out: a list in a PUT body is replaced
// item by item as sent, so an item's optional property cannot quietly
// clear a saved one.
func optionalProps(ref *openapi3.SchemaRef, prefix string, seen map[*openapi3.Schema]bool) []string {
	if ref == nil || ref.Value == nil || seen[ref.Value] {
		return nil
	}
	seen[ref.Value] = true
	defer delete(seen, ref.Value)
	props := map[string]*openapi3.SchemaRef{}
	required := map[string]bool{}
	collect(ref.Value, props, required, map[*openapi3.Schema]bool{})
	var out []string
	for name, prop := range props {
		if !required[name] {
			out = append(out, prefix+name)
		}
		out = append(out, optionalProps(prop, prefix+name+".", seen)...)
	}
	return out
}

// collect gathers the properties and required names of s and its allOf
// parts.
func collect(s *openapi3.Schema, props map[string]*openapi3.SchemaRef, required map[string]bool, seen map[*openapi3.Schema]bool) {
	if s == nil || seen[s] {
		return
	}
	seen[s] = true
	for name, p := range s.Properties {
		props[name] = p
	}
	for _, r := range s.Required {
		required[r] = true
	}
	for _, sub := range s.AllOf {
		if sub != nil {
			collect(sub.Value, props, required, seen)
		}
	}
}
