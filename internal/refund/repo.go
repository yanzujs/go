package refund

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"

	"gindemo/internal/order"
)

// Repo 只负责数据库访问：所有读写都通过 GORM 完成，并把数据库错误翻译成领域错误。
type Repo struct {
	db *gorm.DB
}

func NewRepo(db *gorm.DB) *Repo {
	return &Repo{db: db}
}

// TableName 让 GORM 把领域模型 Refund 直接映射到 refunds 表。
func (Refund) TableName() string { return "refunds" }

func (r *Repo) Get(ctx context.Context, id int64) (*Refund, error) {
	var out Refund
	err := r.db.WithContext(ctx).First(&out, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("查询退款申请 %d: %w", id, err)
	}
	return &out, nil
}

// Create 在一个事务里完成"校验订单状态 + 取金额 + 写申请"：
// 只有订单仍是 paid / shipped / completed 才能插入，金额直接取 orders.total_cents。
// 订单归属由 service 预先校验；并发重复申请由部分唯一索引 refunds_active_order_uidx 兜底。
func (r *Repo) Create(ctx context.Context, orderID int64, reason string) (*Refund, error) {
	var out Refund
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 用普通 SELECT（不拿行锁）读取订单快照，和原来 insert ... select 的语义一致。
		var o struct {
			ID         int64
			UserID     int64
			TotalCents int64
			Status     string
		}
		err := tx.Table("orders").Select("id, user_id, total_cents, status").Where("id = ?", orderID).Take(&o).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		switch o.Status {
		case order.StatusPaid, order.StatusShipped, order.StatusCompleted:
		default:
			return conflict("当前订单状态不能申请退款")
		}

		out = Refund{
			OrderID:     o.ID,
			UserID:      o.UserID,
			AmountCents: o.TotalCents,
			Reason:      reason,
			Status:      StatusPending,
		}
		return tx.Create(&out).Error
	})
	if err != nil {
		if errors.Is(err, gorm.ErrDuplicatedKey) {
			// 部分唯一索引：同一订单已有待审核/已通过的申请。
			return nil, conflict("该订单已有进行中的退款申请")
		}
		if errors.Is(err, gorm.ErrForeignKeyViolated) {
			// 订单或用户刚被删（极少见），按不存在处理。
			return nil, ErrNotFound
		}
		if errors.Is(err, ErrNotFound) || errors.Is(err, ErrStatusConflict) {
			return nil, err
		}
		return nil, fmt.Errorf("创建退款申请: %w", err)
	}
	return &out, nil
}

// UpdateStatus 是条件更新：只有当前状态为 pending 才会改。
// 0 行时再查一次，区分"退款单不存在"(404) 和"已经处理过了"(409)。
func (r *Repo) UpdateStatus(ctx context.Context, id int64, status, note string, handledBy int64) (*Refund, error) {
	updates := map[string]any{
		"status":     status,
		"admin_note": note,
		"handled_at": gorm.Expr("now()"),
		"updated_at": gorm.Expr("now()"),
	}
	if handledBy > 0 {
		updates["handled_by"] = handledBy
	} else {
		updates["handled_by"] = nil
	}

	var out Refund
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&Refund{}).Where("id = ? AND status = ?", id, StatusPending).Updates(updates)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			var cur Refund
			if err := tx.Select("status").First(&cur, id).Error; err != nil {
				return err
			}
			return conflict(fmt.Sprintf("退款申请已处理（当前状态 %s），不能重复操作", cur.Status))
		}
		return tx.First(&out, id).Error
	})
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		if errors.Is(err, ErrStatusConflict) {
			return nil, err
		}
		return nil, fmt.Errorf("更新退款申请 %d 状态: %w", id, err)
	}
	return &out, nil
}

func (r *Repo) List(ctx context.Context, f ListFilter) ([]Refund, int, error) {
	base := func() *gorm.DB {
		q := r.db.WithContext(ctx).Model(&Refund{})
		if f.UserID > 0 {
			q = q.Where("user_id = ?", f.UserID)
		}
		if f.OrderID > 0 {
			q = q.Where("order_id = ?", f.OrderID)
		}
		if f.Status != "" {
			q = q.Where("status = ?", f.Status)
		}
		return q
	}

	var total int64
	if err := base().Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("统计退款申请总数: %w", err)
	}

	sortBy, sortDir := f.SortBy, f.Order
	if sortBy == "" {
		sortBy = "id"
	}
	if sortDir == "" {
		sortDir = "asc"
	}
	var refunds []Refund
	if err := base().Order(sortBy + " " + sortDir).Limit(f.Limit).Offset(f.Offset).Find(&refunds).Error; err != nil {
		return nil, 0, fmt.Errorf("查询退款申请列表: %w", err)
	}
	if refunds == nil {
		refunds = []Refund{}
	}
	return refunds, int(total), nil
}
