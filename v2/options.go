//go:build goexperiment.jsonv2

package json

import stdjson "encoding/json/v2"

// Options configures JSON marshaling and unmarshaling.
type Options = stdjson.Options

// JoinOptions combines options, with later settings overriding earlier ones.
func JoinOptions(srcs ...Options) Options { return stdjson.JoinOptions(srcs...) }

// GetOption looks up an option using its setter.
func GetOption[T any](opts Options, setter func(T) Options) (T, bool) {
	return stdjson.GetOption(opts, setter)
}

// DefaultOptionsV2 returns the options for the default v2 behavior.
func DefaultOptionsV2() Options { return stdjson.DefaultOptionsV2() }

// Deterministic requests deterministic marshaling.
func Deterministic(v bool) Options { return stdjson.Deterministic(v) }

// FormatNilMapAsNull controls whether a nil map encodes as JSON null.
func FormatNilMapAsNull(v bool) Options { return stdjson.FormatNilMapAsNull(v) }

// FormatNilSliceAsNull controls whether a nil slice encodes as JSON null.
func FormatNilSliceAsNull(v bool) Options { return stdjson.FormatNilSliceAsNull(v) }

// MatchCaseInsensitiveNames controls relaxed matching of JSON names to struct fields.
func MatchCaseInsensitiveNames(v bool) Options { return stdjson.MatchCaseInsensitiveNames(v) }

// OmitZeroStructFields controls whether zero struct fields are omitted.
func OmitZeroStructFields(v bool) Options { return stdjson.OmitZeroStructFields(v) }

// RejectUnknownMembers controls whether decoding rejects unknown object members.
func RejectUnknownMembers(v bool) Options { return stdjson.RejectUnknownMembers(v) }

// StringifyNumbers controls whether numeric Go values use JSON strings.
func StringifyNumbers(v bool) Options { return stdjson.StringifyNumbers(v) }

// WithMarshalers specifies type-specific marshal functions.
func WithMarshalers(v *Marshalers) Options { return stdjson.WithMarshalers(v) }

// WithUnmarshalers specifies type-specific unmarshal functions.
func WithUnmarshalers(v *Unmarshalers) Options { return stdjson.WithUnmarshalers(v) }
