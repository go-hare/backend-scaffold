package boot_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"example.com/backend-scaffold/pkg/boot"
)

func TestStrictYAML(t *testing.T) {
	for _, tc := range []struct {
		name, yaml string
		valid      bool
	}{
		{"正确", "addr: 127.0.0.1:7900\n", true},
		{"未知字段", "adress: 127.0.0.1:7900\n", false},
		{"多个文档", "addr: first\n---\naddr: second\n", false},
		{"类型错误", "addr: [one, two]\n", false},
		{"空文件", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.yaml")
			if err := os.WriteFile(path, []byte(tc.yaml), 0600); err != nil {
				t.Fatal(err)
			}
			var c struct {
				Addr string `yaml:"addr"`
			}
			if err := boot.LoadYAML(path, &c); (err == nil) != tc.valid {
				t.Fatalf("加载错误 = %v，期望有效 = %v", err, tc.valid)
			}
		})
	}
}

func TestAddressBoundaries(t *testing.T) {
	for _, addr := range []string{"localhost:1", "127.0.0.1:65535", "[::1]:7900"} {
		if err := boot.ValidateDialAddr(addr); err != nil {
			t.Errorf("拒绝有效地址 %q: %v", addr, err)
		}
	}
	for _, addr := range []string{"", ":7900", "0.0.0.0:7900", "[::]:7900", "localhost:0", "localhost:65536", "localhost:http", "http://localhost:7900"} {
		if err := boot.ValidateDialAddr(addr); err == nil {
			t.Errorf("接受无效地址 %q", addr)
		}
	}
	for _, addr := range []string{":7900", "0.0.0.0:7900", "[::]:7900", "localhost:7900"} {
		if err := boot.ValidateBindAddr(addr); err != nil {
			t.Errorf("拒绝有效监听地址 %q: %v", addr, err)
		}
	}
	if err := (boot.RegistryConf{Enable: false}).Validate(); err != nil {
		t.Fatal(err)
	}
	if err := (boot.RegistryConf{Enable: true}).Validate(); err == nil {
		t.Fatal("启用 Consul 时接受了空地址")
	}
}

func TestSecretBoundaries(t *testing.T) {
	for _, secret := range []string{"", "short", strings.Repeat("a", 64), "change-me-0123456789-abcdefghijklmnopqrstuvwxyz", "example-0123456789-abcdefghijklmnopqrstuvwxyz"} {
		t.Setenv("JWT_SECRET", secret)
		if _, err := boot.JWTSecret(); err == nil {
			t.Fatal("接受了空值或弱示例密钥")
		}
	}
	t.Setenv("JWT_SECRET", "76d0c4f84b0951c869ef25bfb31a047f")
	if _, err := boot.JWTSecret(); err != nil {
		t.Fatalf("测试随机格式密钥被拒绝: %v", err)
	}
}
