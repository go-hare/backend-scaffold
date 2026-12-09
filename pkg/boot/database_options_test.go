package boot

import (
	"context"
	"database/sql"
	"fmt"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/opentracing/opentracing-go"
	"github.com/opentracing/opentracing-go/mocktracer"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"os"
	"strings"
	"testing"
	"time"
)

func TestDatabasePoolAndTracingWithoutServer(t *testing.T) {
	pool, err := sql.Open("pgx", "host=127.0.0.1 port=1 user=test dbname=test sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	cfg := DatabaseConf{MaxOpenConns: 7, MaxIdleConns: 3, ConnMaxIdleSeconds: 30, ConnMaxLifetimeSeconds: 60, SQLLogLevel: "silent"}
	previous := opentracing.GlobalTracer()
	defer opentracing.SetGlobalTracer(previous)
	tracer := mocktracer.New()
	opentracing.SetGlobalTracer(tracer)
	db, err := newPostgresDB(postgres.New(postgres.Config{Conn: pool}), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if pool.Stats().MaxOpenConnections != 7 || db.PrepareStmt || !db.SkipDefaultTransaction {
		t.Fatal("数据库选项没有生效")
	}
	for _, invalid := range []DatabaseConf{{MaxOpenConns: -1}, {MaxOpenConns: 1, MaxIdleConns: 2}, {ConnMaxIdleSeconds: -1}, {SQLLogLevel: "verbose"}} {
		if err := ConfigurePostgres(db, invalid); err == nil {
			t.Fatalf("接受错误配置: %+v", invalid)
		}
	}
	root := tracer.StartSpan("request")
	query := db.Session(&gorm.Session{DryRun: true}).WithContext(opentracing.ContextWithSpan(context.Background(), root)).Table("items").Where("name = ?", "private-sql-parameter").Find(&[]struct{ Name string }{})
	root.Finish()
	if query.Error != nil {
		t.Fatal(query.Error)
	}
	spans := tracer.FinishedSpans()
	if len(spans) < 2 {
		t.Fatal("没有生成 GORM span")
	}
	for _, span := range spans {
		for _, tag := range span.Tags() {
			if strings.Contains(fmt.Sprint(tag), "private-sql-parameter") {
				t.Fatal("SQL 参数进入 tracing")
			}
		}
	}
	t.Setenv("DATABASE_DSN", "  postgres://primary:5432/test  ")
	t.Setenv("DATABASE_DIRECT_DSN", "")
	if cfg := DatabaseFromEnv(DatabaseConf{}); cfg.EffectiveDirectDSN() != "postgres://primary:5432/test" {
		t.Fatal("DirectDSN 回退错误")
	}
}

func TestPostgresIntegration(t *testing.T) {
	dsn := os.Getenv("SCAFFOLD_TEST_PG_DSN")
	if dsn == "" {
		t.Skip("未提供隔离 PostgreSQL，设置 SCAFFOLD_TEST_PG_DSN 后执行")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	db, err := OpenPostgres(ctx, DatabaseConf{DSN: dsn, MaxOpenConns: 3, MaxIdleConns: 1, SQLLogLevel: "silent"})
	if err != nil {
		t.Fatal(err)
	}
	pool, _ := db.DB()
	defer pool.Close()
	var value int
	if err := db.WithContext(ctx).Raw("SELECT 1").Scan(&value).Error; err != nil || value != 1 {
		t.Fatalf("PostgreSQL 读回=%d %v", value, err)
	}
	if pool.Stats().MaxOpenConnections != 3 || db.PrepareStmt || !db.SkipDefaultTransaction {
		t.Fatal("实际数据库配置不符")
	}
}
