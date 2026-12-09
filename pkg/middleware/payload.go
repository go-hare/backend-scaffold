package middleware

import (
	"bytes"
	"errors"
	"fmt"
	"reflect"
	"unicode/utf8"
)

const maxRPCBodyLogBytes = 2 * 1024

func FormatRPCBody(v interface{}) string {
	if v == nil {
		return "<nil>"
	}
	rv := reflect.ValueOf(v)
	if rv.Kind() == reflect.Pointer && rv.IsNil() {
		return "<nil>"
	}
	// 逐层解开指针与接口，取到真实值后再判断是否为字节切片
	for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			return "<nil>"
		}
		rv = rv.Elem()
	}
	if rv.Kind() == reflect.Slice && rv.Type().Elem().Kind() == reflect.Uint8 {
		return truncateRPCBody(string(rv.Bytes()))
	}
	if rv.Kind() == reflect.String {
		return truncateRPCBody(rv.String())
	}
	var body limitedRPCBody
	body.limit = maxRPCBodyLogBytes
	if _, isErr := v.(error); !isErr && rv.Kind() == reflect.Struct && structHasLargeField(rv, maxRPCBodyLogBytes, 0) {
		// 仅当结构体（尤其是实现了 fmt.Stringer 的 Kitex 请求/响应）内含超长字符串或字节切片时，
		// 改用反射流式截断写出，避免 fmt.Stringer 先在堆上拼接数十 MB 完整字符串。
		writeBoundedReflectValue(&body, rv, 0)
	} else {
		_, _ = fmt.Fprintf(&body, "%+v", v)
	}
	if body.truncated {
		return body.String() + "...[truncated]"
	}
	return body.String()
}

func structHasLargeField(rv reflect.Value, limit int, depth int) bool {
	if !rv.IsValid() || depth > 5 {
		return false
	}
	for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			return false
		}
		rv = rv.Elem()
	}
	switch rv.Kind() {
	case reflect.String:
		return rv.Len() > limit
	case reflect.Slice:
		if rv.IsNil() {
			return false
		}
		if rv.Type().Elem().Kind() == reflect.Uint8 {
			return rv.Len() > limit
		}
		n := rv.Len()
		if n > 64 {
			return true
		}
		for i := 0; i < n; i++ {
			if structHasLargeField(rv.Index(i), limit, depth+1) {
				return true
			}
		}
	case reflect.Struct:
		rt := rv.Type()
		for i := 0; i < rv.NumField(); i++ {
			if !rt.Field(i).IsExported() {
				continue
			}
			if structHasLargeField(rv.Field(i), limit, depth+1) {
				return true
			}
		}
	}
	return false
}

func writeBoundedReflectValue(b *limitedRPCBody, rv reflect.Value, depth int) {
	if b.truncated || !rv.IsValid() {
		return
	}
	if depth > 8 {
		_, _ = b.Write([]byte("..."))
		return
	}
	for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			_, _ = b.Write([]byte("<nil>"))
			return
		}
		rv = rv.Elem()
	}
	switch rv.Kind() {
	case reflect.String:
		s := rv.String()
		if len(s) > b.limit {
			s = s[:b.limit]
		}
		_, _ = b.Write([]byte(s))
	case reflect.Slice:
		if rv.IsNil() {
			_, _ = b.Write([]byte("<nil>"))
			return
		}
		if rv.Type().Elem().Kind() == reflect.Uint8 {
			raw := rv.Bytes()
			if len(raw) > b.limit {
				raw = raw[:b.limit]
			}
			_, _ = b.Write(raw)
			return
		}
		_, _ = b.Write([]byte("["))
		for i := 0; i < rv.Len() && !b.truncated; i++ {
			if i > 0 {
				_, _ = b.Write([]byte(" "))
			}
			writeBoundedReflectValue(b, rv.Index(i), depth+1)
		}
		_, _ = b.Write([]byte("]"))
	case reflect.Struct:
		rt := rv.Type()
		if name := rt.Name(); name != "" {
			_, _ = b.Write([]byte(name))
			_, _ = b.Write([]byte("({"))
		} else {
			_, _ = b.Write([]byte("{"))
		}
		wrote := 0
		for i := 0; i < rv.NumField() && !b.truncated; i++ {
			sf := rt.Field(i)
			if !sf.IsExported() {
				continue
			}
			if wrote > 0 {
				_, _ = b.Write([]byte(" "))
			}
			wrote++
			_, _ = b.Write([]byte(sf.Name))
			_, _ = b.Write([]byte(":"))
			writeBoundedReflectValue(b, rv.Field(i), depth+1)
		}
		if rt.Name() != "" {
			_, _ = b.Write([]byte("})"))
		} else {
			_, _ = b.Write([]byte("}"))
		}
	default:
		if rv.CanInterface() {
			_, _ = fmt.Fprintf(b, "%v", rv.Interface())
		}
	}
}

func truncateRPCBody(body string) string {
	if len(body) <= maxRPCBodyLogBytes {
		return body
	}
	end := maxRPCBodyLogBytes
	for end > 0 && !utf8.RuneStart(body[end]) {
		end--
	}
	return fmt.Sprintf("%s...[truncated original_bytes=%d]", body[:end], len(body))
}

var errRPCBodyLimited = errors.New("RPC 日志正文达到上限")

type limitedRPCBody struct {
	bytes.Buffer
	limit     int
	truncated bool
}

func (b *limitedRPCBody) Write(p []byte) (int, error) {
	remaining := b.limit - b.Len()
	if remaining <= 0 {
		b.truncated = true
		return 0, errRPCBodyLimited
	}
	if len(p) > remaining {
		_, _ = b.Buffer.Write(p[:remaining])
		for b.Len() > 0 && !utf8.Valid(b.Bytes()) {
			b.Truncate(b.Len() - 1)
		}
		b.truncated = true
		return remaining, errRPCBodyLimited
	}
	return b.Buffer.Write(p)
}
