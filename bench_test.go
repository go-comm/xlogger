package xlogger

import (
	"testing"

	"github.com/go-comm/xlogger/internal/compat"
)

// Benchmarks keep an eye on the output path: every record should stay at a
// small, fixed number of allocations.

func BenchmarkOutputfDiscard(b *testing.B) {
	l := New(DiscardAdapter{})
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		l.Infof("request handled: id=%d status=200", i)
	}
}

func BenchmarkOutputDiscard(b *testing.B) {
	l := New(DiscardAdapter{})
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		l.Print("request handled: id=", i)
	}
}

func BenchmarkPrintString(b *testing.B) {
	l := New(DiscardAdapter{})
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		l.Print("request handled: path=/api/v1/items status=200")
	}
}

func BenchmarkInfofLiteral(b *testing.B) {
	l := New(DiscardAdapter{})
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		l.Infof("request handled: path=/api/v1/items status=200")
	}
}

// Terminated literals need no extra framing. Infof uses the format fast path and
// stays at zero allocations; Print goes through fmt.Sprint.
func BenchmarkPrintStringTerminated(b *testing.B) {
	l := New(DiscardAdapter{})
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		l.Print("request handled: path=/api/v1/items status=200\n")
	}
}

func BenchmarkInfofLiteralTerminated(b *testing.B) {
	l := New(DiscardAdapter{})
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		l.Infof("request handled: path=/api/v1/items status=200\n")
	}
}

func BenchmarkTextAdapterOutput(b *testing.B) {
	a := NewTextAdapter(compat.Discard)
	msg := "request handled: path=/api/v1/items status=200"
	b.SetBytes(int64(len(msg)))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = a.Output(InfoLevel, "api/handler.go:238", msg)
	}
}
