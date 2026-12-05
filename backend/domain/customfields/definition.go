// Package customfields holds a shop's own extra fields: what a field is
// (a Definition, on one kind of record) and the value a record has for it.
package customfields

import (
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/adirkuhn/commerceos/domain/errs"
)

// Entity is the kind of record a field belongs to.
type Entity string

const (
	Customer         Entity = "customer"
	Supplier         Entity = "supplier"
	Quote            Entity = "quote"
	SalesOrder       Entity = "sales_order"
	Invoice          Entity = "invoice"
	IncomingDocument Entity = "incoming_document"
)

// Entities lists every kind of record a field can be on.
var Entities = []Entity{Customer, Supplier, Quote, SalesOrder, Invoice, IncomingDocument}

// Valid reports whether e is a known kind of record.
func (e Entity) Valid() bool {
	for _, k := range Entities {
		if e == k {
			return true
		}
	}
	return false
}

// IsDocument reports whether the records are documents that can print a
// field on their PDF.
func (e Entity) IsDocument() bool {
	return e == Quote || e == SalesOrder || e == Invoice
}

// Type is what a field holds.
type Type string

const (
	Text     Type = "text"
	LongText Type = "long_text"
	Number   Type = "number"
	Date     Type = "date"
	Boolean  Type = "boolean"
	Select   Type = "select"
	URL      Type = "url"
	Email    Type = "email"
)

// Types lists every field type.
var Types = []Type{Text, LongText, Number, Date, Boolean, Select, URL, Email}

func (t Type) valid() bool {
	for _, k := range Types {
		if t == k {
			return true
		}
	}
	return false
}

// Languages a label can be given in.
var Languages = []string{"en", "nl", "pt-BR"}

func knownLanguage(l string) bool {
	for _, k := range Languages {
		if l == k {
			return true
		}
	}
	return false
}

// Labels is a field's or option's name per language.
type Labels map[string]string

// In is the label in lang, else in English, else in the first language
// that has one.
func (l Labels) In(lang string) string {
	if s := l[lang]; s != "" {
		return s
	}
	if s := l["en"]; s != "" {
		return s
	}
	for _, k := range Languages {
		if s := l[k]; s != "" {
			return s
		}
	}
	return ""
}

// Option is one choice of a select field; Key is what a value keeps.
type Option struct {
	Key    string
	Labels Labels
}

var (
	ErrNotFound          = errs.New("CUSTOM_FIELD_NOT_FOUND", "custom field not found")
	ErrUnknownEntity     = errs.New("CUSTOM_FIELD_UNKNOWN_ENTITY", "custom fields go on customers, suppliers, quotes, sales orders, invoices or incoming documents")
	ErrInvalidKey        = errs.New("CUSTOM_FIELD_INVALID_KEY", "a field key is 1-40 lower-case letters, digits or underscores, starting with a letter")
	ErrKeyTaken          = errs.New("CUSTOM_FIELD_KEY_TAKEN", "another field on this kind of record already has this key")
	ErrLabelRequired     = errs.New("CUSTOM_FIELD_LABEL_REQUIRED", "a field needs a label")
	ErrInvalidLabel      = errs.New("CUSTOM_FIELD_INVALID_LABEL", "labels are given in en, nl or pt-BR and are at most 80 characters")
	ErrUnknownType       = errs.New("CUSTOM_FIELD_UNKNOWN_TYPE", "unknown field type")
	ErrOptionsRequired   = errs.New("CUSTOM_FIELD_OPTIONS_REQUIRED", "a choice field needs at least one option")
	ErrOptionsNotAllowed = errs.New("CUSTOM_FIELD_OPTIONS_NOT_ALLOWED", "only a choice field has options")
	ErrInvalidOption     = errs.New("CUSTOM_FIELD_INVALID_OPTION", "each option needs a unique key and a label")
	ErrTooManyOptions    = errs.New("CUSTOM_FIELD_TOO_MANY_OPTIONS", "a choice field has at most 100 options")
	ErrTypeFixed         = errs.New("CUSTOM_FIELD_TYPE_FIXED", "a field that has values keeps its type")
	ErrOptionInUse       = errs.New("CUSTOM_FIELD_OPTION_IN_USE", "an option that records have picked cannot be removed")
	ErrNoPDFForEntity    = errs.New("CUSTOM_FIELD_NO_PDF", "only fields on quotes, sales orders and invoices print on a PDF")
	ErrArchived          = errs.New("CUSTOM_FIELD_ARCHIVED", "this field is archived; restore it first")
	ErrAdminOnly         = errs.New("CUSTOM_FIELD_ADMIN_ONLY", "only owners and admins change custom fields")
	ErrReorderMismatch   = errs.New("CUSTOM_FIELD_REORDER_MISMATCH", "the new order must list each field of this kind of record once")
)

var keyPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)

// maxOptions is the most choices a select field has.
const maxOptions = 100

// Input is a definition as typed; Entity and Key are only read on create.
type Input struct {
	Entity    Entity
	Key       string
	Labels    Labels
	Type      Type
	Options   []Option
	Required  bool
	ShowOnPDF bool
}

// Definition is one field of a shop on one kind of record.
type Definition struct {
	ID       string
	TenantID string
	Input
	Position   int
	ArchivedAt *time.Time
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// New checks in and makes a definition placed after the others.
func New(tenantID string, in Input, position int, now time.Time) (*Definition, error) {
	if !in.Entity.Valid() {
		return nil, ErrUnknownEntity
	}
	in.Key = strings.TrimSpace(in.Key)
	if !keyPattern.MatchString(in.Key) {
		return nil, ErrInvalidKey
	}
	clean, err := checkShape(in)
	if err != nil {
		return nil, err
	}
	return &Definition{TenantID: tenantID, Input: clean, Position: position, CreatedAt: now, UpdatedAt: now}, nil
}

// Revise changes the field's labels, type, options and flags. Its record
// kind and key stay. hasValues says records already filled it in: the
// type then stays, and inUse are the option keys they picked, which stay.
func (d *Definition) Revise(in Input, hasValues bool, inUse []string, now time.Time) error {
	in.Entity, in.Key = d.Entity, d.Key
	clean, err := checkShape(in)
	if err != nil {
		return err
	}
	if hasValues && clean.Type != d.Type {
		return ErrTypeFixed
	}
	if clean.Type == Select {
		keep := map[string]bool{}
		for _, o := range clean.Options {
			keep[o.Key] = true
		}
		for _, k := range inUse {
			if !keep[k] {
				return ErrOptionInUse
			}
		}
	}
	d.Input, d.UpdatedAt = clean, now
	return nil
}

// Archived reports whether the field is put away: forms and PDFs leave it
// out, while values stay.
func (d Definition) Archived() bool { return d.ArchivedAt != nil }

// Label is the field's name in lang.
func (d Definition) Label(lang string) string { return d.Labels.In(lang) }

// OptionLabel is the label of the option with key in lang; the key itself
// when no such option is left.
func (d Definition) OptionLabel(key, lang string) string {
	for _, o := range d.Options {
		if o.Key == key {
			return o.Labels.In(lang)
		}
	}
	return key
}

func checkShape(in Input) (Input, error) {
	labels, err := checkLabels(in.Labels, true)
	if err != nil {
		return Input{}, err
	}
	in.Labels = labels
	if !in.Type.valid() {
		return Input{}, ErrUnknownType
	}
	if in.Type == Select {
		if len(in.Options) == 0 {
			return Input{}, ErrOptionsRequired
		}
		if len(in.Options) > maxOptions {
			return Input{}, ErrTooManyOptions
		}
		seen := map[string]bool{}
		opts := make([]Option, len(in.Options))
		for i, o := range in.Options {
			key := strings.TrimSpace(o.Key)
			if !keyPattern.MatchString(key) || seen[key] {
				return Input{}, ErrInvalidOption
			}
			seen[key] = true
			l, err := checkLabels(o.Labels, true)
			if err != nil {
				return Input{}, ErrInvalidOption
			}
			opts[i] = Option{Key: key, Labels: l}
		}
		in.Options = opts
	} else if len(in.Options) > 0 {
		return Input{}, ErrOptionsNotAllowed
	}
	if in.ShowOnPDF && !in.Entity.IsDocument() {
		return Input{}, ErrNoPDFForEntity
	}
	return in, nil
}

// checkLabels trims the labels and drops empty ones; at least one stays
// when required.
func checkLabels(l Labels, required bool) (Labels, error) {
	out := Labels{}
	for lang, s := range l {
		if !knownLanguage(lang) {
			return nil, ErrInvalidLabel
		}
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if utf8.RuneCountInString(s) > 80 {
			return nil, ErrInvalidLabel
		}
		out[lang] = s
	}
	if required && len(out) == 0 {
		return nil, ErrLabelRequired
	}
	return out, nil
}

// Reorder gives defs (all the fields of one kind of record) the order
// ids lists; ids must name each of them once.
func Reorder(defs []Definition, ids []string, now time.Time) ([]Definition, error) {
	if len(ids) != len(defs) {
		return nil, ErrReorderMismatch
	}
	at := map[string]int{}
	for i, id := range ids {
		if _, dup := at[id]; dup {
			return nil, ErrReorderMismatch
		}
		at[id] = i
	}
	out := make([]Definition, len(defs))
	for i, d := range defs {
		p, ok := at[d.ID]
		if !ok {
			return nil, ErrReorderMismatch
		}
		d.Position, d.UpdatedAt = p, now
		out[i] = d
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].Position < out[b].Position })
	return out, nil
}
