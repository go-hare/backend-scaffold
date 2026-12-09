package main

import (
	"example.com/backend-scaffold/gateway/config"
	"example.com/backend-scaffold/gateway/handlers/demo"
	"example.com/backend-scaffold/gateway/handlers/item"
	"example.com/backend-scaffold/gateway/router"
	"example.com/backend-scaffold/gateway/rpc"
	"example.com/backend-scaffold/pkg/boot"
	applog "example.com/backend-scaffold/pkg/log"
	"flag"
	"fmt"
	"log/slog"
	"os"
)

func run() error {
	path := boot.ConfigPathFlag("gateway/resources/config.example.yaml")
	flag.Parse()
	c, err := config.Load(*path)
	if err != nil {
		return err
	}
	boot.InitLog(c.Server.Name, c.Server.Mode, c.Log)
	defer applog.Close()
	closer, err := boot.InitTracing(c.Server.Name, c.Jaeger)
	if err != nil {
		return err
	}
	defer closer.Close()
	client, err := rpc.New(c)
	if err != nil {
		return fmt.Errorf("创建 RPC client 失败: %w", err)
	}
	h, err := boot.NewHertz(boot.HertzOptions{
		Addr: c.Server.Addr, AdvertiseAddr: c.Server.AdvertiseAddr, ServiceName: c.Server.Name,
		ConsulAddr: c.Registry.Address, ConsulEnable: boot.ConsulEnabled(c.Registry), CheckInterval: c.Registry.CheckInterval(),
		TracingEnabled: true, MaxRequestBodyBytes: c.Server.MaxRequestBodyBytes,
	})
	if err != nil {
		return err
	}
	router.Register(h, item.New(client), demo.New(client), c.JWTSecret)
	ctx, stop := boot.SignalContext()
	defer stop()
	slog.Info("网关正在启动", "addr", c.Server.Addr)
	return boot.RunHertz(ctx, h)
}
func main() {
	if err := run(); err != nil {
		slog.Error("网关退出", "error", err)
		os.Exit(1)
	}
}
