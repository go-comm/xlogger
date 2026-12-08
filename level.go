// Package xlogger is the project's shared logging facade.
//
// Design goals:
//   - the core only does "level filtering + caller location" and hands complete
//     records to a pluggable Adapter, which owns line framing;
//   - it works with no configuration (writes to stderr), and NewDiscard gives
//     tests a Logger that writes nothing;
//   - every method is safe for concurrent use, and the level or Adapter can be
//     changed while running;
//   - a Fatal record is written and only then does the process exit.
//
// Usage:
//
//	logger := xlogger.New(
//		xlogger.NewTextAdapter(os.Stdout),
//		xlogger.WithLevel(xlogger.ParseLevel(os.Getenv("LOG_LEVEL"))),
//		xlogger.WithCaller(true),
//	)
//	logger.Infof("ready: %s", addr)
package xlogger

import "strings"

// Level is a log level; a larger number means more severe.
type Level int8

const (
	TraceLevel Level = iota
	DebugLevel
	InfoLevel
	WarnLevel
	ErrorLevel
	FatalLevel
)

// String returns the level name used for the [INFO] style tag in a log line.
func (l Level) String() string {
	switch l {
	case TraceLevel:
		return "TRACE"
	case DebugLevel:
		return "DEBUG"
	case InfoLevel:
		return "INFO"
	case WarnLevel:
		return "WARN"
	case ErrorLevel:
		return "ERROR"
	case FatalLevel:
		return "FATAL"
	default:
		return "UNKNOWN"
	}
}

// ParseLevel parses a string into a Level; case and surrounding blanks do not
// matter.
//
// An unrecognised (or empty) string returns def; when no def is given it falls
// back to InfoLevel, so a mistyped environment variable cannot silence every
// log record.
func ParseLevel(s string, def ...Level) Level {
	fallback := InfoLevel
	if len(def) > 0 {
		fallback = def[0]
	}
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "trace":
		return TraceLevel
	case "debug":
		return DebugLevel
	case "info":
		return InfoLevel
	case "warn", "warning":
		return WarnLevel
	case "error":
		return ErrorLevel
	case "fatal":
		return FatalLevel
	default:
		return fallback
	}
}
