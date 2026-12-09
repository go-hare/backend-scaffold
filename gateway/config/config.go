package config

import (
	"fmt"
	"strings"

	"example.com/backend-scaffold/pkg/boot"
)

type RPC struct {
	Addr        string      `yaml:"addr"`
	ServiceName string      `yaml:"service_name"`
	TimeoutMS   int         `yaml:"timeout_ms"`
	Consul      boot.Consul `yaml:"consul"`
}

type Config struct {
	Addr      string `yaml:"addr"`
	RPC       RPC    `yaml:"rpc"`
	JWTSecret []byte `yaml:"-"`
}

func Load(path string) (Config, error) {
	c := Config{
		Addr: "127.0.0.1:7900",
		RPC:  RPC{Addr: "127.0.0.1:8810", ServiceName: "demo-rpc", TimeoutMS: 2000},
	}
	if err := boot.LoadYAML(path, &c); err != nil {
		return Config{}, err
	}
	if err := c.Validate(); err != nil {
		return Config{}, err
	}
	secret, err := boot.JWTSecret()
	if err != nil {
		return Config{}, err
	}
	c.JWTSecret = secret
	return c, nil
}

func (c Config) Validate() error {
	if err := boot.ValidateAddr(c.Addr); err != nil {
		return fmt.Errorf("HTTP 地址无效: %w", err)
	}
	if err := c.RPC.Consul.Validate(); err != nil {
		return err
	}
	if !c.RPC.Consul.Enabled {
		if err := boot.ValidateAddr(c.RPC.Addr); err != nil {
			return fmt.Errorf("RPC 直连地址无效: %w", err)
		}
	}
	if strings.TrimSpace(c.RPC.ServiceName) == "" || c.RPC.TimeoutMS < 1 || c.RPC.TimeoutMS > 60000 {
		return fmt.Errorf("RPC 服务名不能为空，超时必须在 1 到 60000 毫秒之间")
	}
	return nil
}
