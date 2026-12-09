package errno

import (
	"errors"
	"github.com/cloudwego/gopkg/protocol/thrift"
)

const rpcRateLimitType int32 = 50302
const rpcRateLimitMessage = "RPC请求额度暂时耗尽，请稍后重试"

// RPCRateLimitedErr 在解码后返回专属 Thrift application exception，保持连接可复用。
var RPCRateLimitedErr = thrift.NewApplicationException(rpcRateLimitType, rpcRateLimitMessage)

func IsRPCRateLimited(err error) bool {
	var application *thrift.ApplicationException
	return errors.As(err, &application) && application.TypeId() == rpcRateLimitType && application.Error() == rpcRateLimitMessage
}
