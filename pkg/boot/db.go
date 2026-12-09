package boot

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
	gormopentracing "gorm.io/plugin/opentracing"

	"example.com/backend-scaffold/pkg/log"
)

const (
	maxGormLogBytes  = 16 << 10
	gormLogHeadBytes = 8 << 10
	gormLogTailBytes = 512
)

type Database interface {
	GORM() *gorm.DB
	Ping(context.Context) error
	Close() error
}

type postgresDatabase struct {
	db   *gorm.DB
	pool *sql.DB
}

func InitDB(ctx context.Context, cfg DatabaseConf) (Database, error) {
	db, err := OpenPostgres(ctx, cfg)
	if err != nil {
		return nil, err
	}
	pool, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("获取 PostgreSQL 连接池失败")
	}
	return &postgresDatabase{db: db, pool: pool}, nil
}

func (d *postgresDatabase) GORM() *gorm.DB {
	return d.db
}

func (d *postgresDatabase) Ping(ctx context.Context) error {
	return d.pool.PingContext(ctx)
}

func (d *postgresDatabase) Close() error {
	return d.pool.Close()
}

type gormLogWriter struct{}

func truncateGormLogMessage(msg string) string {
	if len(msg) <= maxGormLogBytes {
		return msg
	}
	headEnd := gormLogHeadBytes
	for !utf8.RuneStart(msg[headEnd]) {
		headEnd--
	}
	tailStart := len(msg) - gormLogTailBytes
	for !utf8.RuneStart(msg[tailStart]) {
		tailStart++
	}
	head := msg[:headEnd]
	tail := msg[tailStart:]
	return fmt.Sprintf("%s ... [已截断，原始长度 %d 字节] ... %s", head, len(msg), tail)
}

func (gormLogWriter) Printf(format string, args ...any) {
	safeArgs := args
	var copied bool
	for i, arg := range args {
		switch v := arg.(type) {
		case string:
			if len(v) > maxGormLogBytes {
				if !copied {
					safeArgs = append([]any(nil), args...)
					copied = true
				}
				safeArgs[i] = truncateGormLogMessage(v)
			}
		case []byte:
			if len(v) > maxGormLogBytes {
				if !copied {
					safeArgs = append([]any(nil), args...)
					copied = true
				}
				safeArgs[i] = truncateGormLogMessage(string(v))
			}
		}
	}
	msg := fmt.Sprintf(format, safeArgs...)
	if len(msg) > maxGormLogBytes {
		msg = truncateGormLogMessage(msg)
	}
	log.Info(msg)
}

// pgNoStatementCacheMode 让 pgx 每次执行都重新解析语句，不再复用服务端缓存的计划。
const pgNoStatementCacheMode = "default_query_exec_mode=exec"

// applyNoStatementCache 关闭 PostgreSQL 预编译语句缓存。
// 迁移给表加列后，复用旧计划会以 SQLSTATE 0A000
// （cached plan must not change result type）失败，因此 DSN 未显式指定执行模式时统一追加
// exec 模式；调用方显式配置过 default_query_exec_mode 时保持原样。
func applyNoStatementCache(dsn string) string {
	if strings.Contains(dsn, "default_query_exec_mode=") {
		return dsn
	}
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		if strings.Contains(dsn, "?") {
			return dsn + "&" + pgNoStatementCacheMode
		}
		return dsn + "?" + pgNoStatementCacheMode
	}
	return dsn + " " + pgNoStatementCacheMode
}

func OpenPostgres(ctx context.Context, cfg DatabaseConf) (*gorm.DB, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	dsn := strings.TrimSpace(cfg.DSN)
	if dsn == "" {
		return nil, fmt.Errorf("database dsn is empty")
	}
	db, err := newPostgresDB(postgres.Open(applyNoStatementCache(dsn)), cfg)
	if err != nil {
		return nil, err
	}
	pool, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("获取 PostgreSQL 连接池失败")
	}
	if err = pool.PingContext(ctx); err != nil {
		_ = pool.Close()
		return nil, fmt.Errorf("连接 PostgreSQL 失败，请检查数据库状态和 DATABASE_DSN")
	}
	return db, nil
}

func newPostgresDB(dialector gorm.Dialector, cfg DatabaseConf) (*gorm.DB, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	db, err := gorm.Open(dialector, &gorm.Config{
		PrepareStmt:            false,
		DisableAutomaticPing:   true,
		SkipDefaultTransaction: true,
		Logger: gormlogger.New(gormLogWriter{}, gormlogger.Config{
			SlowThreshold:             200 * time.Millisecond,
			LogLevel:                  gormlogger.Info,
			IgnoreRecordNotFoundError: true,
			Colorful:                  true,
		}),
	})
	if err != nil {
		return nil, fmt.Errorf("打开 PostgreSQL 失败，请检查 DATABASE_DSN")
	}
	traceOptions := []gormopentracing.ApplyOption{gormopentracing.WithSqlParameters(false)}
	pool, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("获取 PostgreSQL 连接池失败")
	}
	fail := func(message string) (*gorm.DB, error) { _ = pool.Close(); return nil, fmt.Errorf("%s", message) }
	if err = ConfigurePostgres(db, cfg); err != nil {
		return fail("PostgreSQL 连接池配置失败")
	}
	if err = db.Use(gormopentracing.New(traceOptions...)); err != nil {
		return fail("GORM tracing 初始化失败")
	}
	return db, nil
}

// ConfigurePostgres 校验并应用连接池与 SQL 日志配置。
func ConfigurePostgres(db *gorm.DB, cfg DatabaseConf) error {
	if err := cfg.Validate(); err != nil {
		return err
	}
	if cfg.SQLLogLevel != "" {
		levels := map[string]gormlogger.LogLevel{"silent": gormlogger.Silent, "error": gormlogger.Error, "warn": gormlogger.Warn, "info": gormlogger.Info}
		level, ok := levels[cfg.SQLLogLevel]
		if !ok {
			return fmt.Errorf("invalid PostgreSQL sql-log-level")
		}
		db.Logger = db.Logger.LogMode(level)
	}
	pool, err := db.DB()
	if err != nil {
		return err
	}
	if cfg.MaxOpenConns > 0 {
		pool.SetMaxOpenConns(cfg.MaxOpenConns)
	}
	if cfg.MaxIdleConns > 0 {
		pool.SetMaxIdleConns(cfg.MaxIdleConns)
	}
	if cfg.ConnMaxLifetimeSeconds > 0 {
		pool.SetConnMaxLifetime(time.Duration(cfg.ConnMaxLifetimeSeconds) * time.Second)
	}
	if cfg.ConnMaxIdleSeconds > 0 {
		pool.SetConnMaxIdleTime(time.Duration(cfg.ConnMaxIdleSeconds) * time.Second)
	}
	return nil
}
