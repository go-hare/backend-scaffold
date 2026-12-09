package main

import (
	"strings"
	"testing"
)

func TestChildEnvironmentIsolatesTracingAndSecret(t *testing.T) {
	env := childEnvironment([]string{
		"PATH=local-bin", "JAEGER_ENDPOINT=http://127.0.0.1:1/api/traces",
		"JAEGER_SERVICE_NAME=inherited", "jaeger_disabled=false", "JWT_SECRET=inherited",
	}, "smoke-secret")
	var secret, path bool
	for _, entry := range env {
		if strings.HasPrefix(strings.ToUpper(entry), "JAEGER_") {
			t.Fatal("smoke继承了Jaeger配置")
		}
		if strings.HasPrefix(entry, "JWT_SECRET=") {
			if secret || entry != "JWT_SECRET=smoke-secret" {
				t.Fatal("smoke密钥未隔离")
			}
			secret = true
		}
		path = path || entry == "PATH=local-bin"
	}
	if !secret || !path {
		t.Fatal("子进程缺少必要环境")
	}
}
