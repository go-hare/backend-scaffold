package boot

import (
	"context"
	"net"

	"github.com/cloudwego/kitex/pkg/remote"
	"github.com/cloudwego/kitex/pkg/remote/trans/gonet"
)

// Kitex v0.16.3 的 Windows go-net 关闭连接时未调用 OnInactive。
// 补齐生命周期，释放探针和被拒连接占用的额度与 RPC 状态。
type closingGoNetFactory struct{}

func (*closingGoNetFactory) NewTransServer(options *remote.ServerOption, handler remote.ServerTransHandler) remote.TransServer {
	return gonet.NewTransServerFactory().NewTransServer(options, &closingGoNetHandler{handler})
}

type closingGoNetHandler struct {
	remote.ServerTransHandler
}

func (h *closingGoNetHandler) OnError(ctx context.Context, err error, conn net.Conn) {
	// go-net 在 serveConn 退出时调用一次 OnError。
	// OnActive 拒绝也增加连接计数，因此该路径同样需要释放。
	defer h.OnInactive(ctx, conn)
	h.ServerTransHandler.OnError(ctx, err, conn)
}

func (h *closingGoNetHandler) GracefulShutdown(ctx context.Context) error {
	if handler, ok := h.ServerTransHandler.(remote.GracefulShutdown); ok {
		return handler.GracefulShutdown(ctx)
	}
	return nil
}
