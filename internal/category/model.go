package category

import (
	"time"

	"gindemo/internal/platform/page"
)

// Category 对应 categories 表的一行。
// Version 是乐观锁版本号，和用户/商品一样每次更新 +1。
type Category struct {
	ID        int64     `json:"id" db:"id"`
	Name      string    `json:"name" db:"name"`
	Version   int64     `json:"version" db:"version"`
	CreatedAt time.Time `json:"created_at" db:"created_at"`
	UpdatedAt time.Time `json:"updated_at" db:"updated_at"`
}

type ListFilter = page.Filter
type Page = page.Page[Category]
