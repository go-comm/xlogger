package xlogger

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// TestTextAdapterConfiguredTime checks that both the time layout and the time
// zone take effect on the log line.
func TestTextAdapterConfiguredTime(t *testing.T) {
	var buf bytes.Buffer
	loc := time.FixedZone("UTC+8", 8*3600)
	adapter := NewTextAdapterWithConfig(TextConfig{
		TimeFormat: "2006-01-02T15:04:05Z07:00",
		Location:   loc,
	}, &buf)
	adapter.now = func() time.Time {
		return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	}

	if err := adapter.Output(InfoLevel, "db/store.go:1", "hello"); err != nil {
		t.Fatalf("Output: %v", err)
	}
	want := "2026-01-02T11:04:05+08:00 [INFO] db/store.go:1 hello\n"
	if got := buf.String(); got != want {
		t.Fatalf("line = %q, want %q", got, want)
	}
}

// TestAppendMessageTruncates checks that a long message is cut to the configured
// size and ends with the marker.
func TestAppendMessageTruncates(t *testing.T) {
	const max = 64
	long := strings.Repeat("x", max+100)
	got := appendMessage(nil, long, max)
	if len(got) != max-1 { // one byte is reserved for the trailing '\n'
		t.Fatalf("len = %d, want %d", len(got), max-1)
	}
	if !strings.HasSuffix(string(got), truncatedMarker) {
		t.Fatalf("message %q does not end with %q", got, truncatedMarker)
	}

	short := "short message"
	if got := string(appendMessage(nil, short, max)); got != short {
		t.Fatalf("short message = %q, want %q", got, short)
	}
}

// TestAppendMessageKeepsUTF8Boundary checks that the cut does not split a
// multi-byte rune.
func TestAppendMessageKeepsUTF8Boundary(t *testing.T) {
	const max = 64
	head := strings.Repeat("a", max-1-len(truncatedMarker)-1)
	msg := head + "中" + strings.Repeat("b", 100)
	got := appendMessage(nil, msg, max)
	if len(got) > max-1 {
		t.Fatalf("len = %d, want <= %d", len(got), max-1)
	}
	if !utf8.Valid(got) {
		t.Fatalf("truncated message is not valid UTF-8: %q", got)
	}
	if !strings.HasSuffix(string(got), truncatedMarker) {
		t.Fatalf("message does not end with %q", truncatedMarker)
	}
}

// TestTextAdapterMaxBufferSize checks that the configured limit applies to the
// complete line, including the prefix and trailing newline.
func TestTextAdapterMaxBufferSize(t *testing.T) {
	const max = 128
	var buf bytes.Buffer
	adapter := NewTextAdapterWithConfig(TextConfig{MaxBufferSize: max}, &buf)

	if err := adapter.Output(InfoLevel, "db/store.go:1", strings.Repeat("x", max*4)); err != nil {
		t.Fatalf("Output: %v", err)
	}
	line := buf.String()
	if len(line) > max {
		t.Fatalf("line length = %d, want <= %d", len(line), max)
	}
	if !strings.HasSuffix(line, truncatedMarker+"\n") {
		t.Fatalf("line = %q, want suffix %q", line, truncatedMarker+"\n")
	}
}

// errorWriter fails every write.
type errorWriter struct{ err error }

func (w errorWriter) Write([]byte) (int, error) { return 0, w.err }

// shortWriter reports success but consumes fewer bytes than it was given.
type shortWriter struct{}

func (shortWriter) Write(p []byte) (int, error) { return len(p) - 1, nil }

// TestWriteAllContinuesAfterError checks that one broken destination does not
// stop the remaining ones, so a broken terminal pipe cannot take the log file
// down with it.
func TestWriteAllContinuesAfterError(t *testing.T) {
	var buf bytes.Buffer
	boom := errors.New("boom")
	got := writeAll([]io.Writer{errorWriter{boom}, &buf}, []byte("line"))
	if !errors.Is(got, boom) {
		t.Fatalf("writeAll error = %v, want %v", got, boom)
	}
	if buf.String() != "line" {
		t.Fatalf("second writer got %q, want %q", buf.String(), "line")
	}
}

// TestWriteAllReportsShortWrite checks that a destination which silently
// consumes only part of the record is reported as io.ErrShortWrite.
func TestWriteAllReportsShortWrite(t *testing.T) {
	if got := writeAll([]io.Writer{shortWriter{}}, []byte("line")); !errors.Is(got, io.ErrShortWrite) {
		t.Fatalf("writeAll error = %v, want %v", got, io.ErrShortWrite)
	}
}

// TestTextAdapterWithoutWritersDiscards checks that a TextAdapter with no
// destinations accepts records without panicking.
func TestTextAdapterWithoutWritersDiscards(t *testing.T) {
	a := NewTextAdapter()
	if err := a.Output(InfoLevel, "", "dropped"); err != nil {
		t.Fatalf("Output: %v", err)
	}
}
