package user

import "gindemo/internal/platform/apperr"

// 本域直接复用公共错误类型：类型别名保证 errors.Is / errors.As 跨包依然成立，
// 同时保留 user.ErrNotFound 这样的领域内叫法。
var (
	ErrNotFound = apperr.ErrNotFound
	ErrConflict = apperr.ErrConflict
	ErrInUse    = apperr.ErrInUse
)

type (
	ValidationError = apperr.ValidationError
	ConflictError   = apperr.ConflictError
)

var invalid = apperr.Invalid
