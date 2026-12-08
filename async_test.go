package xlogger_test

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/go-comm/xlogger"
)

func TestAsyncWriterWritesAndFlushes(t *testing.T) {
	var buf bytes.Buffer
	w := xlogger.NewAsyncWriter(xlogger.AsyncConfig{}, &buf)
	defer w.Close()

	if _, err := w.Write([]byte("hello\n")); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if err := w.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	if got := buf.String(); got != "hello\n" {
		t.Fatalf("buf = %q, want %q", got, "hello\n")
	}
}

// trackingWriter records Write calls and whether someone closed it.
type trackingWriter struct {
	mu     sync.Mutex
	buf    bytes.Buffer
	closed bool
}

func (w *trackingWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.Write(p)
}

func (w *trackingWriter) Close() error {
	w.mu.Lock()
	w.closed = true
	w.mu.Unlock()
	return nil
}

func (w *trackingWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.String()
}

func (w *trackingWriter) isClosed() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.closed
}

func TestAsyncWriterCloseDrainsAndLeavesUnderlyingOpen(t *testing.T) {
	tw := &trackingWriter{}
	w := xlogger.NewAsyncWriter(xlogger.AsyncConfig{QueueSize: 8}, tw)
	for i := 0; i < 5; i++ {
		if _, err := w.Write([]byte("x")); err != nil {
			t.Fatalf("Write %d: %v", i, err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if got := tw.String(); got != "xxxxx" {
		t.Fatalf("buf = %q, want %q", got, "xxxxx")
	}
	if tw.isClosed() {
		t.Fatal("AsyncWriter closed the underlying writer")
	}
}

func TestAsyncWriterWriteAfterClose(t *testing.T) {
	w := xlogger.NewAsyncWriter(xlogger.AsyncConfig{}, &bytes.Buffer{})
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if _, err := w.Write([]byte("x")); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("Write after Close error = %v, want %v", err, os.ErrClosed)
	}
}

// blockingWriter blocks on release after signalling started once.
type blockingWriter struct {
	started chan struct{}
	release chan struct{}
	once    sync.Once
	mu      sync.Mutex
	buf     bytes.Buffer
}

func newBlockingWriter() *blockingWriter {
	return &blockingWriter{
		started: make(chan struct{}),
		release: make(chan struct{}),
	}
}

func (w *blockingWriter) Write(p []byte) (int, error) {
	w.once.Do(func() { close(w.started) })
	<-w.release
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.Write(p)
}

func (w *blockingWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.String()
}

func TestAsyncWriterDropsWhenFull(t *testing.T) {
	bw := newBlockingWriter()
	w := xlogger.NewAsyncWriter(xlogger.AsyncConfig{QueueSize: 1}, bw)

	if _, err := w.Write([]byte("1")); err != nil {
		t.Fatalf("first Write: %v", err)
	}
	<-bw.started // the worker is now blocked inside the sink

	if _, err := w.Write([]byte("2")); err != nil {
		t.Fatalf("second Write: %v", err)
	}
	if _, err := w.Write([]byte("3")); err != nil {
		t.Fatalf("third Write: %v", err)
	}
	if got := w.Dropped(); got != 1 {
		t.Fatalf("Dropped = %d, want 1", got)
	}

	close(bw.release)
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if got := bw.String(); got != "12" {
		t.Fatalf("sink = %q, want %q", got, "12")
	}
}

func TestAsyncWriterPreservesOrder(t *testing.T) {
	var buf bytes.Buffer
	w := xlogger.NewAsyncWriter(xlogger.AsyncConfig{QueueSize: 128}, &buf)
	defer w.Close()

	var want strings.Builder
	for i := 0; i < 64; i++ {
		if _, err := fmt.Fprintf(w, "%d\n", i); err != nil {
			t.Fatalf("Write %d: %v", i, err)
		}
		fmt.Fprintf(&want, "%d\n", i)
	}
	if err := w.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	if got := buf.String(); got != want.String() {
		t.Fatalf("buf = %q, want %q", got, want.String())
	}
}

type errorWriter struct{ err error }

func (w errorWriter) Write([]byte) (int, error) { return 0, w.err }

func TestAsyncWriterCloseReturnsWriteError(t *testing.T) {
	boom := errors.New("boom")
	w := xlogger.NewAsyncWriter(xlogger.AsyncConfig{}, errorWriter{boom})
	if _, err := w.Write([]byte("x")); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if err := w.Close(); !errors.Is(err, boom) {
		t.Fatalf("Close error = %v, want %v", err, boom)
	}
	if err := w.Err(); !errors.Is(err, boom) {
		t.Fatalf("Err = %v, want %v", err, boom)
	}
}

func TestAsyncWriterNilWriterDiscards(t *testing.T) {
	w := xlogger.NewAsyncWriter(xlogger.AsyncConfig{}, nil)
	if _, err := w.Write([]byte("x")); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}
