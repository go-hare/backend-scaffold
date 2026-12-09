package boot

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cloudwego/hertz/pkg/app/server/registry"
	"github.com/cloudwego/hertz/pkg/common/utils"
	"github.com/cloudwego/kitex/pkg/discovery"
	kitexregistry "github.com/cloudwego/kitex/pkg/registry"
	consulapi "github.com/hashicorp/consul/api"
	kitexconsul "github.com/kitex-contrib/registry-consul"
)

// ConsulHTTPResolver 查询 Consul 中健康的 HTTP 服务实例。
type ConsulHTTPResolver struct{ client *consulapi.Client }

func consulClientConfig(address string) *consulapi.Config {
	cfg := consulapi.DefaultConfig()
	cfg.Address = strings.TrimSpace(address)
	if token := strings.TrimSpace(os.Getenv("CONSUL_HTTP_TOKEN")); token != "" {
		cfg.Token = token
	} else if token := strings.TrimSpace(os.Getenv("CONSUL_TOKEN")); token != "" {
		cfg.Token = token
	}
	return cfg
}

// NewConsulClient 创建复用环境变量鉴权配置的原生 Consul 客户端。
func NewConsulClient(address string) (*consulapi.Client, error) {
	address = strings.TrimSpace(address)
	if err := ValidateConsulAddr(address); err != nil {
		return nil, err
	}
	client, err := consulapi.NewClient(consulClientConfig(address))
	if err != nil {
		return nil, fmt.Errorf("consul client: %w", err)
	}
	return client, nil
}

func NewConsulHTTPResolver(address string) (*ConsulHTTPResolver, error) {
	client, err := NewConsulClient(address)
	if err != nil {
		return nil, err
	}
	return &ConsulHTTPResolver{client: client}, nil
}

func (r *ConsulHTTPResolver) Resolve(ctx context.Context, serviceName string) (string, error) {
	if r == nil || r.client == nil {
		return "", fmt.Errorf("consul http resolver is nil")
	}
	serviceName = strings.TrimSpace(serviceName)
	if serviceName == "" {
		return "", fmt.Errorf("consul service name is empty")
	}
	entries, _, err := r.client.Health().Service(serviceName, "", true, (&consulapi.QueryOptions{}).WithContext(ctx))
	if err != nil {
		return "", fmt.Errorf("resolve consul service %q: %w", serviceName, err)
	}
	for _, entry := range entries {
		if entry == nil || entry.Service == nil || entry.Service.Port <= 0 {
			continue
		}
		host := strings.TrimSpace(entry.Service.Address)
		if host == "" && entry.Node != nil {
			host = strings.TrimSpace(entry.Node.Address)
		}
		if host == "" {
			continue
		}
		return (&url.URL{Scheme: "http", Host: net.JoinHostPort(host, fmt.Sprint(entry.Service.Port))}).String(), nil
	}
	return "", fmt.Errorf("no healthy consul instances for %q", serviceName)
}

// RegisterHTTPService 注册 HTTP 实例并返回注销函数。
func RegisterHTTPService(registryAddr, serviceName, advertiseAddr string, checkInterval time.Duration) (func(), error) {
	cleanup, err := registerHTTPService(context.Background(), registryAddr, serviceName, advertiseAddr, checkInterval)
	if err != nil {
		if cleanup != nil {
			_ = cleanup()
		}
		return nil, err
	}
	return func() { _ = cleanup() }, nil
}

func registerHTTPService(ctx context.Context, registryAddr, serviceName, advertiseAddr string, checkInterval time.Duration) (func() error, error) {
	if err := ValidateDialAddr(advertiseAddr); err != nil {
		return nil, err
	}
	resolver, err := NewConsulHTTPResolver(registryAddr)
	if err != nil {
		return nil, err
	}
	host, port, err := net.SplitHostPort(strings.TrimSpace(advertiseAddr))
	if err != nil || strings.TrimSpace(host) == "" || port == "" {
		return nil, fmt.Errorf("invalid http advertise address %q", advertiseAddr)
	}
	portNum, err := strconv.Atoi(port)
	if err != nil || portNum <= 0 || portNum > 65535 {
		return nil, fmt.Errorf("invalid http advertise port %q", port)
	}
	serviceID := serviceName + "-http-" + port
	check := HTTPServiceCheck(host, portNum, checkInterval)
	registration := &consulapi.AgentServiceRegistration{ID: serviceID, Name: serviceName, Address: host, Port: portNum, Check: check}
	cleanup := func() error {
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return resolver.client.Agent().ServiceDeregisterOpts(serviceID, (&consulapi.QueryOptions{}).WithContext(shutdown))
	}
	if err := resolver.client.Agent().ServiceRegisterOpts(registration, (consulapi.ServiceRegisterOpts{}).WithContext(ctx)); err != nil {
		return cleanup, fmt.Errorf("register consul http service: %w", err)
	}
	return cleanup, nil
}

// HTTPServiceCheck 使用 GET /api/health 检查 HTTP listener。
func HTTPServiceCheck(host string, port int, checkInterval time.Duration) *consulapi.AgentServiceCheck {
	interval := 10 * time.Second
	if checkInterval > 0 {
		interval = checkInterval
	}
	return &consulapi.AgentServiceCheck{
		HTTP:                           (&url.URL{Scheme: "http", Host: net.JoinHostPort(host, strconv.Itoa(port)), Path: "/api/health"}).String(),
		Method:                         "GET",
		Interval:                       interval.String(),
		Timeout:                        "5s",
		DeregisterCriticalServiceAfter: "1m",
	}
}

func NewKitexRegistry(address string, intervals ...time.Duration) (kitexregistry.Registry, error) {
	address = strings.TrimSpace(address)
	if err := ValidateConsulAddr(address); err != nil {
		return nil, err
	}
	interval := 5 * time.Second
	if len(intervals) > 0 && intervals[0] > 0 {
		interval = intervals[0]
	}
	r, err := kitexconsul.NewConsulRegisterWithConfig(consulClientConfig(address), kitexconsul.WithCheck(&consulapi.AgentServiceCheck{Interval: interval.String(), Timeout: "5s", DeregisterCriticalServiceAfter: "1m"}))
	if err != nil {
		return nil, fmt.Errorf("kitex consul register: %w", err)
	}
	return r, nil
}

func NewKitexResolver(address string) (discovery.Resolver, error) {
	address = strings.TrimSpace(address)
	if err := ValidateConsulAddr(address); err != nil {
		return nil, err
	}
	r, err := kitexconsul.NewConsulResolverWithConfig(consulClientConfig(address))
	if err != nil {
		return nil, fmt.Errorf("kitex consul resolver: %w", err)
	}
	return r, nil
}

func NewHertzRegistry(address string) (registry.Registry, error) {
	return NewHertzHTTPRegistry(address, 0)
}

// NewHertzHTTPRegistry 使用主动 HTTP 检查注册 Hertz listener。
func NewHertzHTTPRegistry(address string, checkInterval time.Duration) (registry.Registry, error) {
	address = strings.TrimSpace(address)
	if err := ValidateConsulAddr(address); err != nil {
		return nil, err
	}
	if _, err := NewConsulHTTPResolver(address); err != nil {
		return nil, err
	}
	return &hertzHTTPRegistry{consulAddr: address, checkInterval: checkInterval, registrations: map[string]httpRegistration{}}, nil
}

type httpRegistration struct {
	cleanup    func() error
	registered bool
}

type hertzHTTPRegistry struct {
	consulAddr    string
	checkInterval time.Duration
	mu            sync.Mutex
	registrations map[string]httpRegistration
}

func (r *hertzHTTPRegistry) Register(info *registry.Info) error {
	return r.RegisterContext(context.Background(), info)
}

func (r *hertzHTTPRegistry) RegisterContext(ctx context.Context, info *registry.Info) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if info == nil || info.Addr == nil {
		return fmt.Errorf("registry info is empty")
	}
	key := info.ServiceName + "|" + info.Addr.String()
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.registrations[key].registered {
		return nil
	}
	cleanup, err := registerHTTPService(ctx, r.consulAddr, info.ServiceName, info.Addr.String(), r.checkInterval)
	if cleanup != nil {
		if r.registrations == nil {
			r.registrations = map[string]httpRegistration{}
		}
		r.registrations[key] = httpRegistration{cleanup: cleanup, registered: err == nil}
	}
	return err
}

func (r *hertzHTTPRegistry) Deregister(info *registry.Info) error {
	if info == nil || info.Addr == nil {
		return fmt.Errorf("registry info is empty")
	}
	key := info.ServiceName + "|" + info.Addr.String()
	r.mu.Lock()
	registration := r.registrations[key]
	delete(r.registrations, key)
	r.mu.Unlock()
	if registration.cleanup != nil {
		return registration.cleanup()
	}
	return nil
}

func HertzRegistryInfo(serviceName, advertiseAddr string) *registry.Info {
	return &registry.Info{
		ServiceName: serviceName,
		Addr:        utils.NewNetAddr("tcp", advertiseAddr),
		Weight:      10,
	}
}

func AdvertiseAddr(bind, fallbackHost string) string {
	host, port, err := net.SplitHostPort(strings.TrimSpace(bind))
	if err != nil {
		return bind
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		if fallbackHost == "" {
			fallbackHost = "127.0.0.1"
		}
		host = fallbackHost
	}
	return net.JoinHostPort(host, port)
}

// LocalIP 返回本机非回环 IPv4；未找到时回退到 127.0.0.1。
func LocalIP() string {
	addrs, err := net.InterfaceAddrs()
	if err == nil {
		for _, addr := range addrs {
			if ipNet, ok := addr.(*net.IPNet); ok && !ipNet.IP.IsLoopback() && ipNet.IP.To4() != nil {
				return ipNet.IP.String()
			}
		}
	}
	return "127.0.0.1"
}
