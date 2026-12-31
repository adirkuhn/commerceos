// Package locale is the set of languages CommerceOS speaks: to shoppers
// (a channel's storefront) and to merchants (the admin and theme editor).
// BCP 47 tags, matching the frontends' translation files.
package locale

import (
	"strings"

	"github.com/adirkuhn/commerceos/domain/errs"
)

type Locale string

const (
	English    Locale = "en"
	Portuguese Locale = "pt-BR"
	Dutch      Locale = "nl"
)

var ErrUnsupported = errs.New("LANGUAGE_UNSUPPORTED", "unsupported language")

func (l Locale) Valid() bool {
	switch l {
	case English, Portuguese, Dutch:
		return true
	}
	return false
}

// Resolve validates a requested language, defaulting "" to English.
func Resolve(requested Locale) (Locale, error) {
	if requested == "" {
		return English, nil
	}
	if !requested.Valid() {
		return "", ErrUnsupported
	}
	return requested, nil
}

// OrDefault is the language itself, or English when unset.
func (l Locale) OrDefault() Locale {
	if l == "" {
		return English
	}
	return l
}

// Known is l when CommerceOS speaks it, else "" (unknown): a language
// read from outside (a shop's order, a request) is kept only when valid.
func Known(l Locale) Locale {
	if l.Valid() {
		return l
	}
	return ""
}

// Of is the language CommerceOS speaks for tag, a language read from
// outside in any case or region ("pt", "pt_PT", "nl-BE"); "" when it
// speaks none of it.
func Of(tag string) Locale {
	base, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(strings.ReplaceAll(tag, "_", "-"))), "-")
	switch base {
	case "pt":
		return Portuguese
	case "nl":
		return Dutch
	case "en":
		return English
	}
	return ""
}
