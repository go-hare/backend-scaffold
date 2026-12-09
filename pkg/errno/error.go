package errno

import "fmt"

const (
	InvalidCode      int32 = 40001
	UnauthorizedCode int32 = 40101
	NotFoundCode     int32 = 40401
	RateLimitedCode  int32 = 42901
	InternalCode     int32 = 50001
	UnavailableCode  int32 = 50301
)

type Error struct {
	Code    int32
	Message string
}

func (e *Error) Error() string { return fmt.Sprintf("%d: %s", e.Code, e.Message) }

func Invalid(message string) *Error { return &Error{InvalidCode, message} }
func NotFound() *Error              { return &Error{NotFoundCode, "记录不存在"} }
func Internal() *Error              { return &Error{InternalCode, "服务内部错误"} }
