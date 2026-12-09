package boot

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/cloudwego/kitex/server"
)

// RPCHealthConf 只监听内部健康探针；地址留空时不启动 HTTP 服务。
type RPCHealthConf struct {
	Addr string `yaml:"addr"`
}

type rpcHealth struct {
	started atomic.Bool
	ping    func(context.Context) error
}

// StartRPCHealth 在 Kitex 启动后开放就绪检查，数据库故障只影响就绪状态。
// 返回的关闭函数由进程在 RPC Run 返回后调用。
func StartRPCHealth(cfg RPCHealthConf, ping func(context.Context) error) (func(), error) {
	addr := strings.TrimSpace(cfg.Addr)
	if addr == "" {
		return func() {}, nil
	}
	if ping == nil {
		return nil, errors.New("RPC health requires a database ping")
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	h := &rpcHealth{ping: ping}
	srv := &http.Server{Handler: h.mux(), ReadHeaderTimeout: 5 * time.Second}
	server.RegisterStartHook(func() { h.started.Store(true) })
	server.RegisterShutdownHook(func() { h.started.Store(false) })
	go func() {
		if err := srv.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("RPC 健康探针退出: %v", err)
		}
	}()
	log.Printf("RPC health listening on %s", listener.Addr())
	return func() {
		h.started.Store(false)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := srv.Shutdown(ctx); err != nil {
			_ = srv.Close()
		}
	}, nil
}

func (h *rpcHealth) mux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, _ *http.Request) {
		writeRPCHealth(w, http.StatusOK, "ok")
	})
	mux.HandleFunc("GET /ready", func(w http.ResponseWriter, r *http.Request) {
		if !h.started.Load() {
			writeRPCHealth(w, http.StatusServiceUnavailable, "RPC is not ready")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), time.Second)
		defer cancel()
		if err := h.ping(ctx); err != nil {
			writeRPCHealth(w, http.StatusServiceUnavailable, "database is not ready")
			return
		}
		writeRPCHealth(w, http.StatusOK, "ok")
	})
	return mux
}

func writeRPCHealth(w http.ResponseWriter, status int, message string) {
	code := 200
	if status != http.StatusOK {
		code = status
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"code": code, "msg": message, "data": nil})
}
