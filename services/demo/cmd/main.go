package main

import (
	"context"
	"flag"
	"fmt"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"example.com/backend-scaffold/kitex_gen/demo/demoservice"
	applog "example.com/backend-scaffold/pkg/log"
	"example.com/backend-scaffold/pkg/middleware"
	"example.com/backend-scaffold/services/demo/config"
	"example.com/backend-scaffold/services/demo/dao"
	"example.com/backend-scaffold/services/demo/logic"
	"example.com/backend-scaffold/services/demo/service"
	"github.com/cloudwego/kitex/pkg/rpcinfo"
	"github.com/cloudwego/kitex/pkg/transmeta"
	"github.com/cloudwego/kitex/server"
	consul "github.com/kitex-contrib/registry-consul"
)

func run() error {
	path := flag.String("c", "services/demo/resources/config.example.yaml", "YAML 配置路径")
	flag.Parse()
	logger := applog.New("demo")
	c, err := config.Load(*path)
	if err != nil {
		return err
	}
	var store dao.Store
	switch c.Storage.Driver {
	case "memory":
		store = dao.NewMemory()
	case "postgres":
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		pg, pool, err := dao.OpenPostgres(ctx, os.Getenv("DATABASE_DSN"))
		cancel()
		if err != nil {
			return err
		}
		defer pool.Close()
		store = pg
	}
	addr, err := net.ResolveTCPAddr("tcp", c.Addr)
	if err != nil {
		return fmt.Errorf("解析 RPC 地址失败: %w", err)
	}
	exit := make(chan error)
	opts := []server.Option{
		server.WithServiceAddr(addr),
		server.WithServerBasicInfo(&rpcinfo.EndpointBasicInfo{ServiceName: c.ServiceName}),
		server.WithMetaHandler(transmeta.MetainfoServerHandler),
		server.WithMiddleware(middleware.RPCLog(logger)),
		server.WithExitSignal(func() <-chan error { return exit }),
		server.WithExitWaitTime(5 * time.Second),
	}
	if c.Consul.Enabled {
		registry, err := consul.NewConsulRegister(c.Consul.Addr)
		if err != nil {
			return fmt.Errorf("创建 Consul 注册器失败: %w", err)
		}
		opts = append(opts, server.WithRegistry(registry))
	}
	srv := demoservice.NewServer(service.New(logic.New(store)), opts...)
	defer srv.Stop()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	done := make(chan error, 1)
	go func() { done <- srv.Run() }()
	logger.Info("RPC 服务正在启动", "addr", c.Addr, "storage", c.Storage.Driver)
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		close(exit)
		return <-done
	}
}

func main() {
	if err := run(); err != nil {
		applog.New("demo").Error("RPC 服务退出", "error", err)
		os.Exit(1)
	}
}
