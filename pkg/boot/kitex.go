package boot

import (
	"context"
	"fmt"
	"math"
	"net"
	"runtime"
	"strings"
	"time"

	"github.com/cloudwego/kitex/client"
	"github.com/cloudwego/kitex/pkg/discovery"
	"github.com/cloudwego/kitex/pkg/limit"
	"github.com/cloudwego/kitex/pkg/limiter"
	kitexregistry "github.com/cloudwego/kitex/pkg/registry"
	"github.com/cloudwego/kitex/pkg/retry"
	"github.com/cloudwego/kitex/pkg/rpcinfo"
	"github.com/cloudwego/kitex/pkg/transmeta"
	"github.com/cloudwego/kitex/server"
	"github.com/cloudwego/kitex/transport"
	trace "github.com/kitex-contrib/tracer-opentracing"

	"example.com/backend-scaffold/pkg/bound"
	"example.com/backend-scaffold/pkg/middleware"
	"example.com/backend-scaffold/pkg/tracing"
)

// DefaultRPCMaxQPS 是各 RPC 服务的默认每实例请求速率上限。
const DefaultRPCMaxQPS = 1000

type KitexServerSpec struct {
	ServiceName    string
	Addr           string
	ConsulAddr     string
	ConsulEnable   bool
	AdvertiseAddr  string
	MaxConnections int
	CheckInterval  time.Duration
	ExitSignal     func() <-chan error
	// RegistryTags 为注册到 Consul 的可选实例标签。
	RegistryTags map[string]string
	// MaxQPS 来自当前服务自身的 rpc.max-qps，不限制出站客户端请求。
	MaxQPS *int
}

// ResolveRPCMaxQPS 区分缺省与显式关闭，并拒绝会使 Kitex 内部整数溢出的额度。
func ResolveRPCMaxQPS(configured *int) (int, error) {
	if configured == nil {
		return DefaultRPCMaxQPS, nil
	}
	if *configured < 0 || *configured > math.MaxInt32 {
		return 0, fmt.Errorf("rpc.max-qps 必须在 0 到 %d 之间", math.MaxInt32)
	}
	return *configured, nil
}

// NewRPCQPSLimiter 对 10 的倍数保持默认的 100ms 补充周期，其余额度使用 1s，避免整数截断损失额度。
// maxQPS 须先经过 ResolveRPCMaxQPS 校验；关闭限流时不启动补充额度的后台协程。
func NewRPCQPSLimiter(maxQPS int) limiter.RateLimiter {
	if maxQPS == 0 {
		return &limiter.DummyRateLimiter{}
	}
	interval := 100 * time.Millisecond
	if maxQPS%10 != 0 {
		interval = time.Second
	}
	return limiter.NewQPSLimiter(interval, maxQPS)
}

func ListenTCP(bind string) (net.Addr, error) {
	bind = strings.TrimSpace(bind)
	if bind == "" {
		return nil, fmt.Errorf("rpc addr is empty")
	}
	if !strings.Contains(bind, ":") {
		bind = ":" + bind
	}
	if err := ValidateBindAddr(bind); err != nil {
		return nil, err
	}
	host, port, err := net.SplitHostPort(bind)
	if err != nil {
		return nil, err
	}
	if host == "" {
		host = "0.0.0.0"
	}
	return net.ResolveTCPAddr("tcp", net.JoinHostPort(host, port))
}

func KitexServerOptions(serviceName string, addr net.Addr, r kitexregistry.Registry) []server.Option {
	return kitexServerOptions(serviceName, addr, r, DefaultRPCMaxQPS)
}

func kitexServerOptions(serviceName string, addr net.Addr, r kitexregistry.Registry, maxQPS int) []server.Option {
	opts := []server.Option{
		server.WithServerBasicInfo(&rpcinfo.EndpointBasicInfo{ServiceName: serviceName}),
		server.WithMiddleware(middleware.CommonMiddleware),
		server.WithMiddleware(middleware.ServerErrorMiddleware),
		server.WithMetaHandler(transmeta.MetainfoServerHandler),
		server.WithExitWaitTime(5 * time.Second),
		server.WithServiceAddr(addr),
		server.WithLimit(&limit.Option{MaxConnections: 1000}),
		server.WithQPSLimiter(&limiter.DummyRateLimiter{}),
		server.WithSuite(trace.NewServerSuite(tracing.ReceiverTracer(), func(ctx context.Context) string {
			endpoint := rpcinfo.GetRPCInfo(ctx).From()
			return endpoint.ServiceName() + "::" + endpoint.Method()
		})),
		server.WithMiddleware(rpcQPSMiddleware(serviceName, maxQPS)),
		server.WithBoundHandler(bound.NewCpuLimitHandler()),
	}
	if runtime.GOOS == "windows" {
		opts = append(opts, server.WithTransServerFactory(&closingGoNetFactory{}))
	}
	if r != nil {
		opts = append(opts, server.WithRegistry(r))
	}
	return opts
}

func KitexServerOptionsFrom(spec KitexServerSpec) ([]server.Option, error) {
	maxQPS, err := ResolveRPCMaxQPS(spec.MaxQPS)
	if err != nil {
		return nil, err
	}
	addr, err := ListenTCP(spec.Addr)
	if err != nil {
		return nil, err
	}
	var r kitexregistry.Registry
	if spec.ConsulEnable {
		r, err = NewKitexRegistry(spec.ConsulAddr, spec.CheckInterval)
		if err != nil {
			return nil, err
		}
	}
	opts := kitexServerOptions(spec.ServiceName, addr, r, maxQPS)
	if spec.MaxConnections < 0 {
		return nil, fmt.Errorf("RPC 连接上限不得为负数")
	}
	if spec.MaxConnections > 0 {
		opts = append(opts, server.WithLimit(&limit.Option{MaxConnections: spec.MaxConnections}))
	}
	if spec.ExitSignal != nil {
		opts = append(opts, server.WithExitSignal(spec.ExitSignal))
	}
	if r != nil {
		tags := make(map[string]string, len(spec.RegistryTags))
		for k, v := range spec.RegistryTags {
			tags[k] = v
		}
		advertise := strings.TrimSpace(spec.AdvertiseAddr)
		if advertise == "" {
			advertise = AdvertiseAddr(addr.String(), LocalIP())
		}
		if err := ValidateDialAddr(advertise); err != nil {
			return nil, err
		}
		registryAddr, err := net.ResolveTCPAddr("tcp", advertise)
		if err != nil {
			return nil, fmt.Errorf("RPC 广告地址无效: %w", err)
		}
		opts = append(opts, server.WithRegistryInfo(&kitexregistry.Info{
			ServiceName: spec.ServiceName,
			Addr:        registryAddr,
			Tags:        tags,
		}))
	}
	return opts, nil
}

func KitexClientOptions(resolver discovery.Resolver) []client.Option {
	return kitexClientOptions(resolver, false)
}

func kitexClientOptions(resolver discovery.Resolver, disableFailureRetry bool) []client.Option {
	opts := []client.Option{
		client.WithMiddleware(middleware.ClientMiddleware),
		client.WithMiddleware(middleware.ClientErrorMiddleware),
		client.WithTransportProtocol(transport.TTHeaderFramed),
		client.WithMetaHandler(transmeta.MetainfoClientHandler),
		client.WithRPCTimeout(5 * time.Minute),
		client.WithConnectTimeout(2 * time.Second),
		client.WithSuite(trace.NewDefaultClientSuite()),
	}
	if !disableFailureRetry {
		opts = append(opts, client.WithFailureRetry(retry.NewFailurePolicy()))
	}
	if resolver != nil {
		opts = append(opts, client.WithResolver(resolver))
	}
	return opts
}

type KitexClientSpec struct {
	ConsulAddr     string
	ConsulEnable   bool
	DirectAddr     string
	RPCTimeout     time.Duration
	ConnectTimeout time.Duration
	// DisableFailureRetry 由自行管理幂等重放的调用方启用，其他客户端保留失败重试。
	DisableFailureRetry bool
}

func KitexClientOptionsFrom(spec KitexClientSpec) ([]client.Option, error) {
	var resolver discovery.Resolver
	var err error
	if spec.ConsulEnable {
		resolver, err = NewKitexResolver(spec.ConsulAddr)
		if err != nil {
			return nil, err
		}
	}
	if spec.RPCTimeout < 0 || spec.ConnectTimeout < 0 {
		return nil, fmt.Errorf("RPC 超时不得为负数")
	}
	opts := kitexClientOptions(resolver, spec.DisableFailureRetry)
	if spec.RPCTimeout > 0 {
		opts = append(opts, client.WithRPCTimeout(spec.RPCTimeout))
	}
	if spec.ConnectTimeout > 0 {
		opts = append(opts, client.WithConnectTimeout(spec.ConnectTimeout))
	}
	if !spec.ConsulEnable {
		addr := strings.TrimSpace(spec.DirectAddr)
		addr = normalizeDialAddr(addr)
		if err := ValidateDialAddr(addr); err != nil {
			return nil, err
		}
		opts = append(opts, client.WithHostPorts(addr))
	}
	return opts, nil
}

func normalizeDialAddr(addr string) string {
	addr = strings.TrimSpace(addr)
	if strings.HasPrefix(addr, ":") {
		return "127.0.0.1" + addr
	}
	return addr
}
