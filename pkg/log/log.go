package log

import (
	"context"
	"log/slog"
	"os"

	"github.com/bytedance/gopkg/cloud/metainfo"
)

func New(process string) *slog.Logger {
	return slog.New(slog.NewJSONHandler(os.Stdout, nil)).With("process", process)
}

func RequestID(ctx context.Context) string {
	id, _ := metainfo.GetPersistentValue(ctx, "request_id")
	return id
}
