package refund

import (
	"time"

	"gindemo/internal/platform/page"
)

// 退款申请状态机（只有 pending 能往下走）：
//
//	pending → approved：管理员通过，订单变为 refunded、回补库存并写订单轨迹
//	pending → rejected：管理员驳回，订单状态不变，买家可以重新申请
//	pending → cancelled：买家或管理员撤销，订单状态不变，可以重新申请
//
// approved / rejected / cancelled 都是终态，不能再次修改。
const (
	StatusPending   = "pending"
	StatusApproved  = "approved"
	StatusRejected  = "rejected"
	StatusCancelled = "cancelled"
)

// Refund 是一张整单退款申请。金额在申请时取订单的 total_cents；
// 订单金额创建后不会变，所以之后审核按这个金额整单退款。
// 同一订单同时最多只能有一条 pending / approved 的申请（部分唯一索引兜底）。
type Refund struct { 
	ID          int64      `json:"id"`           // 退款单主键
	OrderID     int64      `json:"order_id"`     // 关联订单 ID（orders.id）
	UserID      int64      `json:"user_id"`      // 买家用户 ID；管理员代为申请时也记订单买家
	AmountCents int64      `json:"amount_cents"` // 退款金额（整单），单位：分
	Reason      string     `json:"reason"`       // 买家填写的退款原因
	Status      string     `json:"status"`       // 状态：pending / approved / rejected / cancelled
	AdminNote   string     `json:"admin_note"`   // 管理员审核备注；驳回时必填
	HandledBy   *int64     `json:"handled_by"`   // 最后处理人的用户 ID；pending 时为 nil
	HandledAt   *time.Time `json:"handled_at"`   // 最后处理时间；pending 时为 nil
	CreatedAt   time.Time  `json:"created_at"`   // 申请时间
	UpdatedAt   time.Time  `json:"updated_at"`   // 最后更新时间
}

// ApplyInput 是买家（或管理员代买家）发起退款申请的输入。
// 金额、买家归属都从订单表读取，不接受客户端传入。
type ApplyInput struct {
	OrderID int64
	ActorID int64 // 当前登录用户，用于归属校验
	IsAdmin bool
	Reason  string
}

// ListFilter 在公共分页参数上增加按买家、订单、状态过滤；0/空串表示不过滤。
type ListFilter struct {
	page.Filter
	UserID  int64
	OrderID int64
	Status  string
}

type Page = page.Page[Refund]
