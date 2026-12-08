package xlogger

import (
	"io"
	"os"
	"sync"
	"sync/atomic"

	"github.com/go-comm/xlogger/internal/compat"
)

// defaultAsyncQueueSize is how many records an AsyncWriter buffers when
// AsyncConfig.QueueSize is not set.
const defaultAsyncQueueSize = 256

// maxAsyncReuseBuffer caps the buffers kept by the AsyncWriter pool, so one
// oversized record does not keep its memory for the process lifetime.
const maxAsyncReuseBuffer = 64 << 10

// AsyncConfig configures an AsyncWriter.
type AsyncConfig struct {
	// QueueSize is how many records may wait before Write starts dropping.
	// Zero or a negative value uses the default (256).
	QueueSize int
}

// AsyncWriter decouples log calls from a slow sink.
//
// Write copies the record into a pooled buffer and returns immediately; one
// background goroutine writes the queue to the wrapped io.Writer in order. When
// the queue is full, the record is dropped instead of blocking the caller, and
// Dropped reports how many were lost.
//
// Close drains the queue, stops the worker, and does not close the wrapped
// writer: whoever created that writer still owns it. Call Close or Flush before
// the process exits, because nothing flushes the queue automatically.
type AsyncWriter struct {
	w     io.Writer
	queue chan asyncItem
	stop  chan struct{}
	done  chan struct{}
	wg    sync.WaitGroup

	closeOnce sync.Once
	closed    uint32

	mu      sync.Mutex
	err     error
	dropped uint64
}

// asyncItem is one queued record, or a flush barrier when ack is not nil.
type asyncItem struct {
	buf *asyncBuffer
	ack chan struct{}
}

// asyncBuffer is a pooled scratch buffer.
type asyncBuffer struct{ b []byte }

var asyncBufferPool = sync.Pool{
	New: func() interface{} { return &asyncBuffer{b: make([]byte, 0, 512)} },
}

// NewAsyncWriter wraps w with an asynchronous queue. A nil w discards records.
func NewAsyncWriter(cfg AsyncConfig, w io.Writer) *AsyncWriter {
	if w == nil {
		w = compat.Discard
	}
	size := cfg.QueueSize
	if size <= 0 {
		size = defaultAsyncQueueSize
	}
	a := &AsyncWriter{
		w:     w,
		queue: make(chan asyncItem, size),
		stop:  make(chan struct{}),
		done:  make(chan struct{}),
	}
	a.wg.Add(1)
	go a.run()
	return a
}

// Write implements io.Writer.
//
// It never blocks: if the queue is full, the record is dropped and counted by
// Dropped. It returns len(p) in both cases, so a dropped record does not look
// like a short write to the caller.
func (a *AsyncWriter) Write(p []byte) (int, error) {
	if atomic.LoadUint32(&a.closed) != 0 {
		return 0, os.ErrClosed
	}
	buf := acquireAsyncBuffer(len(p))
	copy(buf.b, p)
	select {
	case a.queue <- asyncItem{buf: buf}:
		return len(p), nil
	default:
		releaseAsyncBuffer(buf)
		atomic.AddUint64(&a.dropped, 1)
		return len(p), nil
	}
}

// Flush waits until every record queued before the call has been written.
//
// It may block while the sink is slow; it is meant for shutdown or for Fatal,
// not for the logging hot path.
func (a *AsyncWriter) Flush() error {
	if atomic.LoadUint32(&a.closed) != 0 {
		return a.Err()
	}
	ack := make(chan struct{})
	select {
	case a.queue <- asyncItem{ack: ack}:
	case <-a.done:
		return a.Err()
	}
	select {
	case <-ack:
		return a.Err()
	case <-a.done:
		return a.Err()
	}
}

// Close drains the queue, stops the worker, and returns the first write error.
// It does not close the wrapped writer and may be called repeatedly.
func (a *AsyncWriter) Close() error {
	a.closeOnce.Do(func() {
		atomic.StoreUint32(&a.closed, 1)
		close(a.stop)
		a.wg.Wait()
	})
	return a.Err()
}

// Dropped reports how many records were dropped because the queue was full.
func (a *AsyncWriter) Dropped() uint64 {
	return atomic.LoadUint64(&a.dropped)
}

// Err returns the first error the background writer saw.
func (a *AsyncWriter) Err() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.err
}

func (a *AsyncWriter) setErr(err error) {
	a.mu.Lock()
	if a.err == nil {
		a.err = err
	}
	a.mu.Unlock()
}

func (a *AsyncWriter) run() {
	defer a.wg.Done()
	defer close(a.done)
	for {
		select {
		case item := <-a.queue:
			a.handle(item)
		case <-a.stop:
			a.drain()
			return
		}
	}
}

func (a *AsyncWriter) drain() {
	for {
		select {
		case item := <-a.queue:
			a.handle(item)
		default:
			return
		}
	}
}

func (a *AsyncWriter) handle(item asyncItem) {
	if item.ack != nil {
		close(item.ack)
		return
	}
	if _, err := a.w.Write(item.buf.b); err != nil {
		a.setErr(err)
	}
	releaseAsyncBuffer(item.buf)
}

func acquireAsyncBuffer(n int) *asyncBuffer {
	buf := asyncBufferPool.Get().(*asyncBuffer)
	if cap(buf.b) < n {
		buf.b = make([]byte, n)
	} else {
		buf.b = buf.b[:n]
	}
	return buf
}

func releaseAsyncBuffer(buf *asyncBuffer) {
	if cap(buf.b) > maxAsyncReuseBuffer {
		return
	}
	buf.b = buf.b[:0]
	asyncBufferPool.Put(buf)
}
