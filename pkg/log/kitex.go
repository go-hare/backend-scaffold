package log

import (
	"context"
	"io"
	"sync"

	"github.com/cloudwego/kitex/pkg/klog"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

type kitexAdapter struct {
	mu    sync.RWMutex
	l     *zap.Logger
	level zap.AtomicLevel
}

func newKitexAdapter(l *zap.Logger, level zap.AtomicLevel) klog.FullLogger {
	return &kitexAdapter{l: l, level: level}
}

func (a *kitexAdapter) logger() *zap.SugaredLogger {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.l.WithOptions(zap.AddCallerSkip(2)).Sugar()
}

func (a *kitexAdapter) ctxLogger(ctx context.Context) *zap.SugaredLogger {
	s := a.logger()
	if kvs := fieldsFromContext(ctx); len(kvs) > 0 {
		s = s.With(kvs...)
	}
	return s
}

func (a *kitexAdapter) Trace(v ...interface{})  { a.logger().Debug(v...) }
func (a *kitexAdapter) Debug(v ...interface{})  { a.logger().Debug(v...) }
func (a *kitexAdapter) Info(v ...interface{})   { a.logger().Info(v...) }
func (a *kitexAdapter) Notice(v ...interface{}) { a.logger().Warn(v...) }
func (a *kitexAdapter) Warn(v ...interface{})   { a.logger().Warn(v...) }
func (a *kitexAdapter) Error(v ...interface{})  { a.logger().Error(v...) }
func (a *kitexAdapter) Fatal(v ...interface{})  { a.logger().Fatal(v...) }

func (a *kitexAdapter) Tracef(format string, v ...interface{}) {
	a.logger().Debugf(format, v...)
}
func (a *kitexAdapter) Debugf(format string, v ...interface{}) {
	a.logger().Debugf(format, v...)
}
func (a *kitexAdapter) Infof(format string, v ...interface{}) {
	a.logger().Infof(format, v...)
}
func (a *kitexAdapter) Noticef(format string, v ...interface{}) {
	a.logger().Warnf(format, v...)
}
func (a *kitexAdapter) Warnf(format string, v ...interface{}) {
	a.logger().Warnf(format, v...)
}
func (a *kitexAdapter) Errorf(format string, v ...interface{}) {
	a.logger().Errorf(format, v...)
}
func (a *kitexAdapter) Fatalf(format string, v ...interface{}) {
	a.logger().Fatalf(format, v...)
}

func (a *kitexAdapter) CtxTracef(ctx context.Context, format string, v ...interface{}) {
	a.ctxLogger(ctx).Debugf(format, v...)
}
func (a *kitexAdapter) CtxDebugf(ctx context.Context, format string, v ...interface{}) {
	a.ctxLogger(ctx).Debugf(format, v...)
}
func (a *kitexAdapter) CtxInfof(ctx context.Context, format string, v ...interface{}) {
	a.ctxLogger(ctx).Infof(format, v...)
}
func (a *kitexAdapter) CtxNoticef(ctx context.Context, format string, v ...interface{}) {
	a.ctxLogger(ctx).Warnf(format, v...)
}
func (a *kitexAdapter) CtxWarnf(ctx context.Context, format string, v ...interface{}) {
	a.ctxLogger(ctx).Warnf(format, v...)
}
func (a *kitexAdapter) CtxErrorf(ctx context.Context, format string, v ...interface{}) {
	a.ctxLogger(ctx).Errorf(format, v...)
}
func (a *kitexAdapter) CtxFatalf(ctx context.Context, format string, v ...interface{}) {
	a.ctxLogger(ctx).Fatalf(format, v...)
}

func (a *kitexAdapter) SetLevel(level klog.Level) {
	var threshold zapcore.Level
	switch level {
	case klog.LevelTrace, klog.LevelDebug:
		threshold = zapcore.DebugLevel
	case klog.LevelInfo:
		threshold = zapcore.InfoLevel
	case klog.LevelNotice, klog.LevelWarn:
		threshold = zapcore.WarnLevel
	case klog.LevelError:
		threshold = zapcore.ErrorLevel
	case klog.LevelFatal:
		threshold = zapcore.FatalLevel
	default:
		return
	}
	a.level.SetLevel(threshold)
}

func (a *kitexAdapter) SetOutput(w io.Writer) {
	if w == nil {
		return
	}
	core := zapcore.NewCore(
		zapcore.NewJSONEncoder(zap.NewProductionEncoderConfig()),
		zapcore.AddSync(w),
		a.level,
	)
	a.mu.Lock()
	defer a.mu.Unlock()
	a.l = zap.New(core, zap.AddCaller())
}
