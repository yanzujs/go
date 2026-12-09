// Package sqlutil 放跨领域复用的 SQL 小工具。
package sqlutil

import "strings"

// LikePattern 把用户输入转成 ILIKE 模式，并转义 % _ \，
// 避免搜索词里的通配符改变 SQL 语义。
func LikePattern(q string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + r.Replace(q) + "%"
}
