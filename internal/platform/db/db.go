// Package db 提供"池或事务都能当同一个东西用"的抽象。
//
// pgxpool.Pool 和 pgx.Tx 都实现了 Querier 的三个方法，
// 所以 repo 只要持有 Querier，就能在普通查询和事务里复用同一套代码。
package db

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Querier 是 *pgxpool.Pool 和 pgx.Tx 的公共子集。
type Querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Beginner 只要求能开事务。*pgxpool.Pool 满足它。
type Beginner interface {
	Begin(ctx context.Context) (pgx.Tx, error)
}

// DB 是"既能直接查询，也能开事务"的完整能力。
type DB interface {
	Querier
	Beginner
}

// InTx 执行 fn：fn 返回错误就回滚，否则提交。
// defer 里的 Rollback 在 Commit 之后调用会返回 ErrTxClosed，忽略即可。
func InTx(ctx context.Context, b Beginner, fn func(q Querier) error) error {
	tx, err := b.Begin(ctx)
	if err != nil {
		return fmt.Errorf("开启事务: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("提交事务: %w", err)
	}
	return nil
}
