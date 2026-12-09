package boot

import (
	"flag"
	"fmt"
	"gopkg.in/yaml.v3"
	"io"
	"math"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const DefaultConfigPath = "resources/config.example.yaml"

type ProcessConf struct {
	Name string `yaml:"name"`
	Mode string `yaml:"mode"`
}

func (c ProcessConf) Validate() error {
	if strings.TrimSpace(c.Name) == "" {
		return fmt.Errorf("process.name 不能为空")
	}
	return nil
}

func NormalizeProcess(c *ProcessConf, name string) {
	if c.Name == "" {
		c.Name = name
	}
	if c.Mode == "" {
		c.Mode = "release"
	}
}

type ServerConf struct {
	Name                string `yaml:"name"`
	Addr                string `yaml:"addr"`
	AdvertiseAddr       string `yaml:"advertise-addr"`
	Mode                string `yaml:"mode"`
	MaxRequestBodyBytes int    `yaml:"max-request-body-bytes"`
}

type RPCConf struct {
	Name                string `yaml:"name"`
	Addr                string `yaml:"addr"`
	AdvertiseAddr       string `yaml:"advertise-addr"`
	Discovery           *bool  `yaml:"discovery"`
	MaxQPS              *int   `yaml:"max-qps"`
	MaxConnections      int    `yaml:"max-connections"`
	TimeoutMS           int    `yaml:"timeout-ms"`
	ConnectTimeoutMS    int    `yaml:"connect-timeout-ms"`
	DisableFailureRetry bool   `yaml:"disable-failure-retry"`
}

type RegistryConf struct {
	Enable               bool   `yaml:"enable"`
	Type                 string `yaml:"type"`
	Address              string `yaml:"address"`
	CheckIntervalSeconds int    `yaml:"check-interval-seconds"`
}

type DatabaseConf struct {
	DSN                    string `yaml:"-"`
	DirectDSN              string `yaml:"-"`
	MaxOpenConns           int    `yaml:"max-open-conns"`
	MaxIdleConns           int    `yaml:"max-idle-conns"`
	ConnMaxIdleSeconds     int    `yaml:"conn-max-idle-seconds"`
	ConnMaxLifetimeSeconds int    `yaml:"conn-max-lifetime-seconds"`
	SQLLogLevel            string `yaml:"sql-log-level"`
}

func (c DatabaseConf) EffectiveDirectDSN() string {
	if direct := strings.TrimSpace(c.DirectDSN); direct != "" {
		return direct
	}
	return strings.TrimSpace(c.DSN)
}

func DatabaseFromEnv(c DatabaseConf) DatabaseConf {
	c.DSN = strings.TrimSpace(os.Getenv("DATABASE_DSN"))
	c.DirectDSN = strings.TrimSpace(os.Getenv("DATABASE_DIRECT_DSN"))
	return c
}

func ConfigPathFlag(defaultPath string) *string {
	if strings.TrimSpace(defaultPath) == "" {
		defaultPath = DefaultConfigPath
	}
	return flag.String("c", defaultPath, "YAML 配置路径")
}

func LoadYAML(path string, config any) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("打开配置失败: %w", err)
	}
	defer f.Close()
	decoder := yaml.NewDecoder(f)
	decoder.KnownFields(true)
	if err := decoder.Decode(config); err != nil {
		return fmt.Errorf("解析配置失败: %w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return fmt.Errorf("配置必须只有一个 YAML 文档")
	}
	return nil
}

func NormalizeServer(c *ServerConf, name, addr string) {
	if c.Name == "" {
		c.Name = name
	}
	if c.Addr == "" {
		c.Addr = addr
	}
	if c.Mode == "" {
		c.Mode = "release"
	}
	if c.MaxRequestBodyBytes == 0 {
		c.MaxRequestBodyBytes = 32 << 20
	}
}
func NormalizeRPC(c *RPCConf, name, addr string) {
	if c.Name == "" {
		c.Name = name
	}
	if c.Addr == "" {
		c.Addr = addr
	}
	if c.TimeoutMS == 0 {
		c.TimeoutMS = 300000
	}
	if c.ConnectTimeoutMS == 0 {
		c.ConnectTimeoutMS = 2000
	}
	if c.MaxConnections == 0 {
		c.MaxConnections = 1000
	}
}
func ConsulEnabled(c RegistryConf) bool { return c.Enable && strings.EqualFold(c.Type, "consul") }
func (c RegistryConf) DiscoveryEnabled(r RPCConf) bool {
	if r.Discovery != nil {
		return *r.Discovery
	}
	return ConsulEnabled(c)
}
func (c RegistryConf) CheckInterval() time.Duration {
	return time.Duration(c.CheckIntervalSeconds) * time.Second
}
func (c RegistryConf) Validate() error {
	if c.CheckIntervalSeconds < 0 {
		return fmt.Errorf("registry.check-interval-seconds 不得为负数")
	}
	if !c.Enable {
		return nil
	}
	if !strings.EqualFold(c.Type, "consul") {
		return fmt.Errorf("registry.type 必须为 consul")
	}
	return ValidateConsulAddr(c.Address)
}
func (c RegistryConf) ValidateDiscovery(r RPCConf) error {
	if !c.DiscoveryEnabled(r) {
		return nil
	}
	if !strings.EqualFold(c.Type, "consul") {
		return fmt.Errorf("服务发现要求 registry.type 为 consul")
	}
	return ValidateConsulAddr(c.Address)
}
func ValidateConsulAddr(addr string) error {
	addr = strings.TrimSpace(addr)
	if strings.Contains(addr, "://") {
		u, err := url.Parse(addr)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.RawQuery != "" || u.Fragment != "" {
			return fmt.Errorf("Consul 地址必须为 host:port 或 HTTP(S) URL")
		}
		host := u.Host
		if u.Port() == "" {
			port := "80"
			if u.Scheme == "https" {
				port = "443"
			}
			host = net.JoinHostPort(u.Hostname(), port)
		}
		return ValidateDialAddr(host)
	}
	return ValidateDialAddr(addr)
}
func (c ServerConf) Validate() error {
	if strings.TrimSpace(c.Name) == "" {
		return fmt.Errorf("server.name 不能为空")
	}
	if err := ValidateBindAddr(c.Addr); err != nil {
		return fmt.Errorf("HTTP 地址无效: %w", err)
	}
	if c.AdvertiseAddr != "" {
		if err := ValidateDialAddr(c.AdvertiseAddr); err != nil {
			return err
		}
	}
	return ValidateMaxRequestBodyBytes(c.MaxRequestBodyBytes)
}
func ValidateMaxRequestBodyBytes(limit int) error {
	if limit < 0 || limit > math.MaxInt32 {
		return fmt.Errorf("HTTP 请求体上限必须在 0 到 %d 之间，0 使用默认值", math.MaxInt32)
	}
	return nil
}
func (c RPCConf) Validate() error {
	if strings.TrimSpace(c.Name) == "" {
		return fmt.Errorf("rpc.name 不能为空")
	}
	if err := ValidateBindAddr(c.Addr); err != nil {
		return fmt.Errorf("RPC 地址无效: %w", err)
	}
	if c.AdvertiseAddr != "" {
		if err := ValidateDialAddr(c.AdvertiseAddr); err != nil {
			return err
		}
	}
	if _, err := ResolveRPCMaxQPS(c.MaxQPS); err != nil {
		return err
	}
	if c.TimeoutMS < 1 || c.TimeoutMS > 3600000 || c.ConnectTimeoutMS < 1 || c.ConnectTimeoutMS > 60000 || c.MaxConnections < 0 {
		return fmt.Errorf("RPC 超时或连接上限无效")
	}
	return nil
}
func (c RPCConf) ValidateClient(registry RegistryConf) error {
	if err := c.Validate(); err != nil {
		return err
	}
	if err := registry.ValidateDiscovery(c); err != nil {
		return err
	}
	if !registry.DiscoveryEnabled(c) {
		return ValidateDialAddr(normalizeDialAddr(c.Addr))
	}
	return nil
}
func (c DatabaseConf) Validate() error {
	if c.MaxOpenConns < 0 || c.MaxIdleConns < 0 || c.ConnMaxIdleSeconds < 0 || c.ConnMaxLifetimeSeconds < 0 || (c.MaxOpenConns > 0 && c.MaxIdleConns > c.MaxOpenConns) {
		return fmt.Errorf("PostgreSQL 连接池参数无效")
	}
	switch c.SQLLogLevel {
	case "", "silent", "error", "warn", "info":
	default:
		return fmt.Errorf("database.sql-log-level 无效")
	}
	return nil
}
func ValidateBindAddr(addr string) error {
	host, port, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil || strings.ContainsAny(host, " /\\\t\r\n") {
		return fmt.Errorf("监听地址必须为 host:port 或 :port")
	}
	p, err := strconv.Atoi(port)
	if err != nil || p < 1 || p > 65535 {
		return fmt.Errorf("端口必须在 1 到 65535 之间")
	}
	return nil
}
func ValidateDialAddr(addr string) error {
	if err := ValidateBindAddr(addr); err != nil {
		return err
	}
	host, _, _ := net.SplitHostPort(strings.TrimSpace(addr))
	ip := net.ParseIP(host)
	if host == "" || (ip != nil && ip.IsUnspecified()) {
		return fmt.Errorf("拨号或广告地址必须包含非通配主机")
	}
	return nil
}
func JWTSecret() ([]byte, error) {
	secret := os.Getenv("JWT_SECRET")
	lower := strings.ToLower(secret)
	unique := make(map[rune]bool)
	for _, r := range secret {
		unique[r] = true
	}
	if len(secret) < 32 || len(unique) < 8 || strings.Contains(lower, "change-me") || strings.Contains(lower, "example") || strings.Contains(lower, "your-secret") {
		return nil, fmt.Errorf("JWT_SECRET 需要至少 32 字节的随机密钥，不能使用示例值")
	}
	return []byte(secret), nil
}
