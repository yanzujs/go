// Package page 提供跨领域复用的分页参数和分页结果。
// 用泛型是为了让 user / product / order 共用同一套 JSON 结构，
// 而不是每个 domain 各抄一份 Page。
package page

// Filter 是列表查询条件：handler 解析、service 校验、repo 执行。
type Filter struct {
	Query  string // 名称模糊搜索，空字符串表示不过滤
	Limit  int
	Offset int
	SortBy string // 由各 domain 自己定义白名单
	Order  string // asc | desc
}

// Page 是分页结果。Count 是本页条数，Total 是过滤后的总条数。
type Page[T any] struct {
	Data   []T `json:"data"`
	Count  int `json:"count"`
	Total  int `json:"total"`
	Limit  int `json:"limit"`
	Offset int `json:"offset"`
}
