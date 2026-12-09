package order

import (
	"time"

	"gindemo/internal/platform/page"
)

const StatusCreated = "created"

// Order 是一张订单，Items 是下单瞬间的商品快照。
// 价格/名称存快照而不是每次 join products：商品后来改价、改名，历史订单不能跟着变。
type Order struct {
	ID         int64     `json:"id"`
	UserID     int64     `json:"user_id"`
	TotalCents int64     `json:"total_cents"`
	Status     string    `json:"status"`
	Items      []Item    `json:"items,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

type Item struct {
	ProductID      int64  `json:"product_id"`
	ProductName    string `json:"product_name"`
	UnitPriceCents int64  `json:"unit_price_cents"`
	Quantity       int    `json:"quantity"`
}

// ItemInput 是客户端提交的下单行，只包含商品 id 和数量。
// 价格、名称由服务端从数据库读，绝不相信客户端传来的金额。
type ItemInput struct {
	ProductID int64 `json:"product_id"`
	Quantity  int   `json:"quantity"`
}

type CreateInput struct {
	UserID int64       `json:"user_id"`
	Items  []ItemInput `json:"items"`
}

// ListFilter 在公共分页参数上多一个"按用户过滤"。
type ListFilter struct {
	page.Filter
	UserID int64 // 0 表示不过滤
}

type Page = page.Page[Order]
