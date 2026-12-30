package order

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// orderRow 是 orders 表的 GORM 持久化模型（含不对外暴露的幂等键）。
type orderRow struct {
	ID             int64
	UserID         int64
	TotalCents     int64
	Status         string
	IdempotencyKey *string
	CreatedAt      time.Time
	UpdatedAt      time.Time
	TrackingNo     *string
	ShippedAt      *time.Time
	CompletedAt    *time.Time
}

func (orderRow) TableName() string { return "orders" }

type orderItemRow struct {
	ID             int64
	OrderID        int64
	ProductID      int64
	ProductName    string
	UnitPriceCents int64
	Quantity       int
}

func (orderItemRow) TableName() string { return "order_items" }

type orderEventRow struct {
	ID          int64
	OrderID     int64
	Action      string
	ActorUserID *int64
	Note        string
	CreatedAt   time.Time
}

func (orderEventRow) TableName() string { return "order_events" }

// Repo 只负责数据库访问：所有读写都通过 GORM 完成。
// Repo 持有的 *gorm.DB 可以来自连接池，也可以来自 service 开启的事务；
// 放进事务里的 Repo 与事务共享同一个连接，所以"扣库存 + 建订单"一起提交/回滚。
type Repo struct {
	db *gorm.DB
}

func NewRepo(db *gorm.DB) *Repo {
	return &Repo{db: db}
}

func orderFromRow(o orderRow) *Order {
	return &Order{
		ID:          o.ID,
		UserID:      o.UserID,
		TotalCents:  o.TotalCents,
		Status:      o.Status,
		TrackingNo:  o.TrackingNo,
		ShippedAt:   o.ShippedAt,
		CompletedAt: o.CompletedAt,
		CreatedAt:   o.CreatedAt,
		UpdatedAt:   o.UpdatedAt,
	}
}

func itemsFromRows(rows []orderItemRow) []Item {
	items := make([]Item, 0, len(rows))
	for _, row := range rows {
		items = append(items, Item{
			ProductID:      row.ProductID,
			ProductName:    row.ProductName,
			UnitPriceCents: row.UnitPriceCents,
			Quantity:       row.Quantity,
		})
	}
	return items
}

func eventsFromRows(rows []orderEventRow) []OrderEvent {
	events := make([]OrderEvent, 0, len(rows))
	for _, row := range rows {
		events = append(events, OrderEvent{
			ID:          row.ID,
			Action:      row.Action,
			ActorUserID: row.ActorUserID,
			Note:        row.Note,
			CreatedAt:   row.CreatedAt,
		})
	}
	return events
}

// Create 写入订单头和明细。它假定调用方已经把它放进事务里：
// 这里如果写明细失败，错误会向上抛，由外层 GORM Transaction 统一回滚。
//
// idempotencyKey 为空表示不做幂等；非空时靠唯一索引去重：
// ON CONFLICT DO NOTHING 不会写第二张单，RowsAffected 为 0，
// 于是返回 errDuplicateKey 让事务回滚——刚扣掉的库存会跟着退回去。
func (r *Repo) Create(ctx context.Context, userID int64, items []Item, idempotencyKey string, actorID int64) (*Order, error) {
	var total int64
	for _, it := range items {
		total += it.UnitPriceCents * int64(it.Quantity)
	}

	// 空串要传 NULL，否则所有"不带幂等键"的订单会互相冲突。
	var key *string
	if idempotencyKey != "" {
		key = &idempotencyKey
	}

	row := orderRow{
		UserID:         userID,
		TotalCents:     total,
		Status:         StatusCreated,
		IdempotencyKey: key,
	}
	res := r.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&row)
	if res.Error != nil {
		// 外键失败说明 user_id 不存在，翻译成字段校验错误，让 handler 回 400。
		if errors.Is(res.Error, gorm.ErrForeignKeyViolated) {
			return nil, invalid("user_id", "用户不存在")
		}
		return nil, fmt.Errorf("创建订单: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return nil, errDuplicateKey
	}

	if len(items) > 0 {
		itemRows := make([]orderItemRow, 0, len(items))
		for _, it := range items {
			itemRows = append(itemRows, orderItemRow{
				OrderID:        row.ID,
				ProductID:      it.ProductID,
				ProductName:    it.ProductName,
				UnitPriceCents: it.UnitPriceCents,
				Quantity:       it.Quantity,
			})
		}
		if err := r.db.WithContext(ctx).Create(&itemRows).Error; err != nil {
			return nil, fmt.Errorf("写入订单明细: %w", err)
		}
	}

	if actorID < 1 {
		actorID = userID
	}
	if err := r.AddEvent(ctx, row.ID, StatusCreated, actorID, ""); err != nil {
		return nil, err
	}

	o := orderFromRow(row)
	o.Items = items
	return o, nil
}

func (r *Repo) Get(ctx context.Context, id int64) (*Order, error) {
	var row orderRow
	err := r.db.WithContext(ctx).First(&row, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("查询订单 %d: %w", id, err)
	}

	var itemRows []orderItemRow
	if err := r.db.WithContext(ctx).Where("order_id = ?", id).Order("id ASC").Find(&itemRows).Error; err != nil {
		return nil, fmt.Errorf("查询订单 %d 明细: %w", id, err)
	}
	var eventRows []orderEventRow
	if err := r.db.WithContext(ctx).Where("order_id = ?", id).Order("id ASC").Find(&eventRows).Error; err != nil {
		return nil, fmt.Errorf("查询订单 %d 轨迹: %w", id, err)
	}

	o := orderFromRow(row)
	o.Items = itemsFromRows(itemRows)
	o.Events = eventsFromRows(eventRows)
	return o, nil
}

// GetByIdempotencyKey 按"用户 + 幂等键"找已经下过的单。
// 返回 ErrNotFound 表示这个键还没用过，可以放心下单。
func (r *Repo) GetByIdempotencyKey(ctx context.Context, userID int64, key string) (*Order, error) {
	var row orderRow
	err := r.db.WithContext(ctx).Select("id").
		Where("user_id = ? AND idempotency_key = ?", userID, key).
		Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("按幂等键查询订单: %w", err)
	}
	return r.Get(ctx, row.ID)
}

// updateOrder 是带前置状态条件的原子更新：WHERE 里同时带 id 和条件，
// 0 行时用 statusConflict 区分 404 与 409。更新后在同一个事务里读回最新行。
func (r *Repo) updateOrder(ctx context.Context, id int64, action, cond string, condArgs []any, updates map[string]any) (*Order, error) {
	updates["updated_at"] = gorm.Expr("now()")
	args := append([]any{id}, condArgs...)
	var out orderRow
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&orderRow{}).Where("id = ? AND "+cond, args...).Updates(updates)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return statusConflict(tx, id)
		}
		return tx.First(&out, id).Error
	})
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) || errors.Is(err, ErrNotFound) {
			return nil, ErrNotFound
		}
		if errors.Is(err, ErrStatusConflict) {
			return nil, err
		}
		return nil, fmt.Errorf("%s（订单 %d）: %w", action, id, err)
	}
	return orderFromRow(out), nil
}

// UpdateStatus 是条件更新：只有当前状态等于 from 才会改，把校验和写入合成一条原子语句。
// 0 行时再查一次，区分"订单不存在"(404) 和"状态已经变了"(409)。
func (r *Repo) UpdateStatus(ctx context.Context, id int64, from, to string) (*Order, error) {
	return r.updateOrder(ctx, id, "更新订单状态", "status = ?", []any{from}, map[string]any{"status": to})
}

// statusConflict 在条件 UPDATE 影响 0 行时再查一次状态：
// 订单不存在 → ErrNotFound；存在但状态不对 → StatusConflictError。
func statusConflict(tx *gorm.DB, id int64) error {
	var cur orderRow
	err := tx.Select("status").First(&cur, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("查询订单 %d 状态: %w", id, err)
	}
	return &StatusConflictError{Current: cur.Status}
}

// Ship 把 paid 的订单置为 shipped，同时记录物流单号和发货时间。
func (r *Repo) Ship(ctx context.Context, id int64, trackingNo string) (*Order, error) {
	return r.updateOrder(ctx, id, "发货订单", "status = ?", []any{StatusPaid}, map[string]any{
		"status":      StatusShipped,
		"tracking_no": trackingNo,
		"shipped_at":  gorm.Expr("now()"),
	})
}

// Complete 把 shipped 的订单置为 completed，并记录完成时间。
func (r *Repo) Complete(ctx context.Context, id int64) (*Order, error) {
	return r.updateOrder(ctx, id, "完成订单", "status = ?", []any{StatusShipped}, map[string]any{
		"status":       StatusCompleted,
		"completed_at": gorm.Expr("now()"),
	})
}

// Refund 把 paid / shipped / completed 的订单置为 refunded（退款审核通过时由退款域调用）。
// 退款单状态、回补库存和轨迹都在调用方的同一个事务里完成；状态不符时返回 409 领域错误。
func (r *Repo) Refund(ctx context.Context, id int64) (*Order, error) {
	return r.updateOrder(ctx, id, "退款订单", "status IN ('paid', 'shipped', 'completed')", nil, map[string]any{
		"status": StatusRefunded,
	})
}

// AddEvent 写一条订单轨迹。调用方负责事务，让轨迹和状态变更一起提交/回滚。
func (r *Repo) AddEvent(ctx context.Context, orderID int64, action string, actorID int64, note string) error {
	var actor *int64
	if actorID > 0 {
		actor = &actorID
	}
	row := orderEventRow{
		OrderID:     orderID,
		Action:      action,
		ActorUserID: actor,
		Note:        note,
	}
	if err := r.db.WithContext(ctx).Create(&row).Error; err != nil {
		return fmt.Errorf("写入订单 %d 的轨迹: %w", orderID, err)
	}
	return nil
}

// List 返回订单头，不带明细（列表页通常不需要每单的明细）。
func (r *Repo) List(ctx context.Context, f ListFilter) ([]Order, int, error) {
	base := func() *gorm.DB {
		q := r.db.WithContext(ctx).Model(&orderRow{})
		if f.UserID > 0 {
			q = q.Where("user_id = ?", f.UserID)
		}
		return q
	}

	var total int64
	if err := base().Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("统计订单总数: %w", err)
	}

	sortBy, sortDir := f.SortBy, f.Order
	if sortBy == "" {
		sortBy = "id"
	}
	if sortDir == "" {
		sortDir = "asc"
	}
	var rows []orderRow
	if err := base().Order(sortBy + " " + sortDir).Limit(f.Limit).Offset(f.Offset).Find(&rows).Error; err != nil {
		return nil, 0, fmt.Errorf("查询订单列表: %w", err)
	}
	orders := make([]Order, 0, len(rows))
	for _, row := range rows {
		orders = append(orders, *orderFromRow(row))
	}
	return orders, int(total), nil
}
