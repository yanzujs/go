package order

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"gindemo/internal/platform/db"
	"gindemo/internal/product"
)

const (
	defaultLimit     = 20
	maxLimit         = 100
	maxItemsPerOrder = 20
	maxQuantity      = 99
)

// Repoer 是 Service 需要的订单存储能力。
type Repoer interface {
	Get(ctx context.Context, id int64) (*Order, error)
	List(ctx context.Context, f ListFilter) ([]Order, int, error)
	Create(ctx context.Context, userID int64, items []Item) (*Order, error)
}

// ProductStore 是"下单"对商品域的全部需求，只暴露扣库存。
// 定义在 order 包（使用方），product 包不需要知道订单的存在。
type ProductStore interface {
	DecreaseStock(ctx context.Context, id int64, qty int) (*product.Product, error)
}

// TxManager 把"开事务 + 构造事务内的 repo"封装起来。
// 这样 Service 不直接依赖 pgx，单测里塞一个假实现就能跑。
type TxManager interface {
	InTx(ctx context.Context, fn func(products ProductStore, orders Repoer) error) error
}

type Service struct {
	reads Repoer // 普通查询走连接池
	tx    TxManager
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{
		reads: NewRepo(pool),
		tx:    &pgTx{pool: pool},
	}
}

// pgTx 是 TxManager 的生产实现：在一个 pgx 事务里构造两个 repo。
type pgTx struct {
	pool *pgxpool.Pool
}

func (t *pgTx) InTx(ctx context.Context, fn func(ProductStore, Repoer) error) error {
	return db.InTx(ctx, t.pool, func(q db.Querier) error {
		return fn(product.NewRepo(q), NewRepo(q))
	})
}

func (s *Service) List(ctx context.Context, f ListFilter) (*Page, error) {
	if f.Limit == 0 {
		f.Limit = defaultLimit
	}
	if f.Limit < 1 || f.Limit > maxLimit {
		return nil, invalid("limit", "limit 必须在 1 到 100 之间")
	}
	if f.Offset < 0 {
		return nil, invalid("offset", "offset 不能为负数")
	}
	if f.UserID < 0 {
		return nil, invalid("user_id", "user_id 不能为负数")
	}

	switch f.SortBy {
	case "":
		f.SortBy = "id"
	case "id", "total_cents", "status", "created_at", "updated_at":
	default:
		return nil, invalid("sort", "sort 只支持 id、total_cents、status、created_at、updated_at")
	}

	switch strings.ToLower(f.Order) {
	case "":
		f.Order = "asc"
	case "asc", "desc":
		f.Order = strings.ToLower(f.Order)
	default:
		return nil, invalid("order", "order 只支持 asc、desc")
	}

	orders, total, err := s.reads.List(ctx, f)
	if err != nil {
		return nil, err
	}

	return &Page{
		Data:   orders,
		Count:  len(orders),
		Total:  total,
		Limit:  f.Limit,
		Offset: f.Offset,
	}, nil
}

func (s *Service) Get(ctx context.Context, id int64) (*Order, error) {
	return s.reads.Get(ctx, id)
}

// Create 是跨模块事务的核心：
// 同一事务里依次扣商品库存、写订单头、写订单明细，任何一步失败全部回滚。
func (s *Service) Create(ctx context.Context, in CreateInput) (*Order, error) {
	if in.UserID < 1 {
		return nil, invalid("user_id", "user_id 必须大于 0")
	}
	if len(in.Items) == 0 {
		return nil, invalid("items", "items 不能为空")
	}
	if len(in.Items) > maxItemsPerOrder {
		return nil, invalid("items", "一次最多下单 20 种商品")
	}

	items := make([]ItemInput, len(in.Items))
	copy(items, in.Items)

	seen := make(map[int64]bool, len(items))
	for i, it := range items {
		if it.ProductID < 1 {
			return nil, invalid(fmt.Sprintf("items[%d].product_id", i), "product_id 必须大于 0")
		}
		if it.Quantity < 1 || it.Quantity > maxQuantity {
			return nil, invalid(fmt.Sprintf("items[%d].quantity", i), "quantity 必须在 1 到 99 之间")
		}
		if seen[it.ProductID] {
			return nil, invalid(fmt.Sprintf("items[%d].product_id", i), "product_id 不能重复")
		}
		seen[it.ProductID] = true
	}

	// 按 product_id 排序再扣库存：所有订单用同一个加锁顺序，避免互相等待成死锁。
	sort.Slice(items, func(i, j int) bool { return items[i].ProductID < items[j].ProductID })

	var out *Order
	err := s.tx.InTx(ctx, func(products ProductStore, orders Repoer) error {
		snapshots := make([]Item, 0, len(items))
		for _, it := range items {
			p, err := products.DecreaseStock(ctx, it.ProductID, it.Quantity)
			if err != nil {
				return err
			}
			snapshots = append(snapshots, Item{
				ProductID:      p.ID,
				ProductName:    p.Name,
				UnitPriceCents: p.PriceCents,
				Quantity:       it.Quantity,
			})
		}

		o, err := orders.Create(ctx, in.UserID, snapshots)
		if err != nil {
			return err
		}
		out = o
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
