// Package log 提供 Hertz、Kitex 和 slog 共用的结构化日志。
//
// Init 将 Hertz zap 适配器接到 hlog、klog 和 slog。
package log

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/cloudwego/kitex/pkg/klog"
	hertzzap "github.com/hertz-contrib/logger/zap"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"gopkg.in/natefinch/lumberjack.v2"
)

// Key 同时用作上下文键与日志字段名。
type Key string

const (
	KeyRequestID   Key = "request_id"
	KeyTraceID     Key = "trace_id"
	KeyUserID      Key = "user_id"
	KeyWorkspaceID Key = "workspace_id"
	KeySessionID   Key = "session_id"
	KeyCallID      Key = "call_id"
	KeyEnvID       Key = "env_id"
)

// DefaultExtraKeys 由公共日志和 hlog.Ctx 方法从上下文提取。
func DefaultExtraKeys() []Key {
	return []Key{
		KeyRequestID,
		KeyTraceID,
		KeyUserID,
		KeyWorkspaceID,
		KeySessionID,
		KeyCallID,
		KeyEnvID,
	}
}

type fieldsKey struct{}

type kv struct {
	k string
	v any
}

type logFields []kv

// Config 控制日志器初始化。
//
//	output: "console"（默认）、"file"、"both"
//	mode:   "debug"（默认）或 "release"/"production"
//	level:  可选显式级别（debug/info/warn/error），留空时按 mode 推导
type Config struct {
	ServiceName string
	Mode        string
	Level       string
	Output      string
	Encoding    string
	File        FileConfig
	ExtraKeys   []Key
}

// FileConfig 配置文件轮转，文件输出必须提供 Path。
type FileConfig struct {
	Path       string
	MaxSize    int
	MaxAge     int
	MaxBackups int
	Compress   bool
}

func (f FileConfig) maxSize() int {
	if f.MaxSize > 0 {
		return f.MaxSize
	}
	return 100
}

func (f FileConfig) maxAge() int {
	if f.MaxAge > 0 {
		return f.MaxAge
	}
	return 7
}

func (f FileConfig) maxBackups() int {
	if f.MaxBackups > 0 {
		return f.MaxBackups
	}
	return 5
}

var (
	mu            sync.RWMutex
	zapLogger     *zap.Logger
	sugar         *zap.SugaredLogger
	extraKeys     []Key
	outputClosers []io.Closer
)

// Init 创建共享日志器并注册上下文字段。
func Init(cfg Config) {
	mu.Lock()
	defer mu.Unlock()
	if zapLogger != nil {
		_ = zapLogger.Sync()
	}
	for _, closer := range outputClosers {
		_ = closer.Close()
	}
	outputClosers = nil

	keys := cfg.ExtraKeys
	if len(keys) == 0 {
		keys = DefaultExtraKeys()
	}
	extraKeys = keys

	hKeys := make([]hertzzap.ExtraKey, 0, len(keys))
	for _, k := range keys {
		hKeys = append(hKeys, hertzzap.ExtraKey(k))
	}
	zapOpts := []zap.Option{zap.AddCaller()}
	if name := strings.TrimSpace(cfg.ServiceName); name != "" {
		zapOpts = append(zapOpts, zap.Fields(zap.String("service", name)))
	}
	zapLevel, _ := resolveLevel(cfg.Mode, cfg.Level)
	level := zap.NewAtomicLevelAt(zapLevel)
	hlogger := hertzzap.NewLogger(
		hertzzap.WithCores(buildHertzCores(cfg, level)...),
		hertzzap.WithExtraKeys(hKeys),
		hertzzap.WithZapOptions(zapOpts...),
	)
	base := hlogger.Logger()
	zapLogger = base
	sugar = base.WithOptions(zap.AddCallerSkip(1)).Sugar()
	hlog.SetLogger(hlogger)
	klog.SetLogger(newKitexAdapter(base, level))
	slog.SetDefault(slog.New(slogHandler{logger: base}))
}

func resolveLevel(mode, raw string) (zapcore.Level, slog.Level) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "debug":
		return zapcore.DebugLevel, slog.LevelDebug
	case "info":
		return zapcore.InfoLevel, slog.LevelInfo
	case "warn", "warning":
		return zapcore.WarnLevel, slog.LevelWarn
	case "error":
		return zapcore.ErrorLevel, slog.LevelError
	}
	if isRelease(mode) {
		return zapcore.InfoLevel, slog.LevelInfo
	}
	return zapcore.DebugLevel, slog.LevelDebug
}

// L 返回 zap 日志器，未初始化时使用默认配置。
func L() *zap.Logger {
	ensureInit()
	mu.RLock()
	defer mu.RUnlock()
	return zapLogger
}

// Sync 刷新日志缓冲。
func Sync() error {
	mu.RLock()
	l := zapLogger
	mu.RUnlock()
	if l == nil {
		return nil
	}
	return l.Sync()
}

// Close 释放文件日志句柄。调用方应先停止服务，再关闭日志。
func Close() error {
	mu.Lock()
	defer mu.Unlock()
	if zapLogger != nil {
		_ = zapLogger.Sync()
	}
	var result error
	for _, closer := range outputClosers {
		result = errors.Join(result, closer.Close())
	}
	outputClosers = nil
	return result
}

// With 为上下文附加日志字段，同时供公共日志与 Hertz 使用。
// 同名字段以最后一次调用为准。
func With(ctx context.Context, kvs ...any) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	parsed := parseKVs(kvs)
	if len(parsed) == 0 {
		return ctx
	}
	bag, _ := ctx.Value(fieldsKey{}).(logFields)
	ctx = context.WithValue(ctx, fieldsKey{}, mergeBag(bag, parsed))
	for _, item := range parsed {
		ctx = context.WithValue(ctx, Key(item.k), item.v)
		ctx = context.WithValue(ctx, hertzzap.ExtraKey(item.k), item.v)
	}
	return ctx
}

// Get 提取日志上下文字段，缺失时返回 nil。
func Get(ctx context.Context, key Key) any {
	if ctx == nil {
		return nil
	}
	if v := ctx.Value(key); v != nil {
		return v
	}
	if v := ctx.Value(hertzzap.ExtraKey(key)); v != nil {
		return v
	}
	return nil
}

// Fields 返回上下文中的键值对。
func Fields(ctx context.Context) []any {
	return fieldsFromContext(ctx)
}

func Debug(msg string, kvs ...any) { getSugar().Debugw(msg, kvs...) }
func Info(msg string, kvs ...any)  { getSugar().Infow(msg, kvs...) }
func Warn(msg string, kvs ...any)  { getSugar().Warnw(msg, kvs...) }
func Error(msg string, kvs ...any) { getSugar().Errorw(msg, kvs...) }

func Debugf(format string, args ...any) { getSugar().Debugf(format, args...) }
func Infof(format string, args ...any)  { getSugar().Infof(format, args...) }
func Warnf(format string, args ...any)  { getSugar().Warnf(format, args...) }
func Errorf(format string, args ...any) { getSugar().Errorf(format, args...) }

func DebugContext(ctx context.Context, msg string, kvs ...any) {
	getSugar().Debugw(msg, merge(fieldsFromContext(ctx), kvs)...)
}
func InfoContext(ctx context.Context, msg string, kvs ...any) {
	getSugar().Infow(msg, merge(fieldsFromContext(ctx), kvs)...)
}
func WarnContext(ctx context.Context, msg string, kvs ...any) {
	getSugar().Warnw(msg, merge(fieldsFromContext(ctx), kvs)...)
}
func ErrorContext(ctx context.Context, msg string, kvs ...any) {
	getSugar().Errorw(msg, merge(fieldsFromContext(ctx), kvs)...)
}

func DebugfContext(ctx context.Context, format string, args ...any) {
	logf(ctx, zapcore.DebugLevel, format, args...)
}
func InfofContext(ctx context.Context, format string, args ...any) {
	logf(ctx, zapcore.InfoLevel, format, args...)
}
func WarnfContext(ctx context.Context, format string, args ...any) {
	logf(ctx, zapcore.WarnLevel, format, args...)
}
func ErrorfContext(ctx context.Context, format string, args ...any) {
	logf(ctx, zapcore.ErrorLevel, format, args...)
}

func logf(ctx context.Context, level zapcore.Level, format string, args ...any) {
	s := getSugar()
	if kvs := fieldsFromContext(ctx); len(kvs) > 0 {
		s = s.With(kvs...)
	}
	switch level {
	case zapcore.DebugLevel:
		s.Debugf(format, args...)
	case zapcore.WarnLevel:
		s.Warnf(format, args...)
	case zapcore.ErrorLevel:
		s.Errorf(format, args...)
	default:
		s.Infof(format, args...)
	}
}

func getSugar() *zap.SugaredLogger {
	ensureInit()
	mu.RLock()
	defer mu.RUnlock()
	return sugar
}

func ensureInit() {
	mu.RLock()
	ready := sugar != nil
	mu.RUnlock()
	if ready {
		return
	}
	Init(Config{Mode: "debug", Output: "console"})
}

func fieldsFromContext(ctx context.Context) []any {
	if ctx == nil {
		return nil
	}
	mu.RLock()
	keys := extraKeys
	mu.RUnlock()
	if len(keys) == 0 {
		keys = DefaultExtraKeys()
	}

	order := make([]string, 0, len(keys)+4)
	values := make(map[string]any, len(keys)+4)
	add := func(k string, v any) {
		if k == "" || v == nil {
			return
		}
		if s, ok := v.(string); ok && s == "" {
			return
		}
		if _, ok := values[k]; !ok {
			order = append(order, k)
		}
		values[k] = v
	}

	if bag, ok := ctx.Value(fieldsKey{}).(logFields); ok {
		for _, item := range bag {
			add(item.k, item.v)
		}
	}
	for _, k := range keys {
		if v := ctx.Value(k); v != nil {
			add(string(k), v)
		}
		if v := ctx.Value(hertzzap.ExtraKey(k)); v != nil {
			add(string(k), v)
		}
		if v := ctx.Value(string(k)); v != nil {
			add(string(k), v)
		}
	}
	out := make([]any, 0, len(order)*2)
	for _, k := range order {
		out = append(out, k, values[k])
	}
	return out
}

func mergeBag(bag, parsed logFields) logFields {
	next := make(logFields, 0, len(bag)+len(parsed))
	next = append(next, bag...)
	for _, item := range parsed {
		replaced := false
		for i := range next {
			if next[i].k == item.k {
				next[i] = item
				replaced = true
				break
			}
		}
		if !replaced {
			next = append(next, item)
		}
	}
	return next
}

func parseKVs(kvs []any) logFields {
	out := make(logFields, 0, len(kvs)/2)
	for i := 0; i+1 < len(kvs); i += 2 {
		k := keyString(kvs[i])
		if k == "" || kvs[i+1] == nil {
			continue
		}
		out = append(out, kv{k: k, v: kvs[i+1]})
	}
	return out
}

func keyString(k any) string {
	switch t := k.(type) {
	case string:
		return t
	case Key:
		return string(t)
	case hertzzap.ExtraKey:
		return string(t)
	default:
		return fmt.Sprint(k)
	}
}

func merge(head, tail []any) []any {
	if len(head) == 0 {
		return tail
	}
	if len(tail) == 0 {
		return head
	}
	out := make([]any, 0, len(head)+len(tail))
	out = append(out, head...)
	out = append(out, tail...)
	return out
}

func isRelease(mode string) bool {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "release", "production", "prod":
		return true
	default:
		return false
	}
}

func buildHertzCores(cfg Config, level zap.AtomicLevel) []hertzzap.CoreConfig {
	writers := outputWriters(cfg)
	hCores := make([]hertzzap.CoreConfig, 0, len(writers))
	for _, w := range writers {
		if closer, ok := w.(io.Closer); ok && w != os.Stdout {
			outputClosers = append(outputClosers, closer)
		}
		hCores = append(hCores, hertzzap.CoreConfig{
			Enc: newEncoder(cfg),
			Ws:  zapcore.AddSync(w),
			Lvl: level,
		})
	}
	return hCores
}

func newEncoder(cfg Config) zapcore.Encoder {
	encCfg := zap.NewProductionEncoderConfig()
	encCfg.EncodeTime = zapcore.ISO8601TimeEncoder
	encCfg.TimeKey = "time"
	encCfg.EncodeLevel = zapcore.CapitalLevelEncoder
	if cfg.Encoding == "json" || (cfg.Encoding == "" && isRelease(cfg.Mode)) {
		return zapcore.NewJSONEncoder(encCfg)
	}
	encCfg.EncodeLevel = zapcore.CapitalColorLevelEncoder
	return zapcore.NewConsoleEncoder(encCfg)
}

func outputWriters(cfg Config) []io.Writer {
	switch strings.ToLower(strings.TrimSpace(cfg.Output)) {
	case "file":
		if w := fileWriter(cfg.File); w != nil {
			return []io.Writer{w}
		}
		return []io.Writer{os.Stdout}
	case "both":
		if w := fileWriter(cfg.File); w != nil {
			return []io.Writer{os.Stdout, w}
		}
		return []io.Writer{os.Stdout}
	default:
		return []io.Writer{os.Stdout}
	}
}

func fileWriter(file FileConfig) io.Writer {
	if strings.TrimSpace(file.Path) == "" {
		return nil
	}
	return &lumberjack.Logger{
		Filename:   file.Path,
		MaxSize:    file.maxSize(),
		MaxAge:     file.maxAge(),
		MaxBackups: file.maxBackups(),
		Compress:   file.Compress,
	}
}
