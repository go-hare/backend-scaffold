package boot

import (
	"context"
	"example.com/backend-scaffold/pkg/errno"
	"example.com/backend-scaffold/pkg/middleware"
	"example.com/backend-scaffold/pkg/response"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/middlewares/server/recovery"
	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/app/server/binding"
	"github.com/cloudwego/hertz/pkg/app/server/registry"
	hertzconfig "github.com/cloudwego/hertz/pkg/common/config"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"
)

type HertzOptions struct {
	Listener            net.Listener
	Addr                string
	AdvertiseAddr       string
	ServiceName         string
	ConsulAddr          string
	ConsulEnable        bool
	CheckInterval       time.Duration
	TracingEnabled      bool
	MaxRequestBodyBytes int
}

func NewHertz(opt HertzOptions) (*server.Hertz, error) {
	if err := ValidateMaxRequestBodyBytes(opt.MaxRequestBodyBytes); err != nil {
		return nil, err
	}
	maxBody := opt.MaxRequestBodyBytes
	if maxBody == 0 {
		maxBody = 32 << 20
	}
	bindConfig := binding.NewBindConfig()
	bindConfig.EnableDecoderDisallowUnknownFields = true
	opts := []hertzconfig.Option{
		server.WithBindConfig(bindConfig),
		server.WithHostPorts(opt.Addr), server.WithHandleMethodNotAllowed(true),
		server.WithSenseClientDisconnection(true), server.WithReadTimeout(0), server.WithWriteTimeout(0),
		server.WithIdleTimeout(2 * time.Minute), server.WithMaxRequestBodySize(maxBody), server.WithExitWaitTime(5 * time.Second),
	}
	if opt.Listener != nil {
		opts = append(opts, server.WithListener(opt.Listener))
	}
	if opt.ConsulEnable {
		r, err := NewHertzHTTPRegistry(opt.ConsulAddr, opt.CheckInterval)
		if err != nil {
			return nil, err
		}
		advertise := strings.TrimSpace(opt.AdvertiseAddr)
		if advertise == "" {
			advertise = AdvertiseAddr(opt.Addr, LocalIP())
		}
		if err := ValidateDialAddr(advertise); err != nil {
			return nil, err
		}
		opts = append(opts, server.WithRegistry(r, HertzRegistryInfo(opt.ServiceName, advertise)))
	}
	h := server.New(opts...)
	h.Use(middleware.RequestLog(slog.Default()))
	if opt.TracingEnabled {
		h.Use(middleware.HertzTracing())
	}
	h.Use(recovery.Recovery(recovery.WithRecoveryHandler(func(ctx context.Context, c *app.RequestContext, value any, stack []byte) {
		hlog.CtxErrorf(ctx, "请求发生 panic type=%T stack=%s", value, stack)
		response.Abort(c, errno.New(http.StatusInternalServerError, "INTERNAL_SERVER_ERROR", "服务内部错误"))
	})))
	MountHealth(h)
	return h, nil
}

func MountHealth(h *server.Hertz) {
	h.GET("/api/health", func(_ context.Context, c *app.RequestContext) {
		response.Success(c, map[string]string{"status": "ok"})
	})
	h.GET("/ready", func(_ context.Context, c *app.RequestContext) {
		response.Success(c, map[string]string{"status": "ready", "scope": "process"})
	})
}

var _ registry.Registry = (*hertzHTTPRegistry)(nil)
