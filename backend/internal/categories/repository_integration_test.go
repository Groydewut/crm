package categories

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sort"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// These tests use an explicitly configured disposable test database.
// Apply migrations 00001-00003 before running with TEST_DATABASE_URL set.
func integrationRepository(t *testing.T) *Repository {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set; skipping PostgreSQL integration test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("create PostgreSQL pool: %v", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		t.Fatalf("ping PostgreSQL: %v", err)
	}
	t.Cleanup(pool.Close)
	return NewRepository(pool)
}

func uniqueSlug(prefix string) string {
	return fmt.Sprintf("%s-%d", prefix, time.Now().UnixNano())
}

func TestRepositoryIntegrationRejectsMissingParent(t *testing.T) {
	repo := integrationRepository(t)
	ctx := context.Background()
	var missingID string
	if err := repo.pool.QueryRow(ctx, `SELECT gen_random_uuid()::text`).Scan(&missingID); err != nil {
		t.Fatalf("generate missing parent ID: %v", err)
	}
	_, err := repo.Create(ctx, CreateInput{
		ParentID: &missingID,
		Name:     "Child",
		Slug:     uniqueSlug("missing-parent"),
	})
	if !errors.Is(err, ErrParentNotFound) {
		t.Fatalf("Create error = %v, want ErrParentNotFound", err)
	}

	root, err := repo.Create(ctx, CreateInput{Name: "Move source", Slug: uniqueSlug("move-source")})
	if err != nil {
		t.Fatalf("create source category: %v", err)
	}
	t.Cleanup(func() { _ = repo.Delete(context.Background(), root.ID) })
	_, err = repo.Update(ctx, root.ID, UpdateInput{ParentID: NullableString{Set: true, Value: &missingID}})
	if !errors.Is(err, ErrParentNotFound) {
		t.Fatalf("Update error = %v, want ErrParentNotFound", err)
	}
}

func TestRepositoryIntegrationRejectsThirdLevelAndParentDeletion(t *testing.T) {
	repo := integrationRepository(t)
	ctx := context.Background()

	root, err := repo.Create(ctx, CreateInput{Name: "Integration root", Slug: uniqueSlug("root")})
	if err != nil {
		t.Fatalf("create root: %v", err)
	}
	child, err := repo.Create(ctx, CreateInput{ParentID: &root.ID, Name: "Integration child", Slug: uniqueSlug("child")})
	if err != nil {
		_ = repo.Delete(ctx, root.ID)
		t.Fatalf("create child: %v", err)
	}
	t.Cleanup(func() {
		_ = repo.Delete(context.Background(), child.ID)
		_ = repo.Delete(context.Background(), root.ID)
	})

	_, err = repo.Create(ctx, CreateInput{ParentID: &child.ID, Name: "Third level", Slug: uniqueSlug("third")})
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("third-level Create error = %v, want ErrInvalid", err)
	}
	if err := repo.Delete(ctx, root.ID); !errors.Is(err, ErrHasChildren) {
		t.Fatalf("Delete parent error = %v, want ErrHasChildren", err)
	}
}

func TestRepositoryIntegrationListHasStableTieBreak(t *testing.T) {
	repo := integrationRepository(t)
	ctx := context.Background()
	sharedName := uniqueSlug("same-name")
	first, err := repo.Create(ctx, CreateInput{Name: sharedName, Slug: uniqueSlug("same-a"), SortOrder: intPtr(7)})
	if err != nil {
		t.Fatalf("create first category: %v", err)
	}
	second, err := repo.Create(ctx, CreateInput{Name: sharedName, Slug: uniqueSlug("same-b"), SortOrder: intPtr(7)})
	if err != nil {
		_ = repo.Delete(ctx, first.ID)
		t.Fatalf("create second category: %v", err)
	}
	t.Cleanup(func() {
		_ = repo.Delete(context.Background(), first.ID)
		_ = repo.Delete(context.Background(), second.ID)
	})

	items, _, err := repo.List(ctx, ListFilter{Search: sharedName, Sort: "sort_order", Order: "asc", Limit: 100})
	if err != nil {
		t.Fatalf("list categories: %v", err)
	}
	ids := make([]string, 0, 2)
	for _, item := range items {
		if item.ID == first.ID || item.ID == second.ID {
			ids = append(ids, item.ID)
		}
	}
	want := []string{first.ID, second.ID}
	sort.Strings(want)
	if len(ids) != 2 || ids[0] != want[0] || ids[1] != want[1] {
		t.Fatalf("tie order = %v, want ID order %v", ids, want)
	}
}

func intPtr(v int) *int { return &v }
