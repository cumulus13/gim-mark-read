package logger

import (
	"fmt"
	"io"
	"os"
	"sync"
	"time"
)

// Level represents log severity.
type Level int

const (
	LevelDebug Level = iota
	LevelInfo
	LevelWarn
	LevelError
	LevelFatal
)

// ANSI color codes
const (
	colorReset  = "\033[0m"
	colorGray   = "\033[90m"
	colorCyan   = "\033[36m"
	colorYellow = "\033[33m"
	colorRed    = "\033[31m"
	colorBold   = "\033[1m"
)

// Logger is a simple structured, leveled logger.
type Logger struct {
	mu      sync.Mutex
	out     io.Writer
	level   Level
	noColor bool
}

// New creates a Logger writing to stderr. When verbose is true, DEBUG messages are shown.
func New(verbose, noColor bool) *Logger {
	return NewToWriter(verbose, noColor, os.Stderr)
}

// NewToWriter creates a Logger writing to w (e.g. a log file).
func NewToWriter(verbose, noColor bool, w io.Writer) *Logger {
	level := LevelInfo
	if verbose {
		level = LevelDebug
	}
	return &Logger{
		out:     w,
		level:   level,
		noColor: noColor,
	}
}

func (l *Logger) log(level Level, msg string, kvs ...interface{}) {
	if level < l.level {
		return
	}

	ts := time.Now().Format("15:04:05")
	var prefix, color string

	switch level {
	case LevelDebug:
		prefix = "DBG"
		color = colorGray
	case LevelInfo:
		prefix = "INF"
		color = colorCyan
	case LevelWarn:
		prefix = "WRN"
		color = colorYellow
	case LevelError:
		prefix = "ERR"
		color = colorRed
	case LevelFatal:
		prefix = "FTL"
		color = colorRed + colorBold
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	if l.noColor {
		fmt.Fprintf(l.out, "%s %s  %s", ts, prefix, msg)
	} else {
		fmt.Fprintf(l.out, "%s%s %s%s  %s", color, ts, prefix, colorReset, msg)
	}

	for i := 0; i+1 < len(kvs); i += 2 {
		k := fmt.Sprintf("%v", kvs[i])
		v := fmt.Sprintf("%v", kvs[i+1])
		if l.noColor {
			fmt.Fprintf(l.out, "  %s=%s", k, v)
		} else {
			fmt.Fprintf(l.out, "  %s%s%s=%s", colorGray, k, colorReset, v)
		}
	}
	fmt.Fprintln(l.out)
}

func (l *Logger) Debug(msg string, kvs ...interface{}) { l.log(LevelDebug, msg, kvs...) }
func (l *Logger) Info(msg string, kvs ...interface{})  { l.log(LevelInfo, msg, kvs...) }
func (l *Logger) Warn(msg string, kvs ...interface{})  { l.log(LevelWarn, msg, kvs...) }
func (l *Logger) Error(msg string, kvs ...interface{}) { l.log(LevelError, msg, kvs...) }
func (l *Logger) Fatal(msg string, kvs ...interface{}) {
	l.log(LevelFatal, msg, kvs...)
	os.Exit(1)
}

// AccountLogger wraps Logger with a fixed account prefix.
type AccountLogger struct {
	log    *Logger
	prefix string
}

func (l *Logger) For(account string) *AccountLogger {
	return &AccountLogger{log: l, prefix: "[" + account + "] "}
}

func (al *AccountLogger) Debug(msg string, kvs ...interface{}) {
	al.log.Debug(al.prefix+msg, kvs...)
}
func (al *AccountLogger) Info(msg string, kvs ...interface{}) {
	al.log.Info(al.prefix+msg, kvs...)
}
func (al *AccountLogger) Warn(msg string, kvs ...interface{}) {
	al.log.Warn(al.prefix+msg, kvs...)
}
func (al *AccountLogger) Error(msg string, kvs ...interface{}) {
	al.log.Error(al.prefix+msg, kvs...)
}
