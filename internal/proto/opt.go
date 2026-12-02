package proto

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
)

// Opt is an optional JSON member that remembers whether it was present and
// whether it was null. The spec gives meaning to all three states: an absent
// field keeps a kept value, an empty value clears it, and null is an ordinary
// value (§3.3.1); a snapshot's fields are kept exactly as sent (§2.3).
//
// Use it with the omitzero option, so an unset Opt is left out when encoding.
type Opt[T any] struct {
	Set  bool // the member was present
	Null bool // the member was present and null; V is the zero value
	V    T
}

// Some returns a present, non-null Opt holding v.
func Some[T any](v T) Opt[T] { return Opt[T]{Set: true, V: v} }

// Get returns the value and whether it is present and not null.
func (o Opt[T]) Get() (T, bool) { return o.V, o.Set && !o.Null }

// IsZero reports whether o is absent; omitzero uses it.
func (o Opt[T]) IsZero() bool { return !o.Set }

// UnmarshalJSONFrom implements json.UnmarshalerFrom. It is called only for a
// member that is present.
func (o *Opt[T]) UnmarshalJSONFrom(d *jsontext.Decoder) error {
	*o = Opt[T]{Set: true}
	if d.PeekKind() == 'n' {
		o.Null = true
		_, err := d.ReadToken()
		return err
	}
	return json.UnmarshalDecode(d, &o.V)
}

// MarshalJSONTo implements json.MarshalerTo.
func (o Opt[T]) MarshalJSONTo(e *jsontext.Encoder) error {
	if o.Null || !o.Set {
		return e.WriteToken(jsontext.Null)
	}
	return json.MarshalEncode(e, o.V)
}
