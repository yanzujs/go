package product

import (
	"errors"

	"gindemo/internal/platform/apperr"
)

// 复用公共错误类型，handler 不需要为每个 domain 重写一套状态码映射。
var (
	ErrNotFound = apperr.ErrNotFound
	ErrConflict = apperr.ErrConflict
	ErrInUse    = apperr.ErrInUse
)

// 下单相关的领域错误，由 order 域在填库存时触发。
var (
	ErrInsufficientStock = errors.New("库存不足")
	ErrOffShelf          = errors.New("商品已下架")
)

type (
	ValidationError = apperr.ValidationError
	ConflictError   = apperr.ConflictError
)

var invalid = apperr.Invalid
