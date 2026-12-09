package user

import (
	"time"

	"gindemo/internal/platform/page"
)

// User 对应 users 表的一行。
// Version 是乐观锁的版本号：每次更新 +1，客户端改数据时必须带上自己看到的版本。
type User struct {
	ID        int64     `json:"id" db:"id"`
	Name      string    `json:"name" db:"name"`
	Version   int64     `json:"version" db:"version"`
	CreatedAt time.Time `json:"created_at" db:"created_at"`
	UpdatedAt time.Time `json:"updated_at" db:"updated_at"`
}

// ListFilter / Page 直接复用平台包，第二个 domain 出现时就不用再抄一遍分页结构。
type ListFilter = page.Filter
type Page = page.Page[User]
