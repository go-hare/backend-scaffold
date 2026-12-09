package log

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/cloudwego/kitex/pkg/klog"
	"gopkg.in/natefinch/lumberjack.v2"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFrameworksShareEncodingLevelOutputAndContext(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shared.log")
	Init(Config{ServiceName: "log-test", Mode: "release", Level: "info", Output: "file", Encoding: "json", File: FileConfig{Path: path}})
	ctx := With(context.Background(), KeyRequestID, "shared-request")
	hlog.CtxInfof(ctx, "from-hertz")
	klog.CtxInfof(ctx, "from-kitex")
	slog.InfoContext(ctx, "from-slog")
	Debug("hidden-debug")
	if err := Close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "hidden-debug") {
		t.Fatal("debug 等级没有被过滤")
	}
	for _, message := range []string{"from-hertz", "from-kitex", "from-slog"} {
		found := false
		for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
			var fields map[string]any
			if err := json.Unmarshal([]byte(line), &fields); err != nil {
				t.Fatal(err)
			}
			if fields["msg"] == message {
				found = true
				if fields["request_id"] != "shared-request" || fields["service"] != "log-test" {
					t.Fatalf("日志上下文缺失: %v", fields)
				}
			}
		}
		if !found {
			t.Fatalf("文件日志缺少 %s: %s", message, data)
		}
	}
}

func TestKitexLevelChangesSharedCoreAndSurvivesOutputChange(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dynamic.log")
	Init(Config{Mode: "release", Level: "info", Output: "file", Encoding: "json", File: FileConfig{Path: path}})
	t.Cleanup(func() { Close() })
	klog.Info("initial-info")
	klog.Debug("initial-debug-hidden")
	klog.SetLevel(klog.LevelError)
	klog.Info("raised-info-hidden")
	slog.Info("shared-info-hidden")
	klog.Error("raised-error")
	klog.SetLevel(klog.LevelDebug)
	klog.Debug("restored-debug")
	slog.Debug("shared-debug")
	if err := Close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, message := range []string{"initial-info", "raised-error", "restored-debug", "shared-debug"} {
		if !bytes.Contains(data, []byte(message)) {
			t.Fatalf("动态等级缺少日志 %q: %s", message, data)
		}
	}
	for _, message := range []string{"initial-debug-hidden", "raised-info-hidden", "shared-info-hidden"} {
		if bytes.Contains(data, []byte(message)) {
			t.Fatalf("动态等级未过滤 %q: %s", message, data)
		}
	}
	klog.SetLevel(klog.LevelError)
	var output bytes.Buffer
	klog.SetOutput(&output)
	klog.Debug("output-debug-hidden")
	klog.Info("output-info-hidden")
	klog.Error("output-error")
	klog.SetLevel(klog.LevelDebug)
	klog.Debug("output-debug-restored")
	if got := output.String(); strings.Contains(got, "hidden") || !strings.Contains(got, "output-error") || !strings.Contains(got, "output-debug-restored") {
		t.Fatalf("切换输出改变等级或阻止恢复: %s", got)
	}
}

func TestConsoleEncodingAndFileRotation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "rotate.log")
	writer := fileWriter(FileConfig{Path: path, MaxSize: 1, MaxAge: 7, MaxBackups: 2}).(*lumberjack.Logger)
	defer writer.Close()
	for range 3 {
		if _, err := writer.Write([]byte(strings.Repeat("x", 600<<10) + "\n")); err != nil {
			t.Fatal(err)
		}
	}
	matches, err := filepath.Glob(filepath.Join(dir, "rotate*.log"))
	if err != nil || len(matches) < 2 {
		t.Fatalf("轮转没有生成备份: %v %v", matches, err)
	}
	if defaults := (FileConfig{}); defaults.maxSize() != 100 || defaults.maxAge() != 7 || defaults.maxBackups() != 5 {
		t.Fatal("轮转默认值改变")
	}
	Init(Config{Mode: "release", Output: "file", Encoding: "console", File: FileConfig{Path: filepath.Join(dir, "console.log")}})
	Info("console-message")
	Close()
	data, err := os.ReadFile(filepath.Join(dir, "console.log"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "console-message") || json.Valid(data) {
		t.Fatalf("console 编码未生效: %s", data)
	}
}
