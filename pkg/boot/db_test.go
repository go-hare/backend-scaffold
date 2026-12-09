package boot

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	applog "example.com/backend-scaffold/pkg/log"
)

func TestTruncateGormLogMessage(t *testing.T) {
	short := "SELECT 1"
	if got := truncateGormLogMessage(short); got != short {
		t.Fatalf("短日志不应被截断: got=%q want=%q", got, short)
	}
	huge := strings.Repeat("a", 32<<10) + "TAIL_MARKER"
	got := truncateGormLogMessage(huge)
	if len(got) >= maxGormLogBytes {
		t.Fatalf("截断后长度应小于上限: got=%d limit=%d", len(got), maxGormLogBytes)
	}
	if !strings.HasPrefix(got, strings.Repeat("a", 64)) || !strings.HasSuffix(got, "TAIL_MARKER") {
		t.Fatalf("截断后应保留首尾上下文: got=%q", got[:80]+"..."+got[len(got)-40:])
	}
	if !strings.Contains(got, "已截断") {
		t.Fatalf("截断后应包含截断标记: %q", got[gormLogHeadBytes:gormLogHeadBytes+80])
	}
}

func TestGormLargeChineseSQLOutputPreservesUTF8(t *testing.T) {
	sql := "SELECT '开头" + strings.Repeat("中文字段", 10000) + "结尾';"
	got := truncateGormLogMessage(sql)
	if !utf8.ValidString(got) || strings.ContainsRune(got, utf8.RuneError) || len(got) >= maxGormLogBytes || !strings.HasPrefix(got, "SELECT '开头") || !strings.HasSuffix(got, "结尾';") {
		t.Fatal("中文SQL截断损坏UTF8、丢失首尾或超出上限")
	}
	for _, mode := range []string{"字符串参数", "字节参数", "格式化后"} {
		t.Run(mode, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "sql.log")
			InitLog("sql-test", "release", LogConf{Output: "file", Encoding: "console", Path: path})
			t.Cleanup(func() { applog.Close() })
			switch mode {
			case "字符串参数":
				gormLogWriter{}.Printf("%s", sql)
			case "字节参数":
				gormLogWriter{}.Printf("%s", []byte(sql))
			case "格式化后":
				part := strings.Repeat("中文字段", 1000)
				gormLogWriter{}.Printf("SELECT '开头%s%s%s结尾';", part, part, part)
			}
			if err := applog.Close(); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			output := string(data)
			if !utf8.Valid(data) || strings.ContainsRune(output, utf8.RuneError) || !strings.Contains(output, "已截断") || !strings.Contains(output, "开头") || !strings.Contains(output, "结尾") || len(data) >= maxGormLogBytes {
				t.Fatal("实际中文SQL日志输出损坏或未被截断")
			}
		})
	}
}

func TestApplyNoStatementCache(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "keyvalue 形式追加 exec 模式",
			in:   "host=127.0.0.1 port=5432 user=u dbname=d sslmode=disable",
			want: "host=127.0.0.1 port=5432 user=u dbname=d sslmode=disable default_query_exec_mode=exec",
		},
		{
			name: "URL 形式追加查询参数",
			in:   "postgres://u:p@127.0.0.1:5432/d?sslmode=disable",
			want: "postgres://u:p@127.0.0.1:5432/d?sslmode=disable&default_query_exec_mode=exec",
		},
		{
			name: "URL 形式无查询参数",
			in:   "postgresql://u:p@127.0.0.1:5432/d",
			want: "postgresql://u:p@127.0.0.1:5432/d?default_query_exec_mode=exec",
		},
		{
			name: "显式配置过执行模式时保持原样",
			in:   "host=127.0.0.1 default_query_exec_mode=simple_protocol",
			want: "host=127.0.0.1 default_query_exec_mode=simple_protocol",
		},
	}
	for _, c := range cases {
		if got := applyNoStatementCache(c.in); got != c.want {
			t.Fatalf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
