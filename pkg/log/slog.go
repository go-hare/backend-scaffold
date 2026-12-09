package log

import (
	"context"
	"github.com/bytedance/gopkg/cloud/metainfo"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"log/slog"
	"strings"
)

type slogHandler struct {
	logger *zap.Logger
	attrs  []slog.Attr
	group  string
}

func (h slogHandler) Enabled(_ context.Context, l slog.Level) bool {
	return h.logger.Core().Enabled(zapcore.Level(l / 4))
}
func (h slogHandler) Handle(ctx context.Context, r slog.Record) error {
	fields := make([]zap.Field, 0, len(h.attrs)+r.NumAttrs()+8)
	add := func(a slog.Attr) {
		a.Value = a.Value.Resolve()
		key := a.Key
		if h.group != "" {
			key = h.group + "." + key
		}
		fields = append(fields, zap.Any(key, a.Value.Any()))
	}
	for _, a := range h.attrs {
		add(a)
	}
	r.Attrs(func(a slog.Attr) bool { add(a); return true })
	kvs := Fields(ctx)
	for i := 0; i+1 < len(kvs); i += 2 {
		fields = append(fields, zap.Any(kvs[i].(string), kvs[i+1]))
	}
	h.logger.Log(zapcore.Level(r.Level/4), r.Message, fields...)
	return nil
}
func (h slogHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	h.attrs = append(append([]slog.Attr(nil), h.attrs...), attrs...)
	return h
}
func (h slogHandler) WithGroup(name string) slog.Handler {
	h.group = strings.Trim(h.group+"."+name, ".")
	return h
}
func RequestID(ctx context.Context) string {
	id, _ := metainfo.GetPersistentValue(ctx, "request_id")
	return id
}
