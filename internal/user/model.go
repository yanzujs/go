package user

import (
	"time"

	"gindemo/internal/platform/page"
)

// User 对应 users 表的一行。
// Version 是乐观锁的版本号：每次更新 +1，客户端改数据时必须带上自己看到的版本。
// Username 是登录名；没有登录名的普通用户为空串（password_hash 也存在表里，
// 但故意不放进 User —— 它绝不能跟着 JSON 或缓存一起漏出去）。
type User struct {
	ID        int64     `json:"id" db:"id"`
	Name      string    `json:"name" db:"name"`
	Username  string    `json:"username" db:"username"`
	Version   int64     `json:"version" db:"version"`
	CreatedAt time.Time `json:"created_at" db:"created_at"`
	UpdatedAt time.Time `json:"updated_at" db:"updated_at"`
}

// ListFilter / Page 直接复用平台包，第二个 domain 出现时就不用再抄一遍分页结构。
type ListFilter = page.Filter
type Page = page.Page[User]
