package boot

import (
	"os"
	"path/filepath"
	"runtime/debug"
	"testing"
)

func TestCgroupMemoryLimitAndEnvironmentOverride(t *testing.T) {
	previous := debug.SetMemoryLimit(-1)
	defer debug.SetMemoryLimit(previous)
	path := filepath.Join(t.TempDir(), "memory.max")
	if err := os.WriteFile(path, []byte("1073741824\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOMEMLIMIT", "")
	configureContainerMemoryLimitFrom(path)
	if got := EffectiveMemoryLimit(); got != (1<<30)*80/100 {
		t.Fatalf("cgroup 80%% 软上限=%d", got)
	}
	debug.SetMemoryLimit(512 << 20)
	t.Setenv("GOMEMLIMIT", "512MiB")
	configureContainerMemoryLimitFrom(path)
	if got := EffectiveMemoryLimit(); got != 512<<20 {
		t.Fatalf("覆盖了显式 GOMEMLIMIT: %d", got)
	}
	t.Setenv("GOMEMLIMIT", "")
	for _, invalid := range []string{"max", "1", "1099511627776", "invalid"} {
		if err := os.WriteFile(path, []byte(invalid), 0600); err != nil {
			t.Fatal(err)
		}
		configureContainerMemoryLimitFrom(path)
		if got := EffectiveMemoryLimit(); got != 512<<20 {
			t.Fatalf("接受了错误 cgroup 值 %s", invalid)
		}
	}
}
