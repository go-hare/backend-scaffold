package boot

import (
	"fmt"
	"math"
	"os"
	"runtime/debug"
	"strconv"
	"strings"

	"example.com/backend-scaffold/pkg/log"
)

// LogConf 是网关与各 RPC 服务共用的 YAML 日志配置段。
//
//	log:
//	  output: console   # console | file | both
//	  level: info       # 可选：debug | info | warn | error，留空按 mode 推导
//	  path: logs/app.log
//	  max-size: 100     # MB
//	  max-age: 7        # days
//	  max-backups: 5
//	  compress: false
type LogConf struct {
	Output     string `yaml:"output"`
	Encoding   string `yaml:"encoding"`
	Level      string `yaml:"level"`
	Path       string `yaml:"path"`
	MaxSize    int    `yaml:"max-size"`
	MaxAge     int    `yaml:"max-age"`
	MaxBackups int    `yaml:"max-backups"`
	Compress   bool   `yaml:"compress"`
}

func (c LogConf) Validate() error {
	switch c.Output {
	case "", "console", "file", "both":
	default:
		return fmt.Errorf("log.output 无效")
	}
	switch c.Encoding {
	case "", "json", "console":
	default:
		return fmt.Errorf("log.encoding 无效")
	}
	switch c.Level {
	case "", "debug", "info", "warn", "warning", "error":
	default:
		return fmt.Errorf("log.level 无效")
	}
	if (c.Output == "file" || c.Output == "both") && strings.TrimSpace(c.Path) == "" {
		return fmt.Errorf("文件日志需要 log.path")
	}
	if c.MaxSize < 0 || c.MaxAge < 0 || c.MaxBackups < 0 {
		return fmt.Errorf("日志轮转参数不得为负数")
	}
	return nil
}

// InitLog 安装 Hertz zap 日志器到 hlog/klog，配置容器内存软上限，并启用上下文字段提取。
func InitLog(serviceName, mode string, cfg ...LogConf) {
	configureContainerMemoryLimit()
	var c LogConf
	if len(cfg) > 0 {
		c = cfg[0]
	}
	log.Init(log.Config{
		ServiceName: serviceName,
		Mode:        mode,
		Level:       c.Level,
		Output:      c.Output,
		Encoding:    c.Encoding,
		File: log.FileConfig{
			Path:       c.Path,
			MaxSize:    c.MaxSize,
			MaxAge:     c.MaxAge,
			MaxBackups: c.MaxBackups,
			Compress:   c.Compress,
		},
	})
}

func configureContainerMemoryLimit() {
	configureContainerMemoryLimitFrom("/sys/fs/cgroup/memory.max", "/sys/fs/cgroup/memory/memory.limit_in_bytes")
}

func configureContainerMemoryLimitFrom(paths ...string) {
	if strings.TrimSpace(os.Getenv("GOMEMLIMIT")) != "" {
		return
	}
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		text := strings.TrimSpace(string(raw))
		if text == "" || text == "max" {
			continue
		}
		limit, err := strconv.ParseInt(text, 10, 64)
		// 忽略宿主机无限制哨兵值（如 >= 1 TiB）或过小异常值（< 128 MiB）。
		if err != nil || limit < (128<<20) || limit >= (1<<40) {
			continue
		}
		debug.SetMemoryLimit((limit * 80) / 100)
		return
	}
}

// EffectiveMemoryLimit 返回当前进程生效的 Go 软内存上限（来自启动环境变量 GOMEMLIMIT 或容器 cgroup 80%）；
// 未配置软内存上限时返回 0。
func EffectiveMemoryLimit() int64 {
	limit := debug.SetMemoryLimit(-1)
	if limit <= 0 || limit == math.MaxInt64 {
		return 0
	}
	return limit
}
