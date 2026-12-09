package boot

import (
	"math"
	"strconv"
	"testing"
)

func TestHTTPBodyLimitBoundariesThroughConfigAndConstructor(t *testing.T) {
	cases := []struct {
		name  string
		limit int
		valid bool
	}{
		{"负数", -1, false},
		{"零使用默认值", 0, true},
		{"默认值", 32 << 20, true},
		{"正32位上界", math.MaxInt32, true},
	}
	if strconv.IntSize == 64 {
		overflow := int64(math.MaxInt32) + 1
		cases = append(cases, struct {
			name  string
			limit int
			valid bool
		}{"溢出", int(overflow), false})
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := ServerConf{Name: "test", Addr: ":7900", MaxRequestBodyBytes: tc.limit}
			if err := cfg.Validate(); (err == nil) != tc.valid {
				t.Fatalf("配置校验=%v，期望有效=%v", err, tc.valid)
			}
			h, err := NewHertz(HertzOptions{Addr: "127.0.0.1:7900", MaxRequestBodyBytes: tc.limit})
			if (err == nil) != tc.valid {
				t.Fatalf("直接构造=%v，期望有效=%v", err, tc.valid)
			}
			if h != nil {
				defer h.Close()
				want := tc.limit
				if want == 0 {
					want = 32 << 20
				}
				if got := h.GetOptions().MaxRequestBodySize; got != want {
					t.Fatalf("Hertz请求体上限=%d，期望%d", got, want)
				}
			}
		})
	}
}

func TestConsulAddressAndDiscoveryBoundaries(t *testing.T) {
	for _, addr := range []string{"localhost:8500", "127.0.0.1:8500", "[::1]:8500", "http://localhost:8500", "https://localhost", "http://[::1]:8500"} {
		cfg := RegistryConf{Enable: true, Type: "consul", Address: addr}
		if err := cfg.Validate(); err != nil {
			t.Errorf("拒绝Consul地址 %q: %v", addr, err)
		}
		if _, err := NewConsulClient(addr); err != nil {
			t.Errorf("客户端拒绝Consul地址 %q: %v", addr, err)
		}
	}
	enabled := true
	for _, addr := range []string{"", ":8500", "0.0.0.0:8500", "ftp://localhost:8500", "http://localhost:65536", "http://"} {
		cfg := RegistryConf{Type: "consul", Address: addr}
		if err := cfg.ValidateDiscovery(RPCConf{Discovery: &enabled}); err == nil {
			t.Errorf("覆盖启用发现时接受无效地址 %q", addr)
		}
		if _, err := NewConsulClient(addr); err == nil {
			t.Errorf("客户端接受无效Consul地址 %q", addr)
		}
	}
	if err := (RegistryConf{Type: "consul", Address: "http://localhost:8500"}).ValidateDiscovery(RPCConf{Discovery: &enabled}); err != nil {
		t.Fatal(err)
	}
}
