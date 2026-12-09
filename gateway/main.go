package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"example.com/backend-scaffold/gateway/config"
	"example.com/backend-scaffold/gateway/handlers"
	"example.com/backend-scaffold/gateway/router"
	"example.com/backend-scaffold/gateway/rpc"
	applog "example.com/backend-scaffold/pkg/log"
	"example.com/backend-scaffold/pkg/middleware"
	"github.com/cloudwego/hertz/pkg/app/server"
)

func run() error {
	path := flag.String("c", "gateway/resources/config.example.yaml", "YAML 配置路径")
	flag.Parse()
	logger := applog.New("gateway")
	c, err := config.Load(*path)
	if err != nil {
		return err
	}
	client, err := rpc.New(c.RPC, logger)
	if err != nil {
		return fmt.Errorf("创建 RPC client 失败: %w", err)
	}
	h := server.Default(server.WithHostPorts(c.Addr), server.WithMaxRequestBodySize(1<<20), server.WithExitWaitTime(5*time.Second), server.WithHandleMethodNotAllowed(true))
	h.Use(middleware.RequestLog(logger))
	router.Register(h, handlers.New(client), c.JWTSecret)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	done := make(chan error, 1)
	go func() { done <- h.Run() }()
	logger.Info("网关正在启动", "addr", c.Addr)
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := h.Shutdown(shutdownCtx); err != nil {
			return err
		}
		return <-done
	}
}

func main() {
	if err := run(); err != nil {
		applog.New("gateway").Error("网关退出", "error", err)
		os.Exit(1)
	}
}
