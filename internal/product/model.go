package product

import (
	"time"

	"gindemo/internal/platform/page"
)

// 商品状态：只有上架的商品才允许被下单。
const (
	StatusOnSale   = "on_sale"
	StatusOffShelf = "off_shelf"
)

// Product 对应 products 表的一行。
// 价格用"分"存整数，不用 float：0.1 + 0.2 != 0.3 这种问题在钱上不能出现。
type Product struct {
	ID         int64     `json:"id" db:"id"`
	Name       string    `json:"name" db:"name"`
	PriceCents int64     `json:"price_cents" db:"price_cents"`
	Stock      int       `json:"stock" db:"stock"`
	Status     string    `json:"status" db:"status"`
	CategoryID *int64    `json:"category_id" db:"category_id"` // nil 表示未分类
	Version    int64     `json:"version" db:"version"`
	CreatedAt  time.Time `json:"created_at" db:"created_at"`
	UpdatedAt  time.Time `json:"updated_at" db:"updated_at"`
}

// ListFilter 在公共分页参数上多一个"按分类过滤"。
type ListFilter struct {
	page.Filter
	CategoryID int64 // 0 表示不过滤
}

type Page = page.Page[Product]
