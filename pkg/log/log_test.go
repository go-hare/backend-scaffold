package log

import (
	"bytes"
	"context"
	"strings"
	"testing"

	hertzzap "github.com/hertz-contrib/logger/zap"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

func TestWithUnwrapsContextKVs(t *testing.T) {
	ctx := With(context.Background(),
		KeyRequestID, "req-1",
		"user_id", int64(42),
		"foo", "bar",
	)
	ctx = With(ctx, KeyWorkspaceID, int64(9))

	got := map[string]any{}
	kvs := Fields(ctx)
	if len(kvs)%2 != 0 {
		t.Fatalf("odd kv list: %#v", kvs)
	}
	for i := 0; i < len(kvs); i += 2 {
		k, _ := kvs[i].(string)
		got[k] = kvs[i+1]
	}
	if got["request_id"] != "req-1" {
		t.Fatalf("request_id=%v", got["request_id"])
	}
	if got["user_id"] != int64(42) {
		t.Fatalf("user_id=%v", got["user_id"])
	}
	if got["foo"] != "bar" {
		t.Fatalf("foo=%v", got["foo"])
	}
	if got["workspace_id"] != int64(9) {
		t.Fatalf("workspace_id=%v", got["workspace_id"])
	}
	if Get(ctx, KeyRequestID) != "req-1" {
		t.Fatalf("Get request_id")
	}
	if ctx.Value(hertzzap.ExtraKey(KeyRequestID)) != "req-1" {
		t.Fatal("hertz ExtraKey missing")
	}
}

func TestWithOverwritesSameKey(t *testing.T) {
	ctx := With(context.Background(), KeyRequestID, "old", "shop", "a")
	ctx = With(ctx, KeyRequestID, "new", "shop", "b")

	if Get(ctx, KeyRequestID) != "new" {
		t.Fatalf("Get=%v", Get(ctx, KeyRequestID))
	}
	if ctx.Value(hertzzap.ExtraKey(KeyRequestID)) != "new" {
		t.Fatalf("ExtraKey=%v", ctx.Value(hertzzap.ExtraKey(KeyRequestID)))
	}

	got := map[string]any{}
	kvs := Fields(ctx)
	for i := 0; i+1 < len(kvs); i += 2 {
		k, _ := kvs[i].(string)
		got[k] = kvs[i+1]
	}
	if got["request_id"] != "new" {
		t.Fatalf("Fields request_id=%v", got["request_id"])
	}
	if got["shop"] != "b" {
		t.Fatalf("Fields shop=%v", got["shop"])
	}
}

func TestInfoContextWritesContextFields(t *testing.T) {
	var buf bytes.Buffer
	enc := zapcore.NewJSONEncoder(zap.NewProductionEncoderConfig())
	core := zapcore.NewCore(enc, zapcore.AddSync(&buf), zap.DebugLevel)
	zl := zap.New(core)
	mu.Lock()
	zapLogger = zl
	sugar = zl.WithOptions(zap.AddCallerSkip(1)).Sugar()
	extraKeys = DefaultExtraKeys()
	mu.Unlock()

	ctx := With(context.Background(), KeyRequestID, "rid-9", "shop", "tiktok")
	InfoContext(ctx, "hello", "step", 1)

	out := buf.String()
	for _, want := range []string{`"msg":"hello"`, `"request_id":"rid-9"`, `"shop":"tiktok"`, `"step":1`} {
		if !strings.Contains(out, want) {
			t.Fatalf("log missing %s\n%s", want, out)
		}
	}
}

func TestKnownKeyWithoutWith(t *testing.T) {
	ctx := context.WithValue(context.Background(), KeyTraceID, "tid-1")
	kvs := Fields(ctx)
	found := false
	for i := 0; i+1 < len(kvs); i += 2 {
		if kvs[i] == "trace_id" && kvs[i+1] == "tid-1" {
			found = true
		}
	}
	if !found {
		t.Fatalf("trace_id not extracted: %#v", kvs)
	}
}

func TestErrorContextWritesContextFields(t *testing.T) {
	Init(Config{
		ServiceName: "test",
		Mode:        "test",
		Output:      "test",
	})
	ErrorContext(context.Background(), "hello", "step", struct {
		Foo string
		Bar int
	}{
		Foo: "foo",
		Bar: 1,
	})
}

func TestResolveLevelRespectsExplicitOverride(t *testing.T) {
	cases := []struct {
		mode     string
		level    string
		wantZap  zapcore.Level
		wantSlog string
	}{
		{mode: "dev", level: "", wantZap: zapcore.DebugLevel, wantSlog: "DEBUG"},
		{mode: "pre", level: "", wantZap: zapcore.DebugLevel, wantSlog: "DEBUG"},
		{mode: "release", level: "", wantZap: zapcore.InfoLevel, wantSlog: "INFO"},
		{mode: "dev", level: "info", wantZap: zapcore.InfoLevel, wantSlog: "INFO"},
		{mode: "pre", level: "warn", wantZap: zapcore.WarnLevel, wantSlog: "WARN"},
		{mode: "release", level: "debug", wantZap: zapcore.DebugLevel, wantSlog: "DEBUG"},
		{mode: "dev", level: "error", wantZap: zapcore.ErrorLevel, wantSlog: "ERROR"},
	}
	for _, tc := range cases {
		z, s := resolveLevel(tc.mode, tc.level)
		if z != tc.wantZap || s.String() != tc.wantSlog {
			t.Fatalf("mode=%q level=%q: got (%v,%v), want (%v,%s)", tc.mode, tc.level, z, s, tc.wantZap, tc.wantSlog)
		}
	}
	Init(Config{ServiceName: "test", Mode: "dev", Level: "info", Output: "console"})
	if L().Core().Enabled(zapcore.DebugLevel) {
		t.Fatal("显式 level=info 时不应启用 debug 级别")
	}
	if !L().Core().Enabled(zapcore.InfoLevel) {
		t.Fatal("显式 level=info 时应启用 info 级别")
	}
}
