package order

import "gindemo/internal/platform/apperr"

var (
	ErrNotFound = apperr.ErrNotFound
	ErrConflict = apperr.ErrConflict
)

type (
	ValidationError = apperr.ValidationError
	ConflictError   = apperr.ConflictError
)

var invalid = apperr.Invalid
