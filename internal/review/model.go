package review

import (
	"time"

	"gindemo/internal/platform/page"
)

// 评价状态：published 会出现在商品评价列表和评分汇总里；
// hidden 只有管理员和评价作者本人能看到。
const (
	StatusPublished = "published"
	StatusHidden    = "hidden"
)

// Review 是一条商品评价。一个订单里的每种商品最多评价一次（order_id + product_id 唯一）。
// ProductName / UserName 来自列表查询的 join，仅用于展示；新增/审核接口返回时可能为空。
type Review struct {
	ID          int64      `json:"id"`                     // 评价主键
	OrderID     int64      `json:"order_id"`               // 所属订单 ID（orders.id）
	ProductID   int64      `json:"product_id"`             // 被评价的商品 ID（products.id）
	ProductName string     `json:"product_name,omitempty"` // 商品名称（join 出来的展示字段）
	UserID      int64      `json:"user_id"`                // 写评价的买家 ID（users.id）
	UserName    string     `json:"user_name,omitempty"`    // 买家显示名（join 出来的展示字段）
	Rating      int        `json:"rating"`                 // 评分：1 到 5 星
	Content     string     `json:"content"`                // 评价内容
	Status      string     `json:"status"`                 // 状态：published（展示中）/ hidden（已隐藏）
	AdminReply  string     `json:"admin_reply"`            // 管理员回复；空串表示还没回复
	RepliedBy   *int64     `json:"replied_by"`             // 回复的管理员用户 ID；nil 表示还没回复
	RepliedAt   *time.Time `json:"replied_at"`             // 回复时间；nil 表示还没回复
	CreatedAt   time.Time  `json:"created_at"`             // 提交评价时间
	UpdatedAt   time.Time  `json:"updated_at"`             // 最后更新时间
}

// CreateInput 是买家提交评价的输入。UserID 来自登录身份，不由客户端传入。
type CreateInput struct {
	OrderID   int64
	ProductID int64
	UserID    int64
	Rating    int
	Content   string
}

// ListFilter 在公共分页参数上增加按用户、商品、订单、状态、评分过滤；0/空串表示不过滤。
type ListFilter struct {
	page.Filter
	UserID    int64
	ProductID int64
	OrderID   int64
	Status    string
	Rating    int
}

type Page = page.Page[Review]

// ProductPage 是某个商品“已发布评价”的分页 + 评分汇总。
// Total 和 ReviewCount 都是已发布评价总数；后者的命名更贴近统计含义。
type ProductPage struct {
	Data          []Review `json:"data"`
	Count         int      `json:"count"`
	Total         int      `json:"total"`
	Limit         int      `json:"limit"`
	Offset        int      `json:"offset"`
	AverageRating float64  `json:"average_rating"` // 平均评分，没有评价时为 0
	ReviewCount   int      `json:"review_count"`   // 已发布评价数量
}
