package category

import (
	"time"

	"gindemo/internal/platform/page"
)

// Category 对应 categories 表的一行。
// Version 是乐观锁版本号，和用户/商品一样每次更新 +1。
type Category struct {
	ID        int64     `json:"id" db:"id"`                 // 分类主键
	Name      string    `json:"name" db:"name"`             // 分类名称（唯一）
	Version   int64     `json:"version" db:"version"`       // 乐观锁版本号：更新时带上旧版本
	CreatedAt time.Time `json:"created_at" db:"created_at"` // 创建时间
	UpdatedAt time.Time `json:"updated_at" db:"updated_at"` // 最后更新时间
}

type ListFilter = page.Filter
type Page = page.Page[Category]
