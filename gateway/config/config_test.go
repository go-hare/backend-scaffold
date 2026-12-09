package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"example.com/backend-scaffold/gateway/config"
)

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
	if err != nil || c.Addr != "127.0.0.1:7900" || c.RPC.Addr != "127.0.0.1:8810" {
		t.Fatalf("默认配置 = %+v，错误 = %v", c, err)
	}
	for _, timeout := range []int{0, 60001} {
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
