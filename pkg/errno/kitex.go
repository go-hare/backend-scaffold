package errno

import (
	"encoding/json"

	"github.com/cloudwego/kitex/pkg/kerrors"
)

const (
	bizReasonKey   = "reason"
	bizMetadataKey = "metadata"
)

var _ kerrors.BizStatusErrorIface = (*Error)(nil)

func (e *Error) BizStatusCode() int32 { return e.Code }
func (e *Error) BizMessage() string   { return e.Message }

func (e *Error) BizExtra() map[string]string {
	metadata, _ := json.Marshal(e.Metadata)
	return map[string]string{bizReasonKey: e.Reason, bizMetadataKey: string(metadata)}
}

func fromBizStatus(err error, business kerrors.BizStatusErrorIface) *Error {
	extra := business.BizExtra()
	var metadata map[string]string
	if encoded, ok := extra[bizMetadataKey]; ok {
		if json.Unmarshal([]byte(encoded), &metadata) != nil {
			return New(500, "INTERNAL_SERVER_ERROR", "服务内部错误").WithCause(err)
		}
	}
	return New(int(business.BizStatusCode()), extra[bizReasonKey], business.BizMessage()).
		WithMetadata(metadata).WithCause(err)
}
