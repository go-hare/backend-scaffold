package rpc

import (
	"example.com/backend-scaffold/gateway/config"
	"example.com/backend-scaffold/kitex_gen/demo/demoservice"
	"example.com/backend-scaffold/pkg/boot"
	"time"
)

func New(c config.Config) (demoservice.Client, error) {
	opts, err := boot.KitexClientOptionsFrom(boot.KitexClientSpec{
		ConsulAddr: c.Registry.Address, ConsulEnable: c.Registry.DiscoveryEnabled(c.RPC), DirectAddr: c.RPC.Addr,
		DisableFailureRetry: c.RPC.DisableFailureRetry,
		RPCTimeout:          time.Duration(c.RPC.TimeoutMS) * time.Millisecond,
		ConnectTimeout:      time.Duration(c.RPC.ConnectTimeoutMS) * time.Millisecond,
	})
	if err != nil {
		return nil, err
	}
	return demoservice.NewClient(c.RPC.Name, opts...)
}
