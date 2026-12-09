package customfields

import (
	"context"
	"net/mail"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/adirkuhn/commerceos/domain/errs"
)

var (
	ErrInvalidValue  = errs.New("CUSTOM_FIELD_INVALID_VALUE", "this value does not fit the field")
	ErrValueTooLong  = errs.New("CUSTOM_FIELD_VALUE_TOO_LONG", "this value is too long for the field")
	ErrUnknownOption = errs.New("CUSTOM_FIELD_UNKNOWN_OPTION", "pick one of the field's options")
	ErrWrongEntity   = errs.New("CUSTOM_FIELD_WRONG_ENTITY", "this field belongs to another kind of record")
	ErrRecordMissing = errs.New("CUSTOM_FIELD_RECORD_NOT_FOUND", "the record these fields belong to was not found")
	// ErrFixed: an issued invoice, final quote or booked incoming
	// document keeps the values it had.
	ErrFixed = errs.New("CUSTOM_FIELDS_FIXED", "the custom fields of an issued, final or booked document cannot change")
	// ErrRequiredMissing is wrapped with the labels of the fields left
	// empty (see Missing).
	ErrRequiredMissing = errs.NewWithCause("CUSTOM_FIELDS_REQUIRED", "fill in the required custom fields first")
)

// Limits on a value's length, in characters.
const (
	maxShort = 500
	maxLong  = 4000
)

var numberPattern = regexp.MustCompile(`^-?[0-9]{1,15}(\.[0-9]{1,6})?$`)

// Value is a record's value for one field, in the form of the field's
// type: Text for text, long text, select (the option key), url and email;
// Number (a decimal as written, e.g. "12.5"); Date; Bool.
type Value struct {
	DefinitionID string
	Text         *string
	Number       *string
	Date         *time.Time
	Bool         *bool
}

// String is the value as the API carries it: text as is, a number as a
// decimal, a date as YYYY-MM-DD, a boolean as true/false.
func (v Value) String() string {
	switch {
	case v.Text != nil:
		return *v.Text
	case v.Number != nil:
		return *v.Number
	case v.Date != nil:
		return v.Date.Format(time.DateOnly)
	case v.Bool != nil:
		return strconv.FormatBool(*v.Bool)
	}
	return ""
}

// Parse reads raw as a value of d. An empty raw is no value: ok is false.
func Parse(d Definition, raw string) (v Value, ok bool, err error) {
	v.DefinitionID = d.ID
	if d.Type != LongText {
		raw = strings.TrimSpace(raw)
	}
	if strings.TrimSpace(raw) == "" {
		return Value{}, false, nil
	}
	switch d.Type {
	case Text:
		if utf8.RuneCountInString(raw) > maxShort {
			return Value{}, false, ErrValueTooLong
		}
		v.Text = &raw
	case LongText:
		if utf8.RuneCountInString(raw) > maxLong {
			return Value{}, false, ErrValueTooLong
		}
		v.Text = &raw
	case Number:
		n, err := normaliseNumber(raw)
		if err != nil {
			return Value{}, false, err
		}
		v.Number = &n
	case Date:
		t, err := time.Parse(time.DateOnly, raw)
		if err != nil {
			return Value{}, false, ErrInvalidValue
		}
		v.Date = &t
	case Boolean:
		b, err := strconv.ParseBool(raw)
		if err != nil || (raw != "true" && raw != "false") {
			return Value{}, false, ErrInvalidValue
		}
		v.Bool = &b
	case Select:
		found := false
		for _, o := range d.Options {
			found = found || o.Key == raw
		}
		if !found {
			return Value{}, false, ErrUnknownOption
		}
		v.Text = &raw
	case URL:
		if len(raw) > maxShort {
			return Value{}, false, ErrValueTooLong
		}
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return Value{}, false, ErrInvalidValue
		}
		v.Text = &raw
	case Email:
		if len(raw) > maxShort {
			return Value{}, false, ErrValueTooLong
		}
		a, err := mail.ParseAddress(raw)
		if err != nil || a.Address != raw || a.Name != "" {
			return Value{}, false, ErrInvalidValue
		}
		v.Text = &raw
	default:
		return Value{}, false, ErrUnknownType
	}
	return v, true, nil
}

// normaliseNumber keeps a decimal as written, without needless zeros.
func normaliseNumber(raw string) (string, error) {
	raw = strings.ReplaceAll(raw, ",", ".")
	if !numberPattern.MatchString(raw) {
		return "", ErrInvalidValue
	}
	if strings.Contains(raw, ".") {
		raw = strings.TrimRight(strings.TrimRight(raw, "0"), ".")
	}
	neg := strings.HasPrefix(raw, "-")
	digits := strings.TrimLeft(strings.TrimPrefix(raw, "-"), "0")
	if digits == "" || strings.HasPrefix(digits, ".") {
		digits = "0" + digits
	}
	if digits == "0" {
		return "0", nil
	}
	if neg {
		return "-" + digits, nil
	}
	return digits, nil
}

// Display is the value as a reader sees it in lang: a select's option
// label, yes/no words for a boolean, a date as dd-mm-yyyy.
func Display(d Definition, v Value, lang string, yes, no string) string {
	switch {
	case d.Type == Select && v.Text != nil:
		return d.OptionLabel(*v.Text, lang)
	case v.Bool != nil:
		if *v.Bool {
			return yes
		}
		return no
	case v.Date != nil:
		return v.Date.Format("02-01-2006")
	}
	return v.String()
}

// Missing lists the labels (in lang) of the required fields in use among
// defs that values leave empty.
func Missing(defs []Definition, values []Value, lang string) []string {
	have := map[string]bool{}
	for _, v := range values {
		have[v.DefinitionID] = true
	}
	var out []string
	for _, d := range defs {
		if d.Required && !d.Archived() && !have[d.ID] {
			out = append(out, d.Label(lang))
		}
	}
	return out
}

// Repository keeps a shop's definitions and values; every call runs in
// the caller's tenant transaction.
type Repository interface {
	ListDefinitions(ctx context.Context, entity *Entity) ([]Definition, error)
	GetDefinition(ctx context.Context, id string) (*Definition, error)
	CreateDefinition(ctx context.Context, d *Definition) error
	UpdateDefinition(ctx context.Context, d *Definition) error
	// SavePositions stores each definition's Position.
	SavePositions(ctx context.Context, defs []Definition) error
	// UsedOptions is the option keys records picked for a select field;
	// HasValues whether any record filled the field in.
	UsedOptions(ctx context.Context, definitionID string) ([]string, error)
	HasValues(ctx context.Context, definitionID string) (bool, error)
	// Values is the values one record has, for any of its fields.
	Values(ctx context.Context, entity Entity, entityID string) ([]Value, error)
	// ValuesFor is the values of many records of one kind, by record id.
	ValuesFor(ctx context.Context, entity Entity, entityIDs []string) (map[string][]Value, error)
	// SetValues replaces a record's values for the fields named in
	// changed: each set to its value in values, or cleared when absent.
	SetValues(ctx context.Context, entityID string, changed []string, values []Value) error
	// EntityState says whether the record exists and can still change.
	EntityState(ctx context.Context, entity Entity, entityID string) (EntityState, error)
	// SearchText finds the records of entity whose text values contain q.
	SearchText(ctx context.Context, entity Entity, q string, limit int) ([]string, error)
}

// EntityState is whether a record exists and can still change.
type EntityState string

const (
	StateMissing EntityState = "missing"
	StateOpen    EntityState = "open"
	StateFixed   EntityState = "fixed"
)
