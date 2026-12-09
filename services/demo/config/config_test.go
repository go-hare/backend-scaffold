package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"example.com/backend-scaffold/services/demo/config"
)

func TestStorageAndConsulConfiguration(t *testing.T) {
	for _, tc := range []struct {
		name, yaml string
		valid      bool
	}{
		{"默认内存", "{}\n", true},
		{"Postgres", "storage:\n  driver: postgres\n", true},
		{"未知存储", "storage:\n  driver: sqlite\n", false},
		{"Consul 缺地址", "consul:\n  enabled: true\n", false},
		{"错误监听地址", "addr: :8810\n", false},
		{"空服务名", "service_name: ''\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "demo.yaml")
			if err := os.WriteFile(path, []byte(tc.yaml), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := config.Load(path); (err == nil) != tc.valid {
				t.Fatalf("加载错误 = %v，期望有效 = %v", err, tc.valid)
			}
		})
	}
}
