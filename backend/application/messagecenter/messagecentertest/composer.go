// Package messagecentertest has test doubles for the Message Center's
// ports.
package messagecentertest

import (
	"context"
	"fmt"
	"html"
	"strings"
	"sync"

	"github.com/adirkuhn/commerceos/domain/locale"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
)

// BuiltIn writes an email from the built-in template of a key, as a shop
// with no own template has it, without a database; store_name is "Shop"
// unless the values say otherwise. It records what it was asked.
type BuiltIn struct {
	mu    sync.Mutex
	Asked []Asked
	Err   error
}

// Asked is one Template call.
type Asked struct {
	Key    string
	Lang   locale.Locale
	Values map[string]any
}

func (b *BuiltIn) Template(_ context.Context, key string, lang locale.Locale, values map[string]any) (*mcDomain.DocumentEmail, error) {
	b.mu.Lock()
	b.Asked = append(b.Asked, Asked{Key: key, Lang: lang, Values: values})
	b.mu.Unlock()
	if b.Err != nil {
		return nil, b.Err
	}
	d, ok := mcDomain.DefaultTemplateFor(key, lang)
	if !ok {
		return nil, fmt.Errorf("messagecentertest: no template %s", key)
	}
	data := map[string]any{"store_name": "Shop"}
	for k, v := range values {
		data[k] = v
	}
	plain := func(s string) string { return s }
	return &mcDomain.DocumentEmail{
		Subject:  strings.TrimSpace(mcDomain.Render(d.Template.Subject, data, plain)),
		HTML:     mcDomain.Render(d.Template.Body, data, html.EscapeString),
		Text:     strings.TrimSpace(mcDomain.Render(d.Template.TextBody, data, plain)),
		Language: d.Template.TextLanguage,
	}, nil
}

// Written is message in the built-in frame, as ComposeDocumentEmailUseCase
// writes a text typed by hand.
func (b *BuiltIn) Written(_ context.Context, subject, message string) (*mcDomain.DocumentEmail, error) {
	if b.Err != nil {
		return nil, b.Err
	}
	frame := mcDomain.Render(mcDomain.TextEmailLayout(), map[string]any{"store_name": "Shop"}, html.EscapeString)
	return &mcDomain.DocumentEmail{Subject: strings.TrimSpace(subject), HTML: mcDomain.WithMessage(frame, message, html.EscapeString),
		Text: strings.TrimSpace(message)}, nil
}
