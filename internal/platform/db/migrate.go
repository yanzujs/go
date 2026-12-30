package db

import (
	"context"
	"database/sql"
	"embed"
	"fmt"

	"github.com/pressly/goose/v3"
)

// migrations 是随二进制一起发布的所有版本化迁移。
// 新增迁移就加一个编号更大的文件，绝不修改已经执行过的历史文件。
//
//go:embed migrations/*.sql
var migrations embed.FS

// Migrate 把尚未执行的迁移按版本顺序应用到数据库。
// goose 会建 goose_db_version 表记录已执行版本，所以每次启动都可以放心调用。
// 一个迁移里的 DDL 失败会整体回滚并返回错误，让服务启动失败而不是带病运行。
func Migrate(ctx context.Context, sqlDB *sql.DB) error {
	goose.SetBaseFS(migrations)
	if err := goose.SetDialect("postgres"); err != nil {
		return fmt.Errorf("设置迁移方言: %w", err)
	}
	if err := goose.UpContext(ctx, sqlDB, "migrations"); err != nil {
		return fmt.Errorf("执行数据库迁移: %w", err)
	}
	return nil
}
