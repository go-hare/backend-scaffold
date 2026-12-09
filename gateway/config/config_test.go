package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"example.com/backend-scaffold/gateway/config"
)

func TestGatewayDiscoveryOverrideAndDialAddress(t *testing.T) {
	t.Setenv("JWT_SECRET", "76d0c4f84b0951c869ef25bfb31a047f")
	for _, tc := range []struct {
		name, yaml string
		valid      bool
	}{
		{"HTTP空主机监听", "server:\n  addr: :7900\n", true},
		{"客户端空主机归一化", "rpc:\n  addr: :8810\n", true},
		{"客户端通配地址", "rpc:\n  addr: 0.0.0.0:8810\n", false},
		{"HTTP通配广告", "server:\n  advertise-addr: 0.0.0.0:7900\n", false},
		{"发现覆盖缺地址", "rpc:\n  discovery: true\nregistry:\n  enable: false\n", false},
		{"发现覆盖错误地址", "rpc:\n  discovery: true\nregistry:\n  enable: false\n  address: :8500\n", false},
		{"发现覆盖URL地址", "rpc:\n  discovery: true\nregistry:\n  enable: false\n  address: http://127.0.0.1:8500\n", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "gateway.yaml")
			if err := os.WriteFile(path, []byte(tc.yaml), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := config.Load(path); (err == nil) != tc.valid {
				t.Fatalf("配置校验=%v，期望有效=%v", err, tc.valid)
			}
		})
	}
}

func TestLoadRequiresEnvironmentSecret(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gateway.yaml")
	if err := os.WriteFile(path, []byte("{}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("JWT_SECRET", "")
	if _, err := config.Load(path); err == nil {
		t.Fatal("无密钥时加载成功")
	}
	t.Setenv("JWT_SECRET", "76d0c4f84b0951c869ef25bfb31a047f")
	c, err := config.Load(path)
	if err != nil || c.Server.Addr != "127.0.0.1:7900" || c.RPC.Addr != "127.0.0.1:8810" {
		t.Fatalf("默认配置 = %+v，错误 = %v", c, err)
	}
	for _, timeout := range []int{0, 3600001} {
		c.RPC.TimeoutMS = timeout
		if err := c.Validate(); err == nil {
			t.Errorf("接受无效超时 %d", timeout)
		}
	}
	if err := os.WriteFile(path, []byte("jwt_secret: ignored\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := config.Load(path); err == nil {
		t.Fatal("接受 YAML 内的密钥字段")
	}
}
