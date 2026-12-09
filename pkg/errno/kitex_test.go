package errno_test

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"strings"
	"testing"

	"example.com/backend-scaffold/pkg/errno"
	"github.com/cloudwego/kitex/pkg/kerrors"
)

func TestKitexStatusRoundTrip(t *testing.T) {
	original := errno.New(http.StatusBadRequest, "INVALID_NAME", "名称无效").
		WithMetadata(map[string]string{"field": "name", "reason": "metadata-value"}).
		WithCause(errors.New("private SQL/DSN"))
	extra := original.BizExtra()
	if original.BizStatusCode() != original.Code || original.BizMessage() != original.Message {
		t.Fatal("Kitex 状态丢失业务字段")
	}
	native := kerrors.NewBizStatusErrorWithExtra(original.BizStatusCode(), original.BizMessage(), extra)
	wrapped := fmt.Errorf("RPC 调用失败: %w", native)
	decoded := errno.FromError(wrapped)
	if decoded.Code != original.Code || decoded.Reason != original.Reason || decoded.Message != original.Message || !maps.Equal(decoded.Metadata, original.Metadata) {
		t.Fatalf("Kitex 状态丢失字段: %+v", decoded)
	}
	if !errors.Is(decoded, native) || strings.Contains(native.Error(), "private SQL/DSN") {
		t.Fatal("本地 cause 丢失或服务端 cause 跨越网络")
	}
	decoded.Metadata["field"] = "client-change"
	if original.Metadata["field"] != "name" {
		t.Fatal("客户端 Metadata 修改影响服务端")
	}
	original.Metadata["reason"] = "server-change"
	if decoded.Metadata["reason"] != "metadata-value" {
		t.Fatal("服务端 Metadata 修改影响客户端")
	}
	extra["reason"] = "changed"
	if original.BizExtra()["reason"] != "INVALID_NAME" {
		t.Fatal("BizExtra 返回了共享 map")
	}
	if errno.FromError(fmt.Errorf("wrapped: %w", original)) != original {
		t.Fatal("已有 errno 未保留")
	}
}

func TestKitexFrameworkErrors(t *testing.T) {
	for _, failure := range []error{
		kerrors.ErrRemoteOrNetwork.WithCause(io.EOF),
		kerrors.ErrRPCTimeout.WithCause(errors.New("private timeout details")),
		kerrors.ErrGetConnection.WithCause(errors.New("private address")),
		kerrors.ErrNoConnection,
		kerrors.ErrServiceCircuitBreak,
		kerrors.ErrInstanceCircuitBreak,
		kerrors.ErrServiceDiscovery.WithCause(errors.New("private discovery details")),
		kerrors.ErrNoInstance,
		kerrors.ErrNoMoreInstance,
		kerrors.ErrLoadbalance,
	} {
		for _, err := range []error{failure, fmt.Errorf("调用失败: %w", failure)} {
			decoded := errno.FromError(err)
			if decoded.Code != 503 || decoded.Reason != "SERVICE_UNAVAILABLE" || decoded.Message != "下游服务暂不可用" || !errors.Is(decoded, failure) {
				t.Fatalf("Kitex 框架故障未统一: %T %+v", err, decoded)
			}
		}
	}
	for _, err := range []error{errno.RPCRateLimitedErr, fmt.Errorf("调用失败: %w", errno.RPCRateLimitedErr)} {
		decoded := errno.FromError(err)
		if decoded.Code != 503 || decoded.Reason != "RATE_LIMITED" || decoded.Message != "请求额度暂时耗尽，请稍后重试" || !errno.IsRPCRateLimited(decoded) {
			t.Fatalf("限流线信号未统一: %+v", decoded)
		}
	}
	for _, err := range []error{io.EOF, errors.New(kerrors.ErrRPCTimeout.Error()), errors.New(errno.RPCRateLimitedErr.Error()), errors.New("private SQL/DSN"), kerrors.ErrPanic} {
		decoded := errno.FromError(err)
		if decoded.Code != 500 || decoded.Reason != errno.UnknownReason || decoded.Message != err.Error() {
			t.Fatalf("普通未知错误约定改变: %+v", decoded)
		}
	}
}

func TestKitexMalformedMetadataIsSafe(t *testing.T) {
	for _, metadata := range []string{"", "{", `{"private":42}`, `[]`} {
		native := kerrors.NewBizStatusErrorWithExtra(400, "private SQL/DSN", map[string]string{"reason": "PRIVATE_REASON", "metadata": metadata})
		decoded := errno.FromError(native)
		if decoded.Code != 500 || decoded.Reason != "INTERNAL_SERVER_ERROR" || decoded.Message != "服务内部错误" || len(decoded.Metadata) != 0 || !errors.Is(decoded, native) {
			t.Fatalf("损坏 Metadata 未返回安全错误: %+v", decoded)
		}
	}
	withoutExtra := errno.FromError(kerrors.NewBizStatusError(404, "记录不存在"))
	if withoutExtra.Code != 404 || withoutExtra.Reason != "" || withoutExtra.Message != "记录不存在" || len(withoutExtra.Metadata) != 0 {
		t.Fatalf("不带扩展字段的官方错误转换失败: %+v", withoutExtra)
	}
}
