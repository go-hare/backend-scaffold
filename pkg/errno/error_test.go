package errno_test

import (
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"testing"

	"example.com/backend-scaffold/pkg/errno"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestErrorIdentityAndCause(t *testing.T) {
	cause := errors.New("private database failure")
	original := errno.New(http.StatusBadRequest, "INVALID_ARGUMENT", "名称无效")
	withCause := original.WithCause(cause)
	wrapped := fmt.Errorf("处理失败: %w", withCause)
	if errno.Code(wrapped) != http.StatusBadRequest || errno.Reason(wrapped) != "INVALID_ARGUMENT" {
		t.Fatalf("包装错误丢失状态: %v", wrapped)
	}
	var domain *errno.Error
	if !errors.As(wrapped, &domain) || domain != withCause || !errors.Is(wrapped, cause) {
		t.Fatalf("包装错误丢失类型或原因: %v", wrapped)
	}
	if !errors.Is(wrapped, errno.New(http.StatusBadRequest, "INVALID_ARGUMENT", "另一文案")) ||
		errors.Is(wrapped, errno.New(http.StatusBadRequest, "ANOTHER_REASON", "名称无效")) ||
		errors.Is(wrapped, errno.New(http.StatusNotFound, "INVALID_ARGUMENT", "名称无效")) {
		t.Fatal("错误身份没有由 Code 与 Reason 决定")
	}
	if errors.Unwrap(original) != nil || errors.Unwrap(withCause) != cause {
		t.Fatal("WithCause 改变了原始错误")
	}
	if errno.Newf(http.StatusNotFound, "NOT_FOUND", "记录 %s 不存在", "item").Message != "记录 item 不存在" ||
		errno.FromError(errno.Errorf(http.StatusNotFound, "NOT_FOUND", "记录 %d 不存在", 1)).Message != "记录 1 不存在" {
		t.Fatal("格式化错误文案不正确")
	}
}

func TestMetadataCopiesAreIndependent(t *testing.T) {
	metadata := map[string]string{"field": "name"}
	original := errno.New(http.StatusBadRequest, "INVALID_ARGUMENT", "名称无效")
	withMetadata := original.WithMetadata(metadata)
	metadata["field"] = "id"
	if original.Metadata != nil || withMetadata.Metadata["field"] != "name" {
		t.Fatal("WithMetadata 与调用者共享了 map")
	}
	clone := errno.Clone(withMetadata)
	clone.Metadata["field"] = "clone"
	withCause := withMetadata.WithCause(errors.New("cause"))
	withCause.Metadata["field"] = "cause"
	if withMetadata.Metadata["field"] != "name" {
		t.Fatal("Clone 或 WithCause 与原始错误共享了 map")
	}
}

func TestHTTPAndGRPCStatusRoundTrip(t *testing.T) {
	for _, tc := range []struct {
		http int
		grpc codes.Code
	}{
		{http.StatusBadRequest, codes.InvalidArgument},
		{http.StatusUnauthorized, codes.Unauthenticated},
		{http.StatusNotFound, codes.NotFound},
		{http.StatusInternalServerError, codes.Internal},
		{http.StatusServiceUnavailable, codes.Unavailable},
	} {
		t.Run(http.StatusText(tc.http), func(t *testing.T) {
			original := errno.New(tc.http, "DOMAIN_REASON", "业务文案").WithMetadata(map[string]string{"field": "name"})
			grpcStatus := original.GRPCStatus()
			if grpcStatus.Code() != tc.grpc || grpcStatus.Message() != original.Message {
				t.Fatalf("gRPC状态 = %v", grpcStatus)
			}
			details := grpcStatus.Details()
			if len(details) != 1 {
				t.Fatalf("ErrorInfo 数量 = %d", len(details))
			}
			info, ok := details[0].(*errdetails.ErrorInfo)
			if !ok || info.Reason != original.Reason || !reflect.DeepEqual(info.Metadata, original.Metadata) {
				t.Fatalf("ErrorInfo = %+v", details)
			}
			decoded := errno.FromError(fmt.Errorf("RPC调用失败: %w", grpcStatus.Err()))
			if decoded.Code != original.Code || decoded.Reason != original.Reason || !reflect.DeepEqual(decoded.Metadata, original.Metadata) {
				t.Fatalf("状态来回丢失信息: %+v", decoded)
			}
			if direct := errno.FromError(grpcStatus.Err()); direct.Message != original.Message {
				t.Fatalf("状态来回丢失文案: %+v", direct)
			}
		})
	}
	plain := errno.FromError(status.Error(codes.NotFound, "记录不存在"))
	if plain.Code != http.StatusNotFound || plain.Message != "记录不存在" || plain.Reason != errno.UnknownReason {
		t.Fatalf("无ErrorInfo的状态转换 = %+v", plain)
	}
}

func TestNilAndUnknownConventions(t *testing.T) {
	if errno.Code(nil) != http.StatusOK || errno.Reason(nil) != errno.UnknownReason || errno.FromError(nil) != nil || errno.Clone(nil) != nil {
		t.Fatal("nil 错误约定不正确")
	}
	unknown := errors.New("unknown error")
	converted := errno.FromError(unknown)
	if converted.Code != http.StatusInternalServerError || converted.Reason != errno.UnknownReason || converted.Message != unknown.Error() {
		t.Fatalf("未知错误转换 = %+v", converted)
	}
}
