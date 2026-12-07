package user

import (
	"errors"
	"fmt"
)

// ErrNotFound 是"资源不存在"的哨兵错误，配合 errors.Is 使用。
var ErrNotFound = errors.New("用户不存在")

// ValidationError 表示调用方输入不合法。
// handler 用 errors.As 取出来，就能知道是哪个字段错了，并统一回 400。
type ValidationError struct {
	Field string
	Msg   string
}

func (e *ValidationError) Error() string {
	if e.Field == "" {
		return e.Msg
	}
	return fmt.Sprintf("%s: %s", e.Field, e.Msg)
}

// invalid 是包内构造校验错误的快捷函数。
func invalid(field, msg string) error {
	return &ValidationError{Field: field, Msg: msg}
}
