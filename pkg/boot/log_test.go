package boot

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestLogConfYAML(t *testing.T) {
	var got struct {
		Log LogConf `yaml:"log"`
	}
	raw := []byte(strings.TrimSpace(`
log:
  output: both
  level: info
  path: logs/app.log
  max-size: 20
  max-age: 10
  max-backups: 3
  compress: true
`) + "\n")
	if err := yaml.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.Log.Output != "both" || got.Log.Level != "info" || got.Log.Path != "logs/app.log" {
		t.Fatalf("got %+v", got.Log)
	}
	if got.Log.MaxSize != 20 || got.Log.MaxAge != 10 || got.Log.MaxBackups != 3 || !got.Log.Compress {
		t.Fatalf("got %+v", got.Log)
	}
}

func TestInitLog(t *testing.T) {
	InitLog("log-test", "debug")
	InitLog("log-test", "release", LogConf{Output: "console"})
}
