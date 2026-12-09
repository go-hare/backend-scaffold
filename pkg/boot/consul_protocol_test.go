package boot

import (
	"context"
	"encoding/json"
	kitexregistry "github.com/cloudwego/kitex/pkg/registry"
	consulapi "github.com/hashicorp/consul/api"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// 这里只模拟 Consul HTTP 协议，不代表部署过 Consul agent。
func TestConsulACLDiscoveryAndAdvertise(t *testing.T) {
	for _, key := range []string{"CONSUL_HTTP_TOKEN", "CONSUL_TOKEN"} {
		t.Run(key, func(t *testing.T) {
			t.Setenv("CONSUL_HTTP_TOKEN", "")
			t.Setenv("CONSUL_TOKEN", "")
			t.Setenv(key, "protocol-test-token")
			registrations := make(chan consulapi.AgentServiceRegistration, 2)
			consul := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("X-Consul-Token") != "protocol-test-token" {
					t.Error("未发送 ACL token")
					http.Error(w, "forbidden", 403)
					return
				}
				switch r.URL.Path {
				case "/v1/health/service/http-test":
					if !r.URL.Query().Has("passing") {
						t.Error("发现请求没有限定 healthy 实例")
					}
					json.NewEncoder(w).Encode([]*consulapi.ServiceEntry{{Service: &consulapi.AgentService{Port: 0}}, {Node: &consulapi.Node{Address: "10.0.0.8"}, Service: &consulapi.AgentService{Port: 7900}}})
				case "/v1/agent/service/register":
					var registration consulapi.AgentServiceRegistration
					if err := json.NewDecoder(r.Body).Decode(&registration); err != nil {
						t.Error(err)
					}
					registrations <- registration
				default:
					w.WriteHeader(200)
				}
			}))
			defer consul.Close()
			resolver, err := NewConsulHTTPResolver(consul.URL)
			if err != nil {
				t.Fatal(err)
			}
			endpoint, err := resolver.Resolve(context.Background(), "http-test")
			if err != nil || endpoint != "http://10.0.0.8:7900" {
				t.Fatalf("发现结果=%q err=%v", endpoint, err)
			}
			cleanup, err := RegisterHTTPService(consul.URL, "http-test", "gateway:7900", 0)
			if err != nil {
				t.Fatal(err)
			}
			defer cleanup()
			registration := <-registrations
			if registration.Address != "gateway" || registration.Check.Interval != "10s" || registration.Check.Timeout != "5s" || registration.Check.DeregisterCriticalServiceAfter != "1m" || registration.Check.TTL != "" {
				t.Fatalf("HTTP 检查参数=%+v", registration)
			}
			registry, err := NewKitexRegistry(consul.URL)
			if err != nil {
				t.Fatal(err)
			}
			addr, _ := net.ResolveTCPAddr("tcp", "127.0.0.1:8810")
			info := &kitexregistry.Info{ServiceName: "rpc-test", Addr: addr, Weight: 10}
			if err := registry.Register(info); err != nil {
				t.Fatal(err)
			}
			defer registry.Deregister(info)
			registration = <-registrations
			if registration.Check.TCP != "127.0.0.1:8810" || registration.Check.Interval != "5s" || registration.Check.Timeout != "5s" || registration.Check.DeregisterCriticalServiceAfter != "1m" {
				t.Fatalf("RPC 检查参数=%+v", registration.Check)
			}
		})
	}
}

func TestHertzRegistersExactlyOnceAndDeregisters(t *testing.T) {
	registrations, deregistrations := make(chan consulapi.AgentServiceRegistration, 4), make(chan struct{}, 4)
	consul := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/agent/service/register" {
			var registration consulapi.AgentServiceRegistration
			json.NewDecoder(r.Body).Decode(&registration)
			registrations <- registration
		} else {
			deregistrations <- struct{}{}
		}
	}))
	defer consul.Close()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	h, err := NewHertz(HertzOptions{Listener: listener, Addr: listener.Addr().String(), ServiceName: "http-advertise", AdvertiseAddr: "gateway:7900", ConsulEnable: true, ConsulAddr: consul.URL, CheckInterval: 3 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- RunHertz(ctx, h) }()
	select {
	case registration := <-registrations:
		if registration.Address != "gateway" || registration.Port != 7900 || registration.Check.HTTP != "http://gateway:7900/api/health" {
			t.Fatalf("广告地址错误: %+v", registration)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("HTTP 未注册")
	}
	client := &http.Client{Transport: &http.Transport{Proxy: nil}, Timeout: time.Second}
	defer client.CloseIdleConnections()
	resp, err := client.Get("http://" + listener.Addr().String() + "/api/health")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("注册后的真实HTTP响应=%d", resp.StatusCode)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(7 * time.Second):
		t.Fatal("HTTP 未退出")
	}
	if conn, err := net.DialTimeout("tcp", listener.Addr().String(), 100*time.Millisecond); err == nil {
		conn.Close()
		t.Fatal("正常取消后HTTP listener仍可连接")
	}
	select {
	case <-deregistrations:
	default:
		t.Fatal("退出未注销")
	}
	select {
	case <-registrations:
		t.Fatal("公共启动重复注册")
	default:
	}
}
