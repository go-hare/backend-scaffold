package main

import (
	"context"
	"example.com/backend-scaffold/kitex_gen/demo/demoservice"
	"example.com/backend-scaffold/pkg/boot"
	applog "example.com/backend-scaffold/pkg/log"
	"example.com/backend-scaffold/services/demo/config"
	"example.com/backend-scaffold/services/demo/dao"
	"example.com/backend-scaffold/services/demo/logic"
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
	var store dao.Store
	ping := func(context.Context) error { return nil }
	switch c.Storage.Driver {
	case "memory":
		store = dao.NewMemory()
	case "postgres":
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		db, err := boot.OpenPostgres(ctx, c.Database)
		cancel()
		if err != nil {
			return err
		}
		pool, err := db.DB()
		if err != nil {
			return err
		}
		defer pool.Close()
		ping = pool.PingContext
		store = dao.NewPostgres(db)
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
	srv := demoservice.NewServer(service.New(logic.New(store)), opts...)
	slog.Info("RPC 服务正在启动", "addr", c.RPC.Addr, "storage", c.Storage.Driver)
	return srv.Run()
}
func main() {
	if err := run(); err != nil {
		slog.Error("RPC 服务退出", "error", err)
		os.Exit(1)
	}
}
