package category

import "gindemo/internal/platform/apperr"

// 复用平台公共错误类型，保证 errors.Is / errors.As 在 handler 层统一生效。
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
