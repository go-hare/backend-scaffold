package boot

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"gorm.io/driver/postgres"
)

func TestDatabaseResourceUsesOnePool(t *testing.T) {
	ctx := context.Background()
	pool := sql.OpenDB(poolTestConnector{})
	t.Cleanup(func() { pool.Close() })
	db, err := newPostgresDB(postgres.New(postgres.Config{Conn: pool}), DatabaseConf{})
	if err != nil {
		t.Fatal(err)
	}
	var database Database = &postgresDatabase{db: db, pool: pool}
	gormPool, err := database.GORM().DB()
	if err != nil || gormPool != pool {
		t.Fatalf("GORM与资源句柄未使用同一连接池，错误 = %v", err)
	}
	if err := database.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if err := database.Ping(cancelled); !errors.Is(err, context.Canceled) {
		t.Fatalf("探针没有保留上下文取消: %v", err)
	}
	if err := database.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gormPool.PingContext(ctx); err == nil {
		t.Fatal("关闭资源后GORM连接池仍可使用")
	}
	if err := database.Ping(ctx); err == nil {
		t.Fatal("关闭资源后探针仍成功")
	}
	if err := database.Close(); err != nil {
		t.Fatalf("重复关闭资源失败: %v", err)
	}
}

func TestInitDBRejectsInvalidConfiguration(t *testing.T) {
	for _, cfg := range []DatabaseConf{{}, {MaxOpenConns: -1}} {
		database, err := InitDB(context.Background(), cfg)
		if err == nil || database != nil {
			t.Fatalf("无效初始化返回 database=%v，错误=%v", database, err)
		}
	}
}
