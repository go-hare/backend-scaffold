package request

import (
	"encoding/json"
	"mime"
	"net/http"
	"strings"

	"example.com/backend-scaffold/pkg/errno"
	"github.com/cloudwego/hertz/pkg/app"
)

func BindAndValidate(c *app.RequestContext, req any) error {
	var mediaType string
	var err error
	if contentType := string(c.ContentType()); contentType != "" {
		mediaType, _, err = mime.ParseMediaType(contentType)
	}
	if err == nil {
		if len(c.Request.Body()) > 0 && (mediaType == "application/json" || strings.HasPrefix(mediaType, "application/") && strings.HasSuffix(mediaType, "+json")) {
			if !json.Valid(c.Request.Body()) {
				return errno.New(http.StatusBadRequest, "INVALID_ARGUMENT", "请求参数无效")
			}
			err = c.BindJSON(req)
			if err == nil {
				err = c.BindPath(req)
			}
		} else {
			err = c.Bind(req)
		}
	}
	if err == nil {
		err = c.Validate(req)
	}
	if err != nil {
		return errno.New(http.StatusBadRequest, "INVALID_ARGUMENT", "请求参数无效").WithCause(err)
	}
	return nil
}
