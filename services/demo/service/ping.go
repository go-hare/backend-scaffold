package service

import (
	"context"

	"example.com/backend-scaffold/kitex_gen/demo"
	applog "example.com/backend-scaffold/pkg/log"
)

func (h *Handler) Ping(ctx context.Context) (*demo.PingResponse, error) {
	return &demo.PingResponse{Message: "pong", RequestId: applog.RequestID(ctx)}, nil
}
