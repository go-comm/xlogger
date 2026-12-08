package xlogger

import (
	"fmt"
	"os"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
)

// Default returns the process-wide Logger, which writes to stderr.
//
// Treat it only as the fallback for components that were not injected with a
// logger. A service entry point should build and inject its own Logger, or
// replace the default one with SetDefault, so that the level, the output
// destination and caller reporting are controlled in one place.
func Default() *Logger {
	return defaultLogger.Load().(*Logger)
}

// SetDefault replaces the process-wide Logger and affects Default() plus every
// package-level logging function.
//
// Passing nil restores the built-in instance that writes to stderr. A service
// entry point usually calls this once, after building its file-backed Logger,
// so that components which forgot to take an injected logger write to the same
// place.
func SetDefault(l *Logger) {
	if l == nil {
		l = New(nil)
	}
	defaultLogger.Store(l)
}

var defaultLogger atomic.Value

func init() {
	SetDefault(New(NewTextAdapter(os.Stderr)))
}

// Logger is a thread-safe logging facade. New builds one that logs at
// InfoLevel; an uninitialised Logger logs at TraceLevel.
type Logger struct {
	mu      sync.RWMutex
	level   Level
	adapter Adapter
	caller  bool
	exit    func(int)
}

// Option adjusts a Logger at construction time.
type Option func(*Logger)

// WithLevel sets the minimum level that is written out; records with a level
// number at or above it survive.
func WithLevel(level Level) Option {
	return func(l *Logger) { l.level = level }
}

// WithAdapter sets the output adapter; nil keeps the default stderr adapter.
func WithAdapter(adapter Adapter) Option {
	return func(l *Logger) { l.adapter = adapter }
}

// WithCaller controls whether records carry a caller such as
// api/handler.go:238.
func WithCaller(enabled bool) Option {
	return func(l *Logger) { l.caller = enabled }
}

// WithExitFunc replaces the exit function used by the Fatal family; mainly
// useful in tests.
func WithExitFunc(exit func(int)) Option {
	return func(l *Logger) { l.exit = exit }
}

// New builds a Logger. A nil adapter writes to stderr.
func New(adapter Adapter, opts ...Option) *Logger {
	l := &Logger{
		level:   InfoLevel,
		adapter: adapter,
		exit:    os.Exit,
	}
	for _, opt := range opts {
		opt(l)
	}
	return l
}

// SetLevel changes the minimum level at runtime and returns the Logger so
// calls can be chained.
func (l *Logger) SetLevel(level Level) *Logger {
	l.mu.Lock()
	l.level = level
	l.mu.Unlock()
	return l
}

// Level returns the current minimum level.
func (l *Logger) Level() Level {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.level
}

// SetAdapter replaces the output adapter at runtime.
func (l *Logger) SetAdapter(adapter Adapter) *Logger {
	l.mu.Lock()
	l.adapter = adapter
	l.mu.Unlock()
	return l
}

// Adapter returns the current adapter, or the default stderr adapter when none
// was set.
func (l *Logger) Adapter() Adapter {
	l.mu.RLock()
	defer l.mu.RUnlock()
	if l.adapter == nil {
		return defaultAdapter
	}
	return l.adapter
}

// SetCaller turns caller information on or off at runtime.
func (l *Logger) SetCaller(enabled bool) *Logger {
	l.mu.Lock()
	l.caller = enabled
	l.mu.Unlock()
	return l
}

// Caller reports whether caller information is attached.
func (l *Logger) Caller() bool {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.caller
}

// Enabled reports whether a level would currently be written.
func (l *Logger) Enabled(level Level) bool {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return level >= l.level
}

// snapshot reads the current configuration once, so the output path does not
// have to lock repeatedly.
func (l *Logger) snapshot() (Level, Adapter, bool) {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.level, l.adapter, l.caller
}

// sprintf formats only when there are arguments. With none, the format string
// is used as the record itself, so a literal '%' does not produce the standard
// library's "%!(NOVERB)" diagnostics. For the same reason an escape such as
// "100%%" is kept as written instead of being reduced to "100%".
func sprintf(format string, v ...interface{}) string {
	if len(v) == 0 {
		return format
	}
	return fmt.Sprintf(format, v...)
}

// sprint formats operands the way fmt.Sprint does: no trailing newline, and a
// blank only between operands when neither is a string. The adapter adds the
// line terminator.
func sprint(v ...interface{}) string {
	return fmt.Sprint(v...)
}

// Outputf writes a formatted record at the given level.
//
// calldepth selects the caller and follows runtime.Caller semantics: 0 is
// Outputf's own caller, 1 is one frame above that. Frames belonging to xlogger,
// to runtime and to third-party libraries (module cache / vendor) are skipped
// automatically, so a wrapper function can use this as a general low-level
// output entry point.
//
// The level is checked before formatting: a filtered record never runs
// fmt.Sprintf, and its arguments do not escape to the heap by being passed to
// fmt.
func (l *Logger) Outputf(calldepth int, level Level, format string, v ...interface{}) {
	minLevel, adapter, reportCaller := l.snapshot()
	if level < minLevel {
		return
	}
	if adapter == nil {
		adapter = defaultAdapter
	}
	caller := ""
	if reportCaller {
		caller = callerAt(calldepth + 1)
	}
	// A failed log write has no sensible recovery: do not let it reach the
	// business code, and do not log about it either.
	_ = adapter.Output(level, caller, sprintf(format, v...))
}

// Output writes an unformatted record at the given level. Operands are joined
// the way fmt.Sprint joins them: no trailing newline, and a blank only between
// operands when neither is a string. The adapter, not Logger, adds the
// terminator.
//
// calldepth works as in Outputf: 0 is Output's own caller, 1 is one frame above
// that.
func (l *Logger) Output(calldepth int, level Level, v ...interface{}) {
	minLevel, adapter, reportCaller := l.snapshot()
	if level < minLevel {
		return
	}
	if adapter == nil {
		adapter = defaultAdapter
	}
	caller := ""
	if reportCaller {
		caller = callerAt(calldepth + 1)
	}
	// A failed log write has no sensible recovery: do not let it reach the
	// business code, and do not log about it either.
	_ = adapter.Output(level, caller, sprint(v...))
}

func (l *Logger) exitNow() {
	l.mu.RLock()
	exit := l.exit
	l.mu.RUnlock()
	if exit == nil {
		exit = os.Exit
	}
	exit(1)
}

// callerAt returns the first frame on the call stack that belongs to neither
// xlogger, runtime, nor a third-party library.
//
// calldepth follows runtime.Caller: 0 is callerAt's own caller. A third-party
// library's logging callback (such as dbx.SetLogger) inserts several frames
// between the business code and the callback; skipping them by file path lets
// the caller point back at the business code that really started the call.
//
// noinline keeps calldepth accurate even when frames disappear or multiply
// because of inlining.
//
//go:noinline
func callerAt(calldepth int) string {
	var pcs [32]uintptr
	n := runtime.Callers(calldepth+2, pcs[:])
	return firstCaller(pcs[:n])
}

// firstCaller returns the first business frame among the program counters that
// were already collected.
func firstCaller(pcs []uintptr) string {
	frames := runtime.CallersFrames(pcs)
	for {
		frame, more := frames.Next()
		// An empty iterator yields a zero Frame; without this guard the loop
		// would report a bogus ":0" location instead of no caller.
		if frame.PC == 0 {
			return ""
		}
		if !skipFrame(frame.Function, frame.File) {
			return shortCaller(frame.File, frame.Line)
		}
		if !more {
			return ""
		}
	}
}

// skipFrame reports whether a frame belongs to the logging library, the
// runtime, or a third-party library.
func skipFrame(fn, file string) bool {
	if strings.HasPrefix(fn, pkgPrefix) || strings.HasPrefix(fn, "runtime.") {
		return true
	}
	return thirdPartyFile(file)
}

// thirdPartyFile reports whether a file lives in the Go module cache or a
// vendor directory.
//
// Caller location only cares about the project's own code: wrapper layers from
// third-party libraries (dbx, xhttp, ...) should not show up in the log header.
// Deciding by file path is independent of any particular library and needs no
// configuration from the caller. Dependencies locally replaced with a working
// copy are not skipped, because they are readable project code.
func thirdPartyFile(file string) bool {
	file = strings.ReplaceAll(file, "\\", "/")
	return strings.Contains(file, "/pkg/mod/") || strings.Contains(file, "/vendor/")
}

// pkgPrefix is the common prefix of every function in xlogger, used to skip the
// library's own frames. It is derived from the package path of a type, so
// caller location keeps working after the module is renamed.
var pkgPrefix = reflect.TypeOf(Logger{}).PkgPath() + "."

// shortCaller keeps only the last two path segments, so a log line does not
// carry a full absolute path.
func shortCaller(file string, line int) string {
	file = strings.ReplaceAll(file, "\\", "/")
	parts := strings.Split(file, "/")
	if len(parts) >= 2 {
		return fmt.Sprintf("%s/%s:%d", parts[len(parts)-2], parts[len(parts)-1], line)
	}
	return fmt.Sprintf("%s:%d", file, line)
}

// --- Logger methods ---------------------------------------------------------

func (l *Logger) Tracef(format string, v ...interface{}) { l.Outputf(0, TraceLevel, format, v...) }

func (l *Logger) Debugf(format string, v ...interface{}) { l.Outputf(0, DebugLevel, format, v...) }

func (l *Logger) Infof(format string, v ...interface{}) { l.Outputf(0, InfoLevel, format, v...) }

func (l *Logger) Warnf(format string, v ...interface{}) { l.Outputf(0, WarnLevel, format, v...) }

func (l *Logger) Errorf(format string, v ...interface{}) { l.Outputf(0, ErrorLevel, format, v...) }

func (l *Logger) Fatalf(format string, v ...interface{}) {
	l.Outputf(0, FatalLevel, format, v...)
	l.exitNow()
}

func (l *Logger) Trace(v ...interface{}) { l.Output(0, TraceLevel, v...) }

func (l *Logger) Debug(v ...interface{}) { l.Output(0, DebugLevel, v...) }

func (l *Logger) Info(v ...interface{}) { l.Output(0, InfoLevel, v...) }

func (l *Logger) Warn(v ...interface{}) { l.Output(0, WarnLevel, v...) }

func (l *Logger) Error(v ...interface{}) { l.Output(0, ErrorLevel, v...) }

func (l *Logger) Fatal(v ...interface{}) {
	l.Output(0, FatalLevel, v...)
	l.exitNow()
}

// Print writes at Info level, keeping the call style of the standard library's
// log package.
func (l *Logger) Print(v ...interface{}) { l.Output(0, InfoLevel, v...) }

// Printf writes a formatted record at Info level, keeping the call style of the
// standard library's log package.
func (l *Logger) Printf(format string, v ...interface{}) { l.Outputf(0, InfoLevel, format, v...) }

// --- Package-level functions: they act on Default() ------------------------

// Outputf is Outputf on Default(). calldepth counts the caller as 0, so it adds
// one internally to cancel this wrapper function's own frame.
func Outputf(calldepth int, level Level, format string, v ...interface{}) {
	Default().Outputf(calldepth+1, level, format, v...)
}

// Output is Output on Default(). calldepth counts the caller as 0, so it adds
// one internally to cancel this wrapper function's own frame.
func Output(calldepth int, level Level, v ...interface{}) {
	Default().Output(calldepth+1, level, v...)
}

func Tracef(format string, v ...interface{}) { Default().Outputf(0, TraceLevel, format, v...) }

func Debugf(format string, v ...interface{}) { Default().Outputf(0, DebugLevel, format, v...) }

func Infof(format string, v ...interface{}) { Default().Outputf(0, InfoLevel, format, v...) }

func Warnf(format string, v ...interface{}) { Default().Outputf(0, WarnLevel, format, v...) }

func Errorf(format string, v ...interface{}) { Default().Outputf(0, ErrorLevel, format, v...) }

func Fatalf(format string, v ...interface{}) {
	l := Default()
	l.Outputf(0, FatalLevel, format, v...)
	l.exitNow()
}

func Trace(v ...interface{}) { Default().Output(0, TraceLevel, v...) }

func Debug(v ...interface{}) { Default().Output(0, DebugLevel, v...) }

func Info(v ...interface{}) { Default().Output(0, InfoLevel, v...) }

func Warn(v ...interface{}) { Default().Output(0, WarnLevel, v...) }

func Error(v ...interface{}) { Default().Output(0, ErrorLevel, v...) }

func Fatal(v ...interface{}) {
	l := Default()
	l.Output(0, FatalLevel, v...)
	l.exitNow()
}

func Printf(format string, v ...interface{}) { Default().Outputf(0, InfoLevel, format, v...) }

func Print(v ...interface{}) { Default().Output(0, InfoLevel, v...) }
