package boot

import (
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"

	"github.com/opentracing/opentracing-go"
	"github.com/uber/jaeger-client-go"
	jaegercfg "github.com/uber/jaeger-client-go/config"
)

// JaegerConf 为可选的 HTTP collector 和采样配置。
type JaegerConf struct {
	Endpoint     string  `yaml:"endpoint"`
	SamplerType  string  `yaml:"sampler-type"`
	SamplerParam float64 `yaml:"sampler-param"`
}

type noopCloser struct{}

func (noopCloser) Close() error { return nil }

// InitTracing 在配置或 Jaeger 环境变量存在时初始化；调用方拥有返回的 closer。
func InitTracing(service string, cfg *JaegerConf) (io.Closer, error) {
	if cfg != nil {
		return InitJaeger(service, *cfg)
	}
	for _, entry := range os.Environ() {
		if strings.HasPrefix(entry, "JAEGER_") {
			return InitJaeger(service)
		}
	}
	return noopCloser{}, nil
}

// InitJaeger 在数据库和 RPC 构造前运行。调用方关闭 closer 以导出 spans。
// 未传显式配置时使用 Jaeger 环境变量。
func InitJaeger(service string, configs ...JaegerConf) (io.Closer, error) {
	var cfg *jaegercfg.Configuration
	if len(configs) == 0 {
		var err error
		cfg, err = jaegercfg.FromEnv()
		if err != nil {
			return nil, fmt.Errorf("Jaeger 环境配置无效: %w", err)
		}
	} else {
		conf := configs[0]
		endpoint := strings.TrimSpace(conf.Endpoint)
		u, err := url.Parse(endpoint)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
			return nil, fmt.Errorf("jaeger.endpoint 必须为绝对 HTTP(S) collector URL")
		}
		samplerType, samplerParam := strings.TrimSpace(conf.SamplerType), conf.SamplerParam
		if samplerType == "" {
			samplerType, samplerParam = jaeger.SamplerTypeConst, 1
		}
		cfg = &jaegercfg.Configuration{
			Sampler:  &jaegercfg.SamplerConfig{Type: samplerType, Param: samplerParam},
			Reporter: &jaegercfg.ReporterConfig{CollectorEndpoint: endpoint},
		}
	}
	cfg.ServiceName = service
	tracer, closer, err := cfg.NewTracer(jaegercfg.Logger(jaeger.StdLogger))
	if err != nil {
		return nil, fmt.Errorf("Jaeger 初始化失败: %w", err)
	}
	opentracing.SetGlobalTracer(tracer)
	return closer, nil
}
