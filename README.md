# xlogger

`github.com/go-comm/xlogger` 是项目共享的日志门面。核心只负责**级别过滤**和**调用方定位**，把一条完整记录交给可插拔的 `Adapter`，由 Adapter 决定格式和输出位置。

## 特性

- 零配置可用，默认写 stderr；`NewDiscard()` 适合测试
- 并发安全，运行时可修改 level、adapter、caller
- 内置文本、JSON、丢弃三种 Adapter
- `RotatingWriter` 按天、按大小轮转文件
- `AsyncWriter` 可选异步队列，隔离慢速 sink
- 仅依赖标准库，兼容 Go 1.14

## 安装

```bash
go get github.com/go-comm/xlogger
```

## 快速开始

```go
package main

import (
	"os"

	"github.com/go-comm/xlogger"
)

func main() {
	logger := xlogger.New(
		xlogger.NewTextAdapter(os.Stdout),
		xlogger.WithLevel(xlogger.InfoLevel),
		xlogger.WithCaller(true),
	)

	logger.Debug("not shown")
	logger.Infof("server listening on %s", ":8080")
}
```

输出类似：

```text
2026-12-08 12:34:56 [INFO] main.go:15 server listening on :8080
```

## 级别

| 常量 | 值 | 文本 |
|---|---:|---|
| `TraceLevel` | 0 | `TRACE` |
| `DebugLevel` | 1 | `DEBUG` |
| `InfoLevel` | 2 | `INFO` |
| `WarnLevel` | 3 | `WARN` |
| `ErrorLevel` | 4 | `ERROR` |
| `FatalLevel` | 5 | `FATAL` |

只有 `level >= 当前阈值` 的记录会输出。

```go
level := xlogger.ParseLevel(os.Getenv("LOG_LEVEL"))
```

`ParseLevel` 忽略大小写和首尾空白，支持 `trace/debug/info/warn/warning/error/fatal`。无法识别或为空时返回调用方传入的默认值；未传入默认值时回退到 `InfoLevel`，避免一个写错的环境变量把日志全部静音。

注意：

- `New` 创建的 Logger 默认 `InfoLevel`；
- 零值 `var logger xlogger.Logger` 的级别是 `TraceLevel`。

## Logger

### 构造

```go
logger := xlogger.New(
	xlogger.NewTextAdapter(os.Stdout),
	xlogger.WithLevel(xlogger.DebugLevel),
	xlogger.WithCaller(true),
)
```

可用选项：

| 选项 | 作用 |
|---|---|
| `WithLevel(level)` | 设置最低输出级别 |
| `WithAdapter(adapter)` | 设置输出 Adapter；nil 使用 stderr |
| `WithCaller(enabled)` | 是否附带调用方 |
| `WithExitFunc(fn)` | 替换 Fatal 的退出函数，主要用于测试 |

### 运行时修改

```go
logger.SetLevel(xlogger.WarnLevel)
logger.SetAdapter(xlogger.NewJSONAdapter(os.Stdout))
logger.SetCaller(false)

_ = logger.Level()
_ = logger.Adapter()
_ = logger.Caller()
_ = logger.Enabled(xlogger.InfoLevel)
```

这些方法都是并发安全的，返回 `*Logger` 的 `Set*` 方法支持链式调用。

### 日志方法

```go
logger.Trace/Debug/Info/Warn/Error/Fatal(v...)
logger.Tracef/Debugf/Infof/Warnf/Errorf/Fatalf(format, v...)
logger.Print/Printf(...) // 等价于 Info 级别
```

`Fatal`/`Fatalf` 会先写日志，再调用 `os.Exit(1)`。

### 包级函数

包级函数都作用于 `Default()`：

```go
xlogger.Info("hello")
xlogger.Infof("user %s", name)
```

服务入口可以用 `SetDefault` 替换默认 Logger：

```go
xlogger.SetDefault(logger)
```

`SetDefault(nil)` 恢复内置的 stderr Logger。

### 低层入口

需要封装自己的日志函数时，使用两个底层入口：

```go
func (l *Logger) Output(calldepth int, level Level, v ...interface{})
func (l *Logger) Outputf(calldepth int, level Level, format string, v ...interface{})
```

`calldepth` 跟随 `runtime.Caller` 语义：0 表示当前函数的调用方，1 表示再上一层。xlogger、runtime 和第三方库的栈帧会被自动跳过。

## Adapter

```go
type Adapter interface {
	Output(level Level, caller, msg string) error
}
```

约定：

- `msg` 是记录正文，可能包含换行；**行框架由 Adapter 负责**；
- `caller` 形如 `api/handler.go:238`，未开启时为 `""`；
- 实现必须并发安全；
- Adapter 不拥有资源，也没有 `Close`；谁创建的 sink 谁负责关闭。

Adapter **故意不是 `io.Writer`**：它消费的是完整记录，不做字节流缓冲。只有字节流的代码需要先自行分帧，再调用 `Output`。

自定义 Adapter 示例：

```go
type filterAdapter struct {
	next xlogger.Adapter
}

func (a filterAdapter) Output(level xlogger.Level, caller, msg string) error {
	if strings.Contains(msg, "healthz") {
		return nil
	}
	return a.next.Output(level, caller, msg)
}
```

## 内置 Adapter

### TextAdapter

默认格式：

```text
2006-01-02 15:04:05 [INFO] api/handler.go:238 message
```

```go
adapter := xlogger.NewTextAdapter(os.Stdout)
```

自定义时间、时区和单行上限：

```go
adapter := xlogger.NewTextAdapterWithConfig(xlogger.TextConfig{
	TimeFormat:    "2006-01-02 15:04:05.000",
	Location:      time.UTC,
	MaxBufferSize: 64 << 10,
}, os.Stdout)
```

`MaxBufferSize` 限制的是**完整一行**（含时间、级别、caller 和换行）。超长消息会被截断并以 `...[truncated]` 结尾，前缀不会被截。默认 16 KiB。

### JSONAdapter

每行一个 JSON 对象：

```go
adapter := xlogger.NewJSONAdapter(os.Stdout)
```

输出：

```json
{"time":"2026-12-08T12:34:56.789+08:00","level":"INFO","caller":"api/handler.go:238","msg":"hello"}
```

- `caller` 为空时省略该字段；
- 消息中的换行、引号、控制字符都会转义，一条记录始终只占一行；
- 默认时间格式为 `time.RFC3339Nano`；
- 非法 UTF-8 会替换为 `\uFFFD`；
- 同样支持 `MaxBufferSize` 截断，截断后 JSON 仍然合法。

```go
adapter := xlogger.NewJSONAdapterWithConfig(xlogger.JSONConfig{
	TimeFormat:    time.RFC3339,
	Location:      time.UTC,
	MaxBufferSize: 64 << 10,
}, os.Stdout)
```

### DiscardAdapter

```go
logger := xlogger.NewDiscard()
```

### 多个输出目标

`NewTextAdapter` 和 `NewJSONAdapter` 都接受多个 writer：

```go
adapter := xlogger.NewTextAdapter(os.Stdout, file)
```

Adapter 不会关闭传入的 writer，即使传入多个也一样。

## 文件轮转

```go
w := xlogger.NewRotatingWriter(xlogger.RotatingConfig{
	Dir:      "logs",
	Prefix:   "app-",
	Ext:      ".log",
	MaxSize:  64 << 20,
	MaxDays:  14,
	MaxFiles: 14,
})
defer w.Close()

logger := xlogger.New(xlogger.NewTextAdapter(w))
```

文件名：

```text
logs/app-2026-12-08.log
logs/app-2026-12-08.001.log
logs/app-2026-12-08.002.log
```

- `MaxSize <= 0`：只按天轮转；
- `MaxFiles <= 0`：保留所有文件；
- `MaxFiles` 是**全局文件数**，不是每天的文件数；
- `MaxDays` 是**保留天数**（含当天）：早于 `今天 - (MaxDays - 1)` 的卷会被删除，`<= 0` 关闭按时间清理。它与 `MaxFiles` 互补：`MaxFiles` 控制总量，`MaxDays` 保证低流量日期不会占满配额；
- 清理（`MaxDays` 与 `MaxFiles`）在**新建卷时**触发，不会每次写都扫描目录；
- 单进程内并发安全，所有写操作串行化；
- **不支持多进程共享同一目录**：各进程的当前文件、大小和 prune 状态互相独立，可能误删对方文件。

## 异步输出

```go
w := xlogger.NewRotatingWriter(xlogger.RotatingConfig{Dir: "logs"})
defer w.Close()

aw := xlogger.NewAsyncWriter(xlogger.AsyncConfig{QueueSize: 1024}, w)
defer aw.Close() // 排空队列后停止，不关闭 w

logger := xlogger.New(xlogger.NewTextAdapter(aw))
```

语义：

- `Write` 只入队，不阻塞业务 goroutine；
- 队列满时丢弃记录并增加 `Dropped()`，不会阻塞；
- 单后台 goroutine 按 FIFO 顺序写 sink；
- `Flush()` 等待当前队列排空；
- `Close()` 排空队列后停止 worker，可重复调用；
- 不会自动 flush，也不会关闭底层 writer；
- **Fatal 不保证落盘**：`Fatal` 写完就退出，异步队列里的记录可能还没写出去。需要强保证时不要使用异步层，或在退出前显式 `Flush()`/`Close()`。

## 并发与生命周期

| 对象 | 并发安全 | 生命周期 |
|---|---|---|
| `Logger` | 是 | 无需关闭 |
| `TextAdapter` / `JSONAdapter` | 是 | 无 `Close`，不关闭 writer |
| `RotatingWriter` | 单进程内是 | 调用方负责 `Close` |
| `AsyncWriter` | 是 | 调用方负责 `Close`，不关闭底层 writer |

原则：**谁创建 sink，谁负责关闭**。Adapter 只消费记录，不接管 writer 的生命周期。

## 设计约定

- Adapter 拥有行框架：`TextAdapter`/`JSONAdapter` 追加且只追加一个 `\n`，不裁剪消息；
- 截断按完整一行计算，时间/级别/caller 前缀永不截断；
- Adapter 不是 `io.Writer`，避免字节流和记录语义混在一起；
- 过滤发生在格式化之前：被过滤的记录不会执行 `fmt.Sprintf`；
- 热路径尽量复用缓冲区；`TextAdapter.Output` 在 Go 1.17+ 上为 0 分配。

## 兼容性与测试

```bash
go test ./...
go test -race ./...
```

模块声明为 `go 1.14`，对 Go 1.16+ 的 API（如 `io.Discard`、`os.ReadDir`）通过 `internal/compat` 做兼容。仓库通过 `.gitattributes` 将 Go 源码固定为 LF 换行。