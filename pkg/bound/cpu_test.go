package bound

import (
	"context"
	"testing"
)

func TestHighCPUOnlyWarns(t *testing.T) {
	handler := cpuLimitHandler{sample: func() float64 { return 99 }}
	ctx := context.WithValue(context.Background(), struct{}{}, "test")
	got, err := handler.OnRead(ctx, nil)
	if err != nil || got != ctx {
		t.Fatalf("高 CPU 关闭了连接: %v", err)
	}
	if sample := cpuPercent(); sample < 0 || sample > 100 {
		t.Fatalf("CPU 采样值无效: %f", sample)
	}
}
