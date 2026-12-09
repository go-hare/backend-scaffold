package boot

import (
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

type Consul struct {
	Enabled bool   `yaml:"enabled"`
	Addr    string `yaml:"addr"`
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

func ValidateAddr(addr string) error {
	host, port, err := net.SplitHostPort(addr)
	if err != nil || strings.TrimSpace(host) == "" {
		return fmt.Errorf("地址必须为 host:port")
	}
	p, err := strconv.Atoi(port)
	if err != nil || p < 1 || p > 65535 {
		return fmt.Errorf("端口必须在 1 到 65535 之间")
	}
	return nil
}

func (c Consul) Validate() error {
	if c.Enabled {
		if err := ValidateAddr(c.Addr); err != nil {
			return fmt.Errorf("Consul 地址无效: %w", err)
		}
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
