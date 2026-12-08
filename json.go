package xlogger

import (
	"io"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/go-comm/xlogger/internal/compat"
)

// defaultJSONTimeFormat is the timestamp layout used when JSONConfig.TimeFormat
// is not set.
const defaultJSONTimeFormat = time.RFC3339Nano

// JSONConfig controls the timestamp and line size of a JSONAdapter.
type JSONConfig struct {
	// TimeFormat is a Go time layout; default time.RFC3339Nano.
	TimeFormat string
	// Location decides which time zone the timestamp is rendered in; default
	// is the local time zone.
	Location *time.Location
	// MaxBufferSize caps one complete JSON line in bytes, including the
	// trailing newline. A longer message is cut inside its JSON string and ends
	// with "...[truncated]"; the time, level and caller fields are never cut.
	// Zero or a negative value uses the default (16 KiB).
	MaxBufferSize int
}

// JSONAdapter writes one JSON object per line:
//
//	{"time":"2006-01-02T15:04:05Z","level":"INFO","caller":"api/handler.go:238","msg":"..."}
//
// caller is omitted when empty. Newlines and other special bytes inside msg are
// escaped, so one record always occupies one physical line.
//
// Like TextAdapter it does not close the writers it is given: it did not create
// them and they may be shared.
type JSONAdapter struct {
	mu            sync.Mutex
	w             io.Writer
	now           func() time.Time
	timeFormat    string
	loc           *time.Location
	maxBufferSize int
	// buf and scratch are reused between records; mu already serialises Output,
	// and the io.Writer contract forbids destinations from retaining the slice.
	buf     []byte
	scratch []byte
}

// NewJSONAdapter wraps one or more io.Writer; several writers are merged into
// one.
//
// Passing nothing, passing nil, or passing only nils discards every log record.
//
// The adapter never closes the writers it is given: it did not create them and
// they may be shared.
func NewJSONAdapter(writers ...io.Writer) *JSONAdapter {
	return NewJSONAdapterWithConfig(JSONConfig{}, writers...)
}

// NewJSONAdapterWithConfig behaves like NewJSONAdapter but lets the caller
// choose the time format, time zone and maximum line size.
func NewJSONAdapterWithConfig(cfg JSONConfig, writers ...io.Writer) *JSONAdapter {
	format := cfg.TimeFormat
	if format == "" {
		format = defaultJSONTimeFormat
	}
	loc := cfg.Location
	if loc == nil {
		loc = time.Local
	}
	maxBufferSize := cfg.MaxBufferSize
	if maxBufferSize <= 0 {
		maxBufferSize = defaultMaxBufferSize
	}
	return &JSONAdapter{
		w:             combineWriters(writers),
		now:           time.Now,
		timeFormat:    format,
		loc:           loc,
		maxBufferSize: maxBufferSize,
	}
}

// Output implements Adapter.
//
// The record is a single JSON object followed by one '\n'. Invalid UTF-8 in
// msg is replaced with U+FFFD, matching encoding/json.
func (a *JSONAdapter) Output(level Level, caller, msg string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.w == nil {
		return nil
	}

	b := a.buf[:0]
	b = append(b, `{"time":`...)
	a.scratch = compat.AppendFormat(a.scratch[:0], a.nowInLocation(), a.timeFormatOrDefault())
	b = appendJSONString(b, compat.BytesToStr(a.scratch))
	b = append(b, `,"level":`...)
	b = appendJSONString(b, level.String())
	if caller != "" {
		b = append(b, `,"caller":`...)
		b = appendJSONString(b, caller)
	}
	b = append(b, `,"msg":`...)
	b = appendJSONMessage(b, msg, a.maxBufferSize-2) // reserve "}\n"
	b = append(b, '}', '\n')
	a.buf = b

	_, err := a.w.Write(b)
	return err
}

// timeFormatOrDefault returns the configured layout or the default one.
func (a *JSONAdapter) timeFormatOrDefault() string {
	if a.timeFormat == "" {
		return defaultJSONTimeFormat
	}
	return a.timeFormat
}

// nowInLocation returns the current time in the adapter's time zone.
func (a *JSONAdapter) nowInLocation() time.Time {
	now := a.now()
	if a.loc != nil {
		now = now.In(a.loc)
	}
	return now
}

// appendJSONMessage appends msg as a JSON string literal, truncating the
// escaped form so that b plus the literal fits within max bytes. A cut message
// ends with truncatedMarker.
func appendJSONMessage(b []byte, msg string, max int) []byte {
	return appendJSONBytesBounded(b, compat.StrToBytes(msg), max)
}

// appendJSONString appends s as a JSON string literal.
func appendJSONString(b []byte, s string) []byte {
	return appendJSONBytes(b, compat.StrToBytes(s))
}

func appendJSONBytes(b, p []byte) []byte {
	b = append(b, '"')
	for i := 0; i < len(p); {
		b, i = appendJSONChar(b, p, i)
	}
	return append(b, '"')
}

// appendJSONBytesBounded is appendJSONBytes with a size limit. It first tries
// to encode the whole string; only when that cannot fit does it rebuild the
// literal with a truncation marker.
func appendJSONBytesBounded(b, p []byte, max int) []byte {
	start := len(b)
	b = append(b, '"')
	i := 0
	for i < len(p) {
		b, i = appendJSONChar(b, p, i)
		if len(b)+1 > max { // no room for the closing quote
			b = b[:start]
			return appendJSONTruncated(b, p, max)
		}
	}
	return append(b, '"')
}

// appendJSONTruncated encodes as much of p as fits, keeps room for
// truncatedMarker and the closing quote, then closes the literal.
func appendJSONTruncated(b, p []byte, max int) []byte {
	b = append(b, '"')
	i := 0
	for i < len(p) {
		mark := len(b)
		b, i = appendJSONChar(b, p, i)
		if len(b)+len(truncatedMarker)+1 > max {
			b = b[:mark]
			break
		}
	}
	room := max - len(b) - 1 // room for the marker, minus the closing quote
	if room < 0 {
		room = 0
	}
	if room > len(truncatedMarker) {
		room = len(truncatedMarker)
	}
	b = append(b, truncatedMarker[:room]...)
	return append(b, '"')
}

// appendJSONChar appends the JSON encoding of the next byte or rune in p and
// returns the index after it. Invalid UTF-8 becomes \ufffd.
func appendJSONChar(b, p []byte, i int) ([]byte, int) {
	c := p[i]
	if c < utf8.RuneSelf {
		switch c {
		case '"', '\\':
			return append(b, '\\', c), i + 1
		case '\b':
			return append(b, '\\', 'b'), i + 1
		case '\f':
			return append(b, '\\', 'f'), i + 1
		case '\n':
			return append(b, '\\', 'n'), i + 1
		case '\r':
			return append(b, '\\', 'r'), i + 1
		case '\t':
			return append(b, '\\', 't'), i + 1
		}
		if c < 0x20 || c == '<' || c == '>' || c == '&' {
			return appendJSONUnicodeEscape(b, rune(c)), i + 1
		}
		return append(b, c), i + 1
	}
	r, size := utf8.DecodeRune(p[i:])
	if r == utf8.RuneError && size == 1 {
		return append(b, `\ufffd`...), i + 1
	}
	if r == '\u2028' || r == '\u2029' {
		return appendJSONUnicodeEscape(b, r), i + size
	}
	return append(b, p[i:i+size]...), i + size
}

// appendJSONUnicodeEscape appends \uXXXX for a BMP rune.
func appendJSONUnicodeEscape(b []byte, r rune) []byte {
	const hex = "0123456789abcdef"
	return append(b, '\\', 'u',
		hex[(r>>12)&0xF],
		hex[(r>>8)&0xF],
		hex[(r>>4)&0xF],
		hex[r&0xF],
	)
}
