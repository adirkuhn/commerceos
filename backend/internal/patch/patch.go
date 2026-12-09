// Package patch carries the fields of a partial update (a PATCH). A field
// the request left out keeps its saved value; only the fields the request
// names are changed. For a field that may be empty, T is a pointer and an
// explicit JSON null sets it to nil.
package patch

import (
	"encoding/json"
	"fmt"
)

// Field is one field of a partial update: Set says the request named it,
// Value is what it was set to.
type Field[T any] struct {
	Set   bool
	Value T
}

// Of returns a field that was set to v.
func Of[T any](v T) Field[T] { return Field[T]{Set: true, Value: v} }

// Apply writes the field's value into dst when the request named it.
func (f Field[T]) Apply(dst *T) {
	if f.Set {
		*dst = f.Value
	}
}

// Or returns the field's value when the request named it, else keep.
func (f Field[T]) Or(keep T) T {
	if f.Set {
		return f.Value
	}
	return keep
}

// Keys reads a JSON object body and returns its top-level keys with their
// raw values, so a handler can tell "left out" from "sent as null".
func Keys(body []byte) (map[string]json.RawMessage, error) {
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(body, &keys); err != nil {
		return nil, fmt.Errorf("patch: body is not a JSON object: %w", err)
	}
	if keys == nil {
		return nil, fmt.Errorf("patch: body is not a JSON object")
	}
	return keys, nil
}

// From returns the field named key: unset when the body left it out,
// else set to v (the value the handler already decoded for that key).
func From[T any](keys map[string]json.RawMessage, key string, v T) Field[T] {
	if _, ok := keys[key]; !ok {
		return Field[T]{}
	}
	return Of(v)
}
