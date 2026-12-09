package rpc

import (
	"log/slog"
	"time"

	"example.com/backend-scaffold/gateway/config"
	"example.com/backend-scaffold/kitex_gen/demo/demoservice"
	"example.com/backend-scaffold/pkg/middleware"
	"github.com/cloudwego/kitex/client"
	"github.com/cloudwego/kitex/pkg/transmeta"
	"github.com/cloudwego/kitex/transport"
	consul "github.com/kitex-contrib/registry-consul"
)

func New(c config.RPC, logger *slog.Logger) (demoservice.Client, error) {
	opts := []client.Option{
		client.WithTransportProtocol(transport.TTHeaderFramed),
		client.WithMetaHandler(transmeta.MetainfoClientHandler),
		client.WithRPCTimeout(time.Duration(c.TimeoutMS) * time.Millisecond),
		client.WithConnectTimeout(time.Second),
		client.WithMiddleware(middleware.RPCLog(logger)),
	}
	if c.Consul.Enabled {
		resolver, err := consul.NewConsulResolver(c.Consul.Addr)
		if err != nil {
			return nil, err
		}
		opts = append(opts, client.WithResolver(resolver))
	} else {
		opts = append(opts, client.WithHostPorts(c.Addr))
	}
	return demoservice.NewClient(c.ServiceName, opts...)
}
