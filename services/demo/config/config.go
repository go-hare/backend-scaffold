package config

import (
	"fmt"
	"strings"

	"example.com/backend-scaffold/pkg/boot"
)

type Storage struct {
	Driver string `yaml:"driver"`
}

type Config struct {
	Addr        string      `yaml:"addr"`
	ServiceName string      `yaml:"service_name"`
	Consul      boot.Consul `yaml:"consul"`
	Storage     Storage     `yaml:"storage"`
}

func Load(path string) (Config, error) {
	c := Config{Addr: "127.0.0.1:8810", ServiceName: "demo-rpc", Storage: Storage{Driver: "memory"}}
	if err := boot.LoadYAML(path, &c); err != nil {
		return Config{}, err
	}
	if err := c.Validate(); err != nil {
		return Config{}, err
	}
	return c, nil
}

func (c Config) Validate() error {
	if err := boot.ValidateAddr(c.Addr); err != nil {
		return fmt.Errorf("RPC 监听地址无效: %w", err)
	}
	if strings.TrimSpace(c.ServiceName) == "" {
		return fmt.Errorf("服务名不能为空")
	}
	if c.Storage.Driver != "memory" && c.Storage.Driver != "postgres" {
		return fmt.Errorf("storage.driver 必须为 memory 或 postgres")
	}
	return c.Consul.Validate()
}
