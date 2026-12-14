package order

import (
	"errors"
	"fmt"

	"gindemo/internal/platform/apperr"
)

var (
	ErrNotFound = apperr.ErrNotFound
	ErrConflict = apperr.ErrConflict

	// ErrStatusConflict 表示订单当前状态不允许这个动作（比如取消已支付的单）。
	ErrStatusConflict = errors.New("订单状态不允许该操作")

	// errDuplicateKey 是 repo 内部信号：幂等键撞上了已有订单。
	// 它不是给客户端看的，service 会把它翻译成"重放上一次的结果"。
	errDuplicateKey = errors.New("幂等键重复")
)

type (
	ValidationError = apperr.ValidationError
	ConflictError   = apperr.ConflictError
)

// StatusConflictError 比哨兵多带一个当前状态，方便客户端和日志说明原因。
type StatusConflictError struct {
	Current string
}

func (e *StatusConflictError) Error() string {
	return fmt.Sprintf("%s：当前状态是 %s", ErrStatusConflict, e.Current)
}

func (e *StatusConflictError) Unwrap() error { return ErrStatusConflict }

var invalid = apperr.Invalid
