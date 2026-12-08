package xlogger

import (
	"io"
	"os"
	"sync"
	"time"

	"github.com/go-comm/xlogger/internal/compat"
)

// Adapter is the final sink for log records.
//
// Contract:
//   - msg is the record body. It may contain line breaks internally; the
//     adapter owns framing. TextAdapter appends exactly one '\n' to msg without
//     trimming it, and cuts messages so one complete line fits its configured
//     max buffer size, so callers that want a single-terminated line must not
//     pass a trailing line break;
//   - caller looks like api/handler.go:238, and is an empty string when
//     caller reporting is off;
//   - implementations must be safe for concurrent use.
//
// An Adapter owns no resources and has no lifecycle of its own: it only consumes
// records. Whoever created the sink closes it, so there is no Close here; close
// the writer (for example the RotatingWriter) yourself.
//
// An Adapter is deliberately not an io.Writer: it consumes complete records and
// does no byte-stream buffering. Code that only produces bytes has to frame them
// into records first, for example with Output.
type Adapter interface {
	Output(level Level, caller, msg string) error
}

// defaultAdapter is the fallback used when no sink is configured: stderr.
var defaultAdapter Adapter = NewTextAdapter(os.Stderr)

// TextAdapter writes logs to one io.Writer in the default format:
//
//	2006-01-02 15:04:05 [INFO] api/handler.go:238 message
//
// Combining several destinations is NewTextAdapter's job; a TextAdapter
// itself holds only one writer.
//
// A complete line is capped at TextConfig.MaxBufferSize, except that the
// timestamp, level and caller prefix is never cut; a cut message ends with
// truncatedMarker.
type TextAdapter struct {
	mu            sync.Mutex
	w             io.Writer
	now           func() time.Time
	timeFormat    string
	loc           *time.Location
	maxBufferSize int
	// buf is reused between records; mu already serialises Output, and the
	// io.Writer contract forbids destinations from retaining the slice.
	buf []byte
}

// defaultTimeFormat is the default layout for a log line's timestamp.
const defaultTimeFormat = "2006-01-02 15:04:05"

// defaultMaxBufferSize caps one complete log line when TextConfig does not set
// MaxBufferSize. A single oversized log call must not dominate the sink or the
// line length seen by log collectors.
const defaultMaxBufferSize = 16 << 10

// truncatedMarker replaces the tail of a message cut to fit MaxBufferSize.
const truncatedMarker = "...[truncated]"

// TextConfig controls the timestamp and line size of a TextAdapter.
type TextConfig struct {
	// TimeFormat is a Go time layout; default "2006-01-02 15:04:05".
	TimeFormat string
	// Location decides which time zone the timestamp is rendered in;
	// default is the local time zone.
	Location *time.Location
	// MaxBufferSize caps one complete log line in bytes, including the
	// timestamp, level, caller and trailing newline. Longer messages are cut
	// and end with "...[truncated]". The prefix is never cut, so a value too
	// small to hold it cannot be honoured exactly. Zero or a negative value
	// uses the default (16 KiB).
	MaxBufferSize int
}

// NewTextAdapter wraps one or more io.Writer; several writers are merged
// into one.
//
// Passing nothing, passing nil, or passing only nils discards every log
// record.
//
// The adapter never closes the writers it is given: it did not create them and
// they may be shared, so close them (for example the RotatingWriter) yourself.
// The adapter has no Close of its own; drop the reference when you are done.
func NewTextAdapter(writers ...io.Writer) *TextAdapter {
	return NewTextAdapterWithConfig(TextConfig{}, writers...)
}

// NewTextAdapterWithConfig behaves like NewTextAdapter but lets the caller
// choose the time format, time zone and maximum line size.
func NewTextAdapterWithConfig(cfg TextConfig, writers ...io.Writer) *TextAdapter {
	format := cfg.TimeFormat
	if format == "" {
		format = defaultTimeFormat
	}
	loc := cfg.Location
	if loc == nil {
		loc = time.Local
	}
	maxBufferSize := cfg.MaxBufferSize
	if maxBufferSize <= 0 {
		maxBufferSize = defaultMaxBufferSize
	}
	return &TextAdapter{
		w:             combineWriters(writers),
		now:           time.Now,
		timeFormat:    format,
		loc:           loc,
		maxBufferSize: maxBufferSize,
	}
}

// combineWriters merges several destinations into a single io.Writer.
//
// A single destination is returned as-is; several become a multiWriter. With
// no usable destination it returns compat.Discard (ioutil.Discard before
// go1.16), matching the older NewTextAdapter(nil) behaviour.
func combineWriters(writers []io.Writer) io.Writer {
	kept := make([]io.Writer, 0, len(writers))
	for _, w := range writers {
		if w != nil {
			kept = append(kept, w)
		}
	}
	switch len(kept) {
	case 0:
		return compat.Discard
	case 1:
		return kept[0]
	default:
		return &multiWriter{writers: kept}
	}
}

// Output implements Adapter.
//
// It appends one '\n' to msg as-is; it does not trim or otherwise modify it.
// When a line would exceed the adapter's MaxBufferSize, the message is cut and
// marked with truncatedMarker so the complete line stays within the limit.
func (a *TextAdapter) Output(level Level, caller, msg string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.w == nil {
		return nil
	}

	b := a.buf[:0]
	b = compat.AppendFormat(b, a.nowInLocation(), a.timeFormatOrDefault())
	b = append(b, " ["...)
	b = append(b, level.String()...)
	b = append(b, "] "...)
	if caller != "" {
		b = append(b, caller...)
		b = append(b, ' ')
	}
	b = appendMessage(b, msg, a.maxBufferSize)
	b = append(b, '\n')
	a.buf = b

	_, err := a.w.Write(b)
	return err
}

// appendMessage appends msg to b, keeping b plus the trailing newline the caller
// will add within max bytes. A cut message ends with truncatedMarker; when the
// remaining budget is smaller than the marker, only the marker's prefix is kept.
//
// The cut backs off to a UTF-8 boundary, so the marker never lands in the middle
// of a multi-byte rune.
func appendMessage(b []byte, msg string, max int) []byte {
	budget := max - len(b) - 1 // reserve the trailing '\n'
	if budget < 0 {
		budget = 0
	}
	if len(msg) <= budget {
		return append(b, msg...)
	}
	cut := budget - len(truncatedMarker)
	if cut < 0 {
		cut = 0
	}
	for cut > 0 && msg[cut]&0xC0 == 0x80 {
		cut--
	}
	b = append(b, msg[:cut]...)
	if budget < len(truncatedMarker) {
		return append(b, truncatedMarker[:budget]...)
	}
	return append(b, truncatedMarker...)
}

// timeFormatOrDefault returns the configured layout or the default one.
func (a *TextAdapter) timeFormatOrDefault() string {
	if a.timeFormat == "" {
		return defaultTimeFormat
	}
	return a.timeFormat
}

// nowInLocation returns the current time in the adapter's time zone.
func (a *TextAdapter) nowInLocation() time.Time {
	now := a.now()
	if a.loc != nil {
		now = now.In(a.loc)
	}
	return now
}

// multiWriter sends the same record to several destinations.
type multiWriter struct {
	mu      sync.Mutex
	writers []io.Writer
}

func (w *multiWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(p), writeAll(w.writers, p)
}

// writeAll writes the same bytes to every destination and returns the first
// error.
//
// Unlike io.MultiWriter it keeps writing to later destinations after an early
// one fails, so a single-point failure such as a broken terminal pipe cannot
// take the log file down with it.
func writeAll(writers []io.Writer, p []byte) error {
	var firstErr error
	for _, w := range writers {
		n, err := w.Write(p)
		if err != nil && firstErr == nil {
			firstErr = err
		}
		if n != len(p) && err == nil && firstErr == nil {
			firstErr = io.ErrShortWrite
		}
	}
	return firstErr
}

// DiscardAdapter drops every log record; NewDiscard() is the more direct way
// to get this in tests.
type DiscardAdapter struct{}

// Output implements Adapter.
func (DiscardAdapter) Output(Level, string, string) error { return nil }

// NewDiscard returns a Logger that writes nothing, which suits tests.
func NewDiscard() *Logger {
	return New(DiscardAdapter{})
}
