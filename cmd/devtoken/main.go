package main

import (
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"example.com/backend-scaffold/pkg/boot"
	"github.com/golang-jwt/jwt/v5"
)

func run() error {
	subject := flag.String("sub", "local-user", "本地测试身份")
	ttl := flag.Duration("ttl", time.Hour, "token 有效期")
	flag.Parse()
	if strings.TrimSpace(*subject) == "" || *ttl <= 0 || *ttl > 24*time.Hour {
		return fmt.Errorf("身份不能为空，有效期必须大于 0 且不超过 24 小时")
	}
	secret, err := boot.JWTSecret()
	if err != nil {
		return err
	}
	now := time.Now()
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.RegisteredClaims{
		Subject: *subject, IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(*ttl)),
	}).SignedString(secret)
	if err != nil {
		return fmt.Errorf("生成 token 失败: %w", err)
	}
	fmt.Println(token)
	return nil
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
