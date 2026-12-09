package boot

import (
	"bufio"
	"context"
	"fmt"
	"github.com/cloudwego/hertz/pkg/app"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestHertzRealHTTPBudgetRecoveryAndKeepalive(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	h, err := NewHertz(HertzOptions{Listener: listener, Addr: listener.Addr().String(), MaxRequestBodyBytes: 128})
	if err != nil {
		t.Fatal(err)
	}
	h.POST("/echo", func(_ context.Context, c *app.RequestContext) { c.String(200, string(c.Request.Body())) })
	h.GET("/panic", func(context.Context, *app.RequestContext) { panic("private-panic-value") })
	entered, canceled := make(chan struct{}), make(chan struct{})
	h.GET("/wait", func(ctx context.Context, c *app.RequestContext) {
		close(entered)
		select {
		case <-ctx.Done():
			close(canceled)
		case <-time.After(3 * time.Second):
		}
	})
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- RunHertz(ctx, h) }()
	t.Cleanup(func() {
		stop()
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(7 * time.Second):
			t.Error("Hertz 未退出")
		}
	})
	client := &http.Client{Transport: &http.Transport{Proxy: nil}, Timeout: time.Second}
	t.Cleanup(client.CloseIdleConnections)
	base := "http://" + listener.Addr().String()
	deadline := time.Now().Add(3 * time.Second)
	for {
		resp, err := client.Get(base + "/api/health")
		if err == nil {
			io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(err)
		}
	}
	conn, err := net.Dial("tcp", listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	reader := bufio.NewReader(conn)
	for range 4 {
		fmt.Fprint(conn, "GET /api/health HTTP/1.1\r\nHost: test\r\n\r\n")
		resp, err := http.ReadResponse(reader, nil)
		if err != nil {
			t.Fatalf("keepalive 连接提前关闭: %v", err)
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 || resp.Close {
			t.Fatal("keepalive 响应无效")
		}
	}
	for _, tc := range []struct {
		body   string
		status int
	}{{"small", 200}, {strings.Repeat("x", 129), 413}} {
		resp, err := client.Post(base+"/echo", "text/plain", strings.NewReader(tc.body))
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		if resp.StatusCode != tc.status {
			t.Fatalf("请求体上限未生效 status=%d", resp.StatusCode)
		}
	}
	resp, err := client.Get(base + "/panic")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 500 || !strings.Contains(string(body), `"code":500`) || !strings.Contains(string(body), `"reason":"INTERNAL_SERVER_ERROR"`) || strings.Contains(string(body), "private-panic-value") {
		t.Fatalf("recovery 响应无效: %s", body)
	}
	disconnect, err := net.Dial("tcp", listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprint(disconnect, "GET /wait HTTP/1.1\r\nHost: test\r\n\r\n")
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("请求未进入处理器")
	}
	disconnect.Close()
	select {
	case <-canceled:
	case <-time.After(2 * time.Second):
		t.Fatal("断连未取消请求上下文")
	}
	if opts := h.GetOptions(); opts.ReadTimeout != 0 || opts.WriteTimeout != 0 || opts.IdleTimeout != 2*time.Minute {
		t.Fatal("流式超时默认值改变")
	}
}
