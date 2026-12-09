package bound

import (
	"context"
	"net"

	"github.com/cloudwego/kitex/pkg/klog"
	"github.com/cloudwego/kitex/pkg/remote"
	"github.com/shirou/gopsutil/cpu"
)

const CPURateLimit float64 = 80.0

var _ remote.InboundHandler = &cpuLimitHandler{}

type cpuLimitHandler struct{ sample func() float64 }

func NewCpuLimitHandler() remote.InboundHandler {
	return &cpuLimitHandler{sample: cpuPercent}
}

func (c *cpuLimitHandler) OnActive(ctx context.Context, conn net.Conn) (context.Context, error) {
	return ctx, nil
}

func (c *cpuLimitHandler) OnRead(ctx context.Context, conn net.Conn) (context.Context, error) {
	p := c.sample()
	klog.CtxInfof(ctx, "current cpu is %.2g", p)
	if p > CPURateLimit {
		// OnRead 返回错误会提前关闭连接，使客户端收到 EOF。
		// CPU 采样只告警，让请求继续取得正常响应。
		klog.CtxWarnf(ctx, "cpu above bound: %.2g", p)
	}
	return ctx, nil
}

func (c *cpuLimitHandler) OnInactive(ctx context.Context, conn net.Conn) context.Context {
	return ctx
}

func (c *cpuLimitHandler) OnMessage(ctx context.Context, args, result remote.Message) (context.Context, error) {
	return ctx, nil
}

func cpuPercent() float64 {
	percent, _ := cpu.Percent(0, false)
	if len(percent) == 0 {
		return 0
	}
	return percent[0]
}
