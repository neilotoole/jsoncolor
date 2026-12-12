//go:build goexperiment.jsonv2

package json

import (
	"bytes"
	"encoding/json/jsontext"
	stdjson "encoding/json/v2"
	"errors"
	"strconv"
	"time"

	"github.com/neilotoole/jsoncolor/internal/colorwriter"
)

type timeMark struct {
	path  jsontext.Pointer
	token []byte
}

// formatTagOptIn lets GetOption query Go 1.27's experimental format support.
type formatTagOptIn struct {
	Options
	enabled bool
}

func (o formatTagOptIn) ExperimentalSupportFormatTag() bool { return o.enabled }

// marshalTimeColors buffers one value while stdlib encodes it. The observer
// records type information for times that reach the built-in time encoder.
func marshalTimeColors(w *ColorWriter, in any, opts []Options) error {
	var buf bytes.Buffer
	enc := jsontext.NewEncoder(&buf, opts...)
	caller, _ := stdjson.GetOption(enc.Options(), stdjson.WithMarshalers)
	marks := make(map[int64]timeMark)
	observe := stdjson.MarshalToFunc(func(active *jsontext.Encoder, stamp time.Time) error {
		if active != enc {
			return errors.ErrUnsupported
		}
		formatsEnabled, _ := stdjson.GetOption(active.Options(), func(enabled bool) Options {
			return formatTagOptIn{enabled: enabled}
		})
		if formatsEnabled {
			// A custom format can produce an empty string that omitempty
			// removes. The next value may then reuse the same offset and path.
			return errors.ErrUnsupported
		}
		kind, count := active.StackIndex(active.StackDepth())
		if kind == jsontext.KindBeginObject && count%2 == 0 {
			return errors.ErrUnsupported // Object names take the Key color.
		}
		path := active.StackPointer()
		if kind == jsontext.KindBeginArray {
			if count > 0 {
				path = path.Parent() // The encoder points at the previous element.
			}
			path = path.AppendToken(strconv.FormatInt(count, 10))
		}
		if token, err := stamp.MarshalJSON(); err == nil {
			marks[active.OutputOffset()] = timeMark{path: path, token: token}
		}
		return errors.ErrUnsupported
	})
	withObserver := stdjson.WithMarshalers(stdjson.JoinMarshalers(caller, observe))
	if err := stdjson.MarshalEncode(enc, in, withObserver); err != nil {
		return err
	}
	// jsontext.Encoder terminates the top-level value with a newline.
	plain := bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
	return colorwriter.WriteTimeColors(w, plain, verifyTimeMarks(plain, marks))
}

// verifyTimeMarks maps observed encoder positions to confirmed string tokens.
// Confirm the token's path and bytes before applying the observed type.
func verifyTimeMarks(plain []byte, marks map[int64]timeMark) map[int]struct{} {
	if len(marks) == 0 {
		return nil
	}
	dec := jsontext.NewDecoder(bytes.NewReader(plain),
		jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true))
	starts := make(map[int]struct{}, len(marks))
	for dec.InputOffset() < int64(len(plain)) {
		offset := dec.InputOffset()
		token, err := dec.ReadToken()
		if err != nil {
			return nil // Use token colors if verification cannot finish.
		}
		mark, ok := marks[offset]
		if !ok || token.Kind() != jsontext.KindString || dec.StackPointer() != mark.path {
			continue
		}
		end := int(dec.InputOffset())
		raw := bytes.TrimLeft(plain[offset:end], ",: \t\r\n")
		if bytes.Equal(raw, mark.token) {
			starts[end-len(raw)] = struct{}{}
		}
	}
	return starts
}
