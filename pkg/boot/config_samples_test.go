package boot_test

import (
	gatewayconfig "example.com/backend-scaffold/gateway/config"
	"example.com/backend-scaffold/pkg/boot"
	democonfig "example.com/backend-scaffold/services/demo/config"
	"path/filepath"
	"testing"
)

func TestAllConfigurationSamplesLoad(t *testing.T) {
	t.Setenv("JWT_SECRET", "76d0c4f84b0951c869ef25bfb31a047f")
	t.Setenv("DATABASE_DSN", "host=127.0.0.1 port=5432 user=test dbname=test sslmode=disable")
	t.Setenv("DATABASE_DIRECT_DSN", "")
	for _, name := range []string{"example", "container", "observability"} {
		path := filepath.Join("..", "..", "gateway", "resources", "config."+name+".yaml")
		cfg, err := gatewayconfig.Load(path)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		if !cfg.RPC.DisableFailureRetry {
			t.Fatal("CRUD 样例启用了自动重试")
		}
	}
	for _, name := range []string{"example", "container", "postgres", "observability"} {
		path := filepath.Join("..", "..", "services", "demo", "resources", "config."+name+".yaml")
		if _, err := democonfig.Load(path); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
	}
}

func TestDirectDSNFallbackAndDiscoveryOverride(t *testing.T) {
	cfg := boot.DatabaseConf{DSN: "  postgres://pool:6432/demo  "}
	if got := cfg.EffectiveDirectDSN(); got != "postgres://pool:6432/demo" {
		t.Fatal(got)
	}
	cfg.DirectDSN = "  postgres://direct:5432/demo  "
	if got := cfg.EffectiveDirectDSN(); got != "postgres://direct:5432/demo" {
		t.Fatal(got)
	}
	registry := boot.RegistryConf{Enable: true, Type: "consul"}
	if !registry.DiscoveryEnabled(boot.RPCConf{}) {
		t.Fatal("发现没有继承 registry.enable")
	}
	disabled := false
	if registry.DiscoveryEnabled(boot.RPCConf{Discovery: &disabled}) || !boot.ConsulEnabled(registry) {
		t.Fatal("发现覆盖改变了服务注册")
	}
}
