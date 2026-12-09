package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"example.com/backend-scaffold/services/demo/config"
)

func TestStorageAndConsulConfiguration(t *testing.T) {
	t.Setenv("DATABASE_DSN", "host=127.0.0.1 port=5432 user=test dbname=test sslmode=disable")
	t.Setenv("DATABASE_DIRECT_DSN", "")
	for _, tc := range []struct {
		name, yaml string
		valid      bool
	}{
		{"默认内存", "{}\n", true},
		{"Postgres", "storage:\n  driver: postgres\n", true},
		{"未知存储", "storage:\n  driver: sqlite\n", false},
		{"Consul 缺地址", "registry:\n  enable: true\n", false},
		{"空主机监听", "rpc:\n  addr: :8810\n", true},
		{"错误监听地址", "rpc:\n  addr: :0\n", false},
		{"失效HTTP配置", "server:\n  addr: 127.0.0.1:7900\n", false},
		{"进程配置不接受监听", "process:\n  addr: 127.0.0.1:7900\n", false},
		{"进程配置不接受HTTP上限", "process:\n  max-request-body-bytes: 1024\n", false},
		{"空进程名", "process:\n  name: '  '\n", false},
		{"明确进程配置", "process:\n  name: custom-demo\n  mode: debug\n", true},
		{"空服务名", "rpc:\n  name: '  '\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "demo.yaml")
			if err := os.WriteFile(path, []byte(tc.yaml), 0600); err != nil {
				t.Fatal(err)
			}
			cfg, err := config.Load(path)
			if (err == nil) != tc.valid {
				t.Fatalf("加载错误 = %v，期望有效 = %v", err, tc.valid)
			}
			if tc.name == "明确进程配置" && (cfg.Process.Name != "custom-demo" || cfg.Process.Mode != "debug") {
				t.Fatalf("进程配置未保留: %+v", cfg.Process)
			}
		})
	}
}
