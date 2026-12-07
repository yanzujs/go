package user

import "time"

// User 对应 users 表的一行。
type User struct {
	ID        int64     `json:"id" db:"id"`
	Name      string    `json:"name" db:"name"`
	CreatedAt time.Time `json:"created_at" db:"created_at"`
	UpdatedAt time.Time `json:"updated_at" db:"updated_at"`
}

// ListFilter 是列表查询条件：handler 解析、service 校验、repo 执行。
type ListFilter struct {
	Query  string // 名称模糊搜索，空字符串表示不过滤
	Limit  int
	Offset int
	SortBy string // id | name | created_at | updated_at
	Order  string // asc | desc
}

// Page 是分页结果。Count 是本页条数，Total 是过滤后的总条数。
type Page struct {
	Data   []User `json:"data"`
	Count  int    `json:"count"`
	Total  int    `json:"total"`
	Limit  int    `json:"limit"`
	Offset int    `json:"offset"`
}
