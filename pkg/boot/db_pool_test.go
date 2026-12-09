package boot

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"testing"

	"gorm.io/driver/postgres"
)

type poolTestConnector struct{}
type poolTestDriver struct{}
type poolTestConn struct{}

func (poolTestConnector) Connect(context.Context) (driver.Conn, error) { return poolTestConn{}, nil }
func (poolTestConnector) Driver() driver.Driver                        { return poolTestDriver{} }
func (poolTestDriver) Open(string) (driver.Conn, error)                { return poolTestConn{}, nil }
func (poolTestConn) Close() error                                      { return nil }
func (poolTestConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("测试连接不执行 SQL")
}
func (poolTestConn) Begin() (driver.Tx, error) { return nil, errors.New("测试连接不执行事务") }

func TestConfigurePostgresPreservesIdlePoolAtZero(t *testing.T) {
	pool := sql.OpenDB(poolTestConnector{})
	t.Cleanup(func() { pool.Close() })
	db, err := newPostgresDB(postgres.New(postgres.Config{Conn: pool}), DatabaseConf{MaxOpenConns: 4, MaxIdleConns: 3})
	if err != nil {
		t.Fatal(err)
	}
	connections := make([]*sql.Conn, 3)
	for i := range connections {
		connections[i], err = pool.Conn(context.Background())
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, conn := range connections {
		if err := conn.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if got := pool.Stats().Idle; got != 3 {
		t.Fatalf("初始空闲连接=%d，期望3", got)
	}
	if err := ConfigurePostgres(db, DatabaseConf{MaxIdleConns: 0}); err != nil {
		t.Fatal(err)
	}
	if got := pool.Stats().Idle; got != 3 {
		t.Fatalf("0改变了现有空闲池，空闲连接=%d", got)
	}
	if err := ConfigurePostgres(db, DatabaseConf{MaxIdleConns: 1}); err != nil {
		t.Fatal(err)
	}
	if got := pool.Stats().Idle; got != 1 {
		t.Fatalf("正数没有收缩现有空闲池，空闲连接=%d", got)
	}
}
