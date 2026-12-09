package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

type process struct {
	cmd  *exec.Cmd
	log  *os.File
	done chan struct{}
	err  error
}

func childEnvironment(inherited []string, secret string) []string {
	env := make([]string, 0, len(inherited)+1)
	for _, entry := range inherited {
		key, _, _ := strings.Cut(entry, "=")
		key = strings.ToUpper(key)
		if strings.HasPrefix(key, "JAEGER_") || key == "JWT_SECRET" {
			continue
		}
		env = append(env, entry)
	}
	return append(env, "JWT_SECRET="+secret)
}

func start(binary, config, logPath string, env []string) (*process, error) {
	log, err := os.Create(logPath)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(binary, "-c", config)
	cmd.Env = env
	cmd.Stdout, cmd.Stderr = log, log
	if err := cmd.Start(); err != nil {
		log.Close()
		return nil, err
	}
	p := &process{cmd: cmd, log: log, done: make(chan struct{})}
	go func() {
		p.err = cmd.Wait()
		log.Close()
		close(p.done)
	}()
	return p, nil
}

func (p *process) stop() error {
	select {
	case <-p.done:
		return nil
	default:
	}
	if runtime.GOOS == "windows" {
		if err := p.cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
			return err
		}
	} else {
		if err := p.cmd.Process.Signal(syscall.SIGTERM); err != nil && !errors.Is(err, os.ErrProcessDone) {
			return err
		}
	}
	select {
	case <-p.done:
		return nil
	case <-time.After(8 * time.Second):
		if err := p.cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
			return err
		}
		<-p.done
		return nil
	}
}

func freeAddr() (string, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	addr := listener.Addr().String()
	return addr, listener.Close()
}

type envelope struct {
	Code   int             `json:"code"`
	Msg    string          `json:"msg"`
	Data   json.RawMessage `json:"data"`
	Reason string          `json:"reason"`
}

type item struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type probe struct {
	ctx        context.Context
	client     *http.Client
	base       string
	token      string
	wrongToken string
}

func (p probe) request(method, path, body, token string, status, code int) (envelope, http.Header, error) {
	req, err := http.NewRequestWithContext(p.ctx, method, p.base+path, strings.NewReader(body))
	if err != nil {
		return envelope{}, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Request-ID", "forged-request-id")
	req.Header.Set("X-User-ID", "forged-user")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return envelope{}, nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return envelope{}, nil, err
	}
	var result envelope
	if err := json.Unmarshal(data, &result); err != nil {
		return envelope{}, nil, fmt.Errorf("%s %s 不是 JSON: %q", method, path, data)
	}
	var reason string
	switch code {
	case http.StatusBadRequest:
		reason = "INVALID_ARGUMENT"
	case http.StatusUnauthorized:
		reason = "UNAUTHORIZED"
	case http.StatusNotFound:
		reason = "NOT_FOUND"
	case http.StatusMethodNotAllowed:
		reason = "METHOD_NOT_ALLOWED"
	case http.StatusServiceUnavailable:
		reason = "SERVICE_UNAVAILABLE"
	}
	if resp.StatusCode != status || result.Code != code || result.Reason != reason || result.Msg == "" {
		return result, resp.Header, fmt.Errorf("%s %s 返回 HTTP %d，正文 %s，期望 HTTP %d/code %d/reason %q", method, path, resp.StatusCode, data, status, code, reason)
	}
	return result, resp.Header, nil
}

func (p probe) waitReady(gateway *process) error {
	deadline := time.NewTimer(20 * time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	var last error
	for {
		if _, _, err := p.request("GET", "/v1/demo/ping", "", "", 200, 200); err == nil {
			return nil
		} else {
			last = err
		}
		select {
		case <-p.ctx.Done():
			return p.ctx.Err()
		case <-gateway.done:
			return fmt.Errorf("网关提前退出: %v", gateway.err)
		case <-deadline.C:
			return fmt.Errorf("等待真实 RPC 就绪超时: %w", last)
		case <-tick.C:
		}
	}
}

func (p probe) check() (string, error) {
	for _, path := range []string{"/api/health", "/ready"} {
		body, _, err := p.request("GET", path, "", "", 200, 200)
		if err != nil {
			return "", err
		}
		if path == "/ready" && !bytes.Contains(body.Data, []byte(`"scope":"process"`)) {
			return "", fmt.Errorf("/ready 缺少进程级探针范围: %s", body.Data)
		}
	}
	body, header, err := p.request("GET", "/v1/demo/ping", "", "", 200, 200)
	if err != nil {
		return "", err
	}
	var ping struct {
		Message   string `json:"message"`
		RequestID string `json:"request_id"`
	}
	if err := json.Unmarshal(body.Data, &ping); err != nil {
		return "", err
	}
	if ping.Message != "pong" || ping.RequestID == "" || ping.RequestID != header.Get("X-Request-ID") || ping.RequestID == "forged-request-id" {
		return "", fmt.Errorf("真实 RPC ping 或 request_id 传播失败: %+v", ping)
	}
	if _, err := uuid.Parse(ping.RequestID); err != nil {
		return "", fmt.Errorf("request_id 不是 UUID: %w", err)
	}
	if _, _, err := p.request("GET", "/missing-route", "", "", http.StatusNotFound, http.StatusNotFound); err != nil {
		return "", err
	}
	if _, _, err := p.request("POST", "/v1/demo/ping", "", "", http.StatusMethodNotAllowed, http.StatusMethodNotAllowed); err != nil {
		return "", err
	}
	fmt.Println("PASS 公开探针、真实 RPC ping、request_id 传播、404/405 Reason")
	for _, token := range []string{"", p.wrongToken} {
		if _, _, err := p.request("GET", "/v1/items", "", token, http.StatusUnauthorized, http.StatusUnauthorized); err != nil {
			return "", err
		}
	}
	fmt.Println("PASS 无 token 与错误签名被拒绝")
	body, _, err = p.request("POST", "/v1/items", `{"name":"  第一条  "}`, p.token, 200, 200)
	if err != nil {
		return "", err
	}
	var created item
	if err := json.Unmarshal(body.Data, &created); err != nil {
		return "", err
	}
	if _, err := uuid.Parse(created.ID); err != nil || created.Name != "第一条" {
		return "", fmt.Errorf("创建结果错误: %+v", created)
	}
	path := "/v1/items/" + created.ID
	body, _, err = p.request("GET", path, "", p.token, 200, 200)
	if err != nil {
		return "", err
	}
	var read item
	if err := json.Unmarshal(body.Data, &read); err != nil || read != created {
		return "", fmt.Errorf("创建读回不一致: %s", body.Data)
	}
	body, _, err = p.request("PUT", path, `{"name":"  第二条  "}`, p.token, 200, 200)
	if err != nil {
		return "", err
	}
	if err := json.Unmarshal(body.Data, &read); err != nil || read.ID != created.ID || read.Name != "第二条" {
		return "", fmt.Errorf("更新结果错误: %s", body.Data)
	}
	body, _, err = p.request("GET", path, "", p.token, 200, 200)
	if err != nil {
		return "", err
	}
	if err := json.Unmarshal(body.Data, &read); err != nil || read.ID != created.ID || read.Name != "第二条" {
		return "", fmt.Errorf("更新读回错误: %s", body.Data)
	}
	body, _, err = p.request("GET", "/v1/items", "", p.token, 200, 200)
	if err != nil {
		return "", err
	}
	var items []item
	if err := json.Unmarshal(body.Data, &items); err != nil || len(items) != 1 || items[0] != read {
		return "", fmt.Errorf("列表读回错误: %s", body.Data)
	}
	for _, invalid := range []string{`{"name":" "}`, `{"name":"` + strings.Repeat("中", 101) + `"}`, `{"name":7}`, `{"name":"valid","unknown":true}`, `{"name":"valid"} {}`} {
		if _, _, err := p.request("POST", "/v1/items", invalid, p.token, http.StatusBadRequest, http.StatusBadRequest); err != nil {
			return "", err
		}
	}
	if _, _, err := p.request("GET", "/v1/items/invalid", "", p.token, http.StatusBadRequest, http.StatusBadRequest); err != nil {
		return "", err
	}
	if _, _, err := p.request("DELETE", path, "", p.token, 200, 200); err != nil {
		return "", err
	}
	if _, _, err := p.request("GET", path, "", p.token, http.StatusNotFound, http.StatusNotFound); err != nil {
		return "", err
	}
	body, _, err = p.request("GET", "/v1/items", "", p.token, 200, 200)
	if err != nil {
		return "", err
	}
	if err := json.Unmarshal(body.Data, &items); err != nil || len(items) != 0 {
		return "", fmt.Errorf("删除后列表非空: %s", body.Data)
	}
	fmt.Println("PASS JWT CRUD 读回、无效输入、删除后 404")
	return ping.RequestID, nil
}

func run(ctx context.Context) (err error) {
	if _, err := os.Stat("go.mod"); err != nil {
		return fmt.Errorf("请从模板根目录运行 go run ./scripts/smoke")
	}
	dir, err := os.MkdirTemp("", "backend-scaffold-smoke-")
	if err != nil {
		return err
	}
	fmt.Println("验证资料保留在", dir)
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	gatewayBin, demoBin := filepath.Join(dir, "gateway"+ext), filepath.Join(dir, "demo"+ext)
	for _, target := range []struct{ output, pkg string }{{gatewayBin, "./gateway"}, {demoBin, "./services/demo/cmd"}} {
		cmd := exec.CommandContext(ctx, "go", "build", "-buildvcs=false", "-o", target.output, target.pkg)
		if output, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("构建 %s 失败: %w\n%s", target.pkg, err, output)
		}
	}
	rpcAddr, err := freeAddr()
	if err != nil {
		return err
	}
	httpAddr, err := freeAddr()
	if err != nil {
		return err
	}
	for httpAddr == rpcAddr {
		httpAddr, err = freeAddr()
		if err != nil {
			return err
		}
	}
	demoConfig, gatewayConfig := filepath.Join(dir, "demo.yaml"), filepath.Join(dir, "gateway.yaml")
	if err := os.WriteFile(demoConfig, fmt.Appendf(nil, "rpc:\n  addr: %s\n  name: demo-smoke\nstorage:\n  driver: memory\n", rpcAddr), 0600); err != nil {
		return err
	}
	if err := os.WriteFile(gatewayConfig, fmt.Appendf(nil, "server:\n  addr: %s\nrpc:\n  addr: %s\n  name: demo-smoke\n  timeout-ms: 1000\n", httpAddr, rpcAddr), 0600); err != nil {
		return err
	}
	var random [32]byte
	if _, err := rand.Read(random[:]); err != nil {
		return err
	}
	secret := hex.EncodeToString(random[:])
	env := childEnvironment(os.Environ(), secret)
	demoProc, err := start(demoBin, demoConfig, filepath.Join(dir, "demo.log"), env)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, demoProc.stop()) }()
	gatewayProc, err := start(gatewayBin, gatewayConfig, filepath.Join(dir, "gateway.log"), env)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, gatewayProc.stop()) }()
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.RegisteredClaims{Subject: "smoke-user", ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))}).SignedString([]byte(secret))
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{Proxy: nil}}
	defer client.CloseIdleConnections()
	wrongToken, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.RegisteredClaims{Subject: "smoke-user", ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))}).SignedString([]byte(secret + "wrong-key"))
	if err != nil {
		return err
	}
	p := probe{ctx: ctx, client: client, base: "http://" + httpAddr, token: token, wrongToken: wrongToken}
	if err := p.waitReady(gatewayProc); err != nil {
		return err
	}
	requestID, err := p.check()
	if err != nil {
		return err
	}
	if err := demoProc.stop(); err != nil {
		return err
	}
	if _, _, err := p.request("GET", "/v1/demo/ping", "", "", http.StatusServiceUnavailable, http.StatusServiceUnavailable); err != nil {
		return err
	}
	if _, _, err := p.request("GET", "/ready", "", "", 200, 200); err != nil {
		return err
	}
	fmt.Println("PASS 下游退出返回 503，进程探针仍可用")
	if err := gatewayProc.stop(); err != nil {
		return err
	}
	for _, name := range []string{"gateway", "demo"} {
		data, err := os.ReadFile(filepath.Join(dir, name+".log"))
		if err != nil {
			return err
		}
		if !bytes.Contains(data, []byte(requestID)) {
			return fmt.Errorf("%s 日志缺少跨进程 request_id %s", name, requestID)
		}
		if bytes.Contains(data, []byte(`"subject":"forged-user"`)) {
			return fmt.Errorf("%s 信任了伪造身份 Header", name)
		}
		if name == "gateway" && !bytes.Contains(data, []byte(`"subject":"smoke-user"`)) {
			return fmt.Errorf("网关日志缺少 JWT 中的认证身份")
		}
	}
	fmt.Println("PASS 两个进程日志包含同一 request_id，JWT 身份未被 Header 覆盖")
	fmt.Println("PASS 真实子进程已退出，smoke 完成")
	return nil
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "FAIL", err)
		os.Exit(1)
	}
}
