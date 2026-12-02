package locks

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// CategoryTreeLockID — уникальный 64-битный ключ для advisory lock дерева категорий (ASCII "CATEGORY").
const CategoryTreeLockID int64 = 0x43415445474F5259

// LockCategoryTree захватывает транзакционную блокировку на дерево категорий.
// Блокировка автоматически снимается при Commit или Rollback транзакции tx.
func LockCategoryTree(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx,
		`SELECT pg_advisory_xact_lock($1)`,
		CategoryTreeLockID,
	)
	if err != nil {
		return fmt.Errorf("lock category tree: %w", err)
	}

	return nil
}
