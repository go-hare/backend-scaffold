package config

import (
	"example.com/backend-scaffold/pkg/boot"
	"fmt"
)

type Storage struct {
	Driver string `yaml:"driver"`
}
type Config struct {
	Process  boot.ProcessConf   `yaml:"process"`
	RPC      boot.RPCConf       `yaml:"rpc"`
	Registry boot.RegistryConf  `yaml:"registry"`
	Storage  Storage            `yaml:"storage"`
	Database boot.DatabaseConf  `yaml:"database"`
	Health   boot.RPCHealthConf `yaml:"health"`
	Log      boot.LogConf       `yaml:"log"`
	Jaeger   *boot.JaegerConf   `yaml:"jaeger"`
}

func Load(path string) (Config, error) {
	c := Config{Storage: Storage{Driver: "memory"}, Database: boot.DatabaseConf{MaxOpenConns: 10, MaxIdleConns: 2, ConnMaxLifetimeSeconds: 1800, SQLLogLevel: "warn"}}
	if err := boot.LoadYAML(path, &c); err != nil {
		return Config{}, err
	}
	boot.NormalizeProcess(&c.Process, "demo")
	boot.NormalizeRPC(&c.RPC, "demo-rpc", "127.0.0.1:8810")
	if c.Registry.Type == "" {
		c.Registry.Type = "consul"
	}
	c.Database = boot.DatabaseFromEnv(c.Database)
	if err := c.Validate(); err != nil {
		return Config{}, err
	}
	return c, nil
}
func (c Config) Validate() error {
	if err := c.Process.Validate(); err != nil {
		return err
	}
	if c.Storage.Driver != "memory" && c.Storage.Driver != "postgres" {
		return fmt.Errorf("storage.driver 必须为 memory 或 postgres")
	}
	if c.Storage.Driver == "postgres" && c.Database.DSN == "" {
		return fmt.Errorf("使用 Postgres 时必须设置 DATABASE_DSN")
	}
	if err := c.RPC.Validate(); err != nil {
		return err
	}
	if c.Health.Addr != "" {
		if err := boot.ValidateBindAddr(c.Health.Addr); err != nil {
			return err
		}
	}
	if err := c.Registry.Validate(); err != nil {
		return err
	}
	if err := c.Database.Validate(); err != nil {
		return err
	}
	return c.Log.Validate()
}
