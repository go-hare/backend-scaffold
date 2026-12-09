package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRejectsScatteredInitialization(t *testing.T) {
	for _, source := range []string{
		`package main; import h "github.com/cloudwego/hertz/pkg/app/server";func f(){h.New(h.WithHostPorts(":80"))}`,
		`package main; import k "github.com/cloudwego/kitex/server";func f(){k.WithServiceAddr(nil)}`,
		`package rpc; import c "github.com/kitex-contrib/registry-consul";func f(){c.NewConsulResolver("local")}`,
		`package dao; import g "gorm.io/gorm";func f(){g.Open(nil)}`,
		`package dao;func f(){pool.SetMaxOpenConns(10)}`,
	} {
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, "bad.go"), []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
		violations, err := check(root)
		if err != nil || len(violations) == 0 {
			t.Fatalf("未拒绝分散初始化 %q: %v %v", source, violations, err)
		}
	}
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "pkg", "boot"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "pkg", "boot", "ok.go"), []byte(`package boot; import h "github.com/cloudwego/hertz/pkg/app/server";func f(){h.New()}`), 0600); err != nil {
		t.Fatal(err)
	}
	if violations, err := check(root); err != nil || len(violations) > 0 {
		t.Fatalf("公共入口被拒绝: %v %v", violations, err)
	}
}
