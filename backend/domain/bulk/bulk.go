// Package bulk is one action run over a selection of documents (quotes,
// orders): the selection, and what was done with each.
package bulk

import (
	"strings"

	"github.com/adirkuhn/commerceos/domain/errs"
)

// Max is how many documents one bulk action handles.
const Max = 200

var (
	ErrEmpty   = errs.New("BULK_EMPTY", "select at least one")
	ErrTooMany = errs.New("BULK_TOO_MANY", "at most 200 can be handled at once")
	// ErrNoEmail: the document has no address to send it to.
	ErrNoEmail = errs.New("BULK_NO_EMAIL", "there is no email address to send it to")
	// ErrNoPDF: none of the selection could be printed.
	ErrNoPDF = errs.New("BULK_NO_PDF", "none of the selected could be printed")
	// ErrNotDraft: a draft-only action was asked for a final document.
	ErrNotDraft = errs.New("BULK_NOT_DRAFT", "only a draft can be handled this way")
)

// IDs is a selection to act on: trimmed, each once, in the order given,
// at most Max.
func IDs(ids []string) ([]string, error) {
	seen := map[string]bool{}
	var out []string
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	switch {
	case len(out) == 0:
		return nil, ErrEmpty
	case len(out) > Max:
		return nil, ErrTooMany
	}
	return out, nil
}

// Outcome is what a bulk action did with one document: done, or why not.
type Outcome struct {
	ID  string
	Err error
}

// OK reports the document was handled.
func (o Outcome) OK() bool { return o.Err == nil }

// Code names why the document was not handled: its error's code, or
// INTERNAL for an error without one; "" when it was.
func (o Outcome) Code() string {
	if o.Err == nil {
		return ""
	}
	if code, _, ok := errs.CodeOf(o.Err); ok {
		return code
	}
	return "INTERNAL"
}

// Each runs do for every document of the selection, keeping its outcome.
func Each(ids []string, do func(id string) error) ([]Outcome, error) {
	ids, err := IDs(ids)
	if err != nil {
		return nil, err
	}
	out := make([]Outcome, len(ids))
	for i, id := range ids {
		out[i] = Outcome{ID: id, Err: do(id)}
	}
	return out, nil
}
