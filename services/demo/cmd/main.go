package main

import (
	"context"
	"example.com/backend-scaffold/kitex_gen/demo/demoservice"
	"example.com/backend-scaffold/pkg/boot"
	applog "example.com/backend-scaffold/pkg/log"
	"example.com/backend-scaffold/services/demo/config"
	"example.com/backend-scaffold/services/demo/dao"
	"example.com/backend-scaffold/services/demo/logic/item"
	"example.com/backend-scaffold/services/demo/service"
	"flag"
	"log/slog"
	"os"
	"time"
)

func run() error {
	path := boot.ConfigPathFlag("services/demo/resources/config.example.yaml")
	flag.Parse()
	c, err := config.Load(*path)
	if err != nil {
		return err
	}
	boot.InitLog(c.Process.Name, c.Process.Mode, c.Log)
	defer applog.Close()
	closer, err := boot.InitTracing(c.Process.Name, c.Jaeger)
	if err != nil {
		return err
	}
	defer closer.Close()
	var database boot.Database
	ping := func(context.Context) error { return nil }
	if c.Storage.Driver == "postgres" {
		initCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		database, err = boot.InitDB(initCtx, c.Database)
		cancel()
		if err != nil {
			return err
		}
		defer database.Close()
		ping = database.Ping
	}
	stores, err := dao.Init(c.Storage.Driver, database)
	if err != nil {
		return err
	}
	stopHealth, err := boot.StartRPCHealth(c.Health, ping)
	if err != nil {
		return err
	}
	defer stopHealth()
	ctx, stop := boot.SignalContext()
	defer stop()
	opts, err := boot.KitexServerOptionsFrom(boot.KitexServerSpec{
		ServiceName: c.RPC.Name, Addr: c.RPC.Addr, AdvertiseAddr: c.RPC.AdvertiseAddr,
		ConsulAddr: c.Registry.Address, ConsulEnable: boot.ConsulEnabled(c.Registry), CheckInterval: c.Registry.CheckInterval(),
		MaxQPS: c.RPC.MaxQPS, MaxConnections: c.RPC.MaxConnections, ExitSignal: boot.ContextExitSignal(ctx),
	})
	if err != nil {
		return err
	}
	srv := demoservice.NewServer(service.New(item.New(stores.Items)), opts...)
	slog.Info("RPC 服务正在启动", "addr", c.RPC.Addr, "storage", c.Storage.Driver)
	return srv.Run()
}
func main() {
	if err := run(); err != nil {
		slog.Error("RPC 服务退出", "error", err)
		os.Exit(1)
	}
}
