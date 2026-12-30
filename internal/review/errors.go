package review

import (
	"errors"

	"gindemo/internal/platform/apperr"
)

var (
	ErrNotFound = apperr.ErrNotFound

	// ErrStatusConflict 表示订单/评价的当前状态不允许这个动作。
	ErrStatusConflict = errors.New("当前状态不允许该操作")
)

// StatusConflictError 让 409 能带一句给用户看的提示（比如"只有已完成的订单才能评价"）。
type StatusConflictError struct {
	Msg string
}

func (e *StatusConflictError) Error() string { return e.Msg }

func (e *StatusConflictError) Unwrap() error { return ErrStatusConflict }

func conflict(msg string) error { return &StatusConflictError{Msg: msg} }

var invalid = apperr.Invalid
