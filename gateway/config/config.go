package config

import "example.com/backend-scaffold/pkg/boot"

type Config struct {
	Server    boot.ServerConf   `yaml:"server"`
	RPC       boot.RPCConf      `yaml:"rpc"`
	Registry  boot.RegistryConf `yaml:"registry"`
	Log       boot.LogConf      `yaml:"log"`
	Jaeger    *boot.JaegerConf  `yaml:"jaeger"`
	JWTSecret []byte            `yaml:"-"`
}

func Load(path string) (Config, error) {
	c := Config{RPC: boot.RPCConf{DisableFailureRetry: true}}
	if err := boot.LoadYAML(path, &c); err != nil {
		return Config{}, err
	}
	boot.NormalizeServer(&c.Server, "gateway", "127.0.0.1:7900")
	boot.NormalizeRPC(&c.RPC, "demo-rpc", "127.0.0.1:8810")
	if c.Registry.Type == "" {
		c.Registry.Type = "consul"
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
	if err := c.Server.Validate(); err != nil {
		return err
	}
	if err := c.RPC.ValidateClient(c.Registry); err != nil {
		return err
	}
	if err := c.Registry.Validate(); err != nil {
		return err
	}
	return c.Log.Validate()
}
