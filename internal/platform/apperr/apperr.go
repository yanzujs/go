// Package apperr 定义跨领域共用的错误类型。
// 各 domain 包通过 type alias 复用，保证 errors.Is / errors.As 在 handler 层统一生效。
package apperr

import (
	"errors"
	"fmt"
)

// ErrNotFound 表示资源不存在。handler 统一映射成 404。
var ErrNotFound = errors.New("资源不存在")

// ErrConflict 表示乐观锁冲突：别人先改了这条记录。
var ErrConflict = errors.New("数据已被其他人修改")

// ErrInUse 表示资源仍被其它数据引用，暂时不能删除。handler 统一映射成 409。
var ErrInUse = errors.New("资源正在使用中")

// ErrUnauthorized 表示身份不可信：没登录、token 失效、账号密码不对。
// handler 统一映射成 401，前端收到后应该回到登录页。
var ErrUnauthorized = errors.New("未授权")

// ErrForbidden 表示身份有效，但没有权限访问该资源或执行该操作。
// handler 统一映射成 403。
var ErrForbidden = errors.New("无权限执行此操作")

// ValidationError 表示调用方输入不合法，handler 统一映射成 400，并带上出错的字段名。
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

// Invalid 是包内构造校验错误的快捷函数。
func Invalid(field, msg string) error {
	return &ValidationError{Field: field, Msg: msg}
}

// ConflictError 比哨兵错误多带一个信息：库里当前的版本号。
// 客户端可以据此提示"你看到的是 v2，现在是 v3"。
// Unwrap 让它对 errors.Is(err, ErrConflict) 依然成立。
type ConflictError struct {
	CurrentVersion int64
}

func (e *ConflictError) Error() string {
	return fmt.Sprintf("%s（当前版本 %d）", ErrConflict, e.CurrentVersion)
}

func (e *ConflictError) Unwrap() error { return ErrConflict }

// UnauthorizedError 用来带一句给用户看的提示（比如"用户名或密码错误"），
// 同时仍能被 errors.Is 识别成 ErrUnauthorized。
type UnauthorizedError struct {
	Msg string
}

func (e *UnauthorizedError) Error() string { return e.Msg }

func (e *UnauthorizedError) Unwrap() error { return ErrUnauthorized }

// Unauthorized 是包内构造 401 错误的快捷函数。
func Unauthorized(msg string) error {
	return &UnauthorizedError{Msg: msg}
}

// ForbiddenError 让 403 能带一句给用户看的提示（比如"无权访问该订单"），
// 同时仍能被 errors.Is 识别成 ErrForbidden。
type ForbiddenError struct {
	Msg string
}

func (e *ForbiddenError) Error() string { return e.Msg }

func (e *ForbiddenError) Unwrap() error { return ErrForbidden }

// Forbidden 是包内构造 403 错误的快捷函数。
func Forbidden(msg string) error {
	return &ForbiddenError{Msg: msg}
}
