package order

import (
	"time"

	"gindemo/internal/platform/page"
)

// 订单状态机：created → paid → shipped → completed；
// created 也可以直接 → cancelled；paid / shipped / completed 在退款审核通过后 → refunded。
// refunded 是终态：不能再支付、发货、确认收货或取消。
const (
	StatusCreated   = "created"
	StatusPaid      = "paid"
	StatusShipped   = "shipped"
	StatusCompleted = "completed"
	StatusCancelled = "cancelled"
	StatusRefunded  = "refunded"
)

// Order 是一张订单，Items 是下单瞬间的商品快照。
// 价格/名称存快照而不是每次 join products：商品后来改价、改名，历史订单不能跟着变。
type Order struct {
	ID          int64        `json:"id"`               // 订单主键
	UserID      int64        `json:"user_id"`          // 下单用户 ID
	TotalCents  int64        `json:"total_cents"`      // 订单总金额，单位：分
	Status      string       `json:"status"`           // 状态：created / paid / shipped / completed / cancelled / refunded
	TrackingNo  *string      `json:"tracking_no"`      // 物流单号；nil 表示还没发货
	ShippedAt   *time.Time   `json:"shipped_at"`       // 发货时间；nil 表示未发货
	CompletedAt *time.Time   `json:"completed_at"`     // 确认收货/完成时间；nil 表示未完成
	Items       []Item       `json:"items,omitempty"`  // 商品明细快照（仅详情接口返回）
	Events      []OrderEvent `json:"events,omitempty"` // 订单操作轨迹（仅详情接口返回）
	CreatedAt   time.Time    `json:"created_at"`       // 创建时间
	UpdatedAt   time.Time    `json:"updated_at"`       // 最后更新时间
}

type Item struct {
	ProductID      int64  `json:"product_id"`       // 商品 ID
	ProductName    string `json:"product_name"`     // 下单时的商品名快照
	UnitPriceCents int64  `json:"unit_price_cents"` // 下单时的单价快照，单位：分
	Quantity       int    `json:"quantity"`         // 数量
}

// OrderEvent 是订单生命周期里的一次状态变更记录（时间线）。
// Action 取值和订单状态同名：created / paid / shipped / completed / cancelled / refunded。
type OrderEvent struct {
	ID          int64     `json:"id"`            // 事件主键
	Action      string    `json:"action"`        // 动作：created / paid / shipped / completed / cancelled / refunded
	ActorUserID *int64    `json:"actor_user_id"` // 执行动作的用户 ID；nil 表示未知
	Note        string    `json:"note"`          // 备注，例如发货时记录“快递单号：...”
	CreatedAt   time.Time `json:"created_at"`    // 事件发生时间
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
	// IdempotencyKey 来自请求头而不是 body：json:"-" 防止客户端用 body 覆盖它。
	IdempotencyKey string `json:"-"`
	// ActorUserID 是真正发起请求的登录用户（管理员替别人下单时和 UserID 不同）。
	// 只用于订单轨迹的操作人，不能由客户端 body 指定。
	ActorUserID int64 `json:"-"`
}

// CreateResult 区分"这次真的创建了"和"命中了幂等键、把上一次的结果还给你"。
// handler 用它决定回 201 还是 200。
type CreateResult struct {
	Order    *Order `json:"order"`
	Replayed bool   `json:"replayed"`
}

// ListFilter 在公共分页参数上多一个"按用户过滤"。
type ListFilter struct {
	page.Filter
	UserID int64 // 0 表示不过滤
}

type Page = page.Page[Order]
