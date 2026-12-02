package categories

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

// These tests require TEST_DATABASE_URL and migrations 00001-00003.
// Use a disposable test database, not the development database.

func TestRepositoryIntegrationConcurrentChildCreation(t *testing.T) {
	repo := integrationRepository(t)
	ctx := context.Background()

	parent, err := repo.Create(ctx, CreateInput{
		Name: "Concurrent parent",
		Slug: uniqueSlug("concurrent-parent"),
	})
	if err != nil {
		t.Fatalf("create parent: %v", err)
	}
	t.Cleanup(func() { _ = repo.Delete(context.Background(), parent.ID) })

	const workers = 8
	start := make(chan struct{})
	errs := make(chan error, workers)
	var wg sync.WaitGroup

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			_, err := repo.Create(ctx, CreateInput{
				ParentID: &parent.ID,
				Name:     fmt.Sprintf("Concurrent child %d", i),
				Slug:     uniqueSlug(fmt.Sprintf("concurrent-child-%d", i)),
			})
			errs <- err
		}(i)
	}

	close(start)
	wg.Wait()
	close(errs)

	for err := range errs {
		if err != nil {
			t.Errorf("concurrent child creation returned error: %v", err)
		}
	}

	var childCount int
	if err := repo.pool.QueryRow(ctx,
		`SELECT count(*) FROM categories WHERE parent_id=$1`, parent.ID,
	).Scan(&childCount); err != nil {
		t.Fatalf("count children: %v", err)
	}
	if childCount != workers {
		t.Fatalf("child count = %d, want %d", childCount, workers)
	}

	// Remove children so the parent cleanup can succeed.
	if _, err := repo.pool.Exec(ctx, `DELETE FROM categories WHERE parent_id=$1`, parent.ID); err != nil {
		t.Fatalf("cleanup children: %v", err)
	}
}

func TestRepositoryIntegrationConcurrentParentDeleteAndChildCreate(t *testing.T) {
	repo := integrationRepository(t)
	ctx := context.Background()

	for i := 0; i < 10; i++ {
		parent, err := repo.Create(ctx, CreateInput{
			Name: "Delete-create race",
			Slug: uniqueSlug("delete-create-race"),
		})
		if err != nil {
			t.Fatalf("iteration %d: create parent: %v", i, err)
		}

		start := make(chan struct{})
		var wg sync.WaitGroup
		var createErr, deleteErr error
		wg.Add(2)

		go func() {
			defer wg.Done()
			<-start
			_, createErr = repo.Create(ctx, CreateInput{
				ParentID: &parent.ID,
				Name:     "Racing child",
				Slug:     uniqueSlug("racing-child"),
			})
		}()
		go func() {
			defer wg.Done()
			<-start
			deleteErr = repo.Delete(ctx, parent.ID)
		}()

		close(start)
		wg.Wait()

		switch {
		case createErr == nil && errors.Is(deleteErr, ErrHasChildren):
			// Child creation won the parent-row lock. Parent deletion saw the child.
			var childID string
			if err := repo.pool.QueryRow(ctx,
				`SELECT id FROM categories WHERE parent_id=$1`, parent.ID,
			).Scan(&childID); err != nil {
				t.Fatalf("iteration %d: find created child: %v", i, err)
			}
			if err := repo.Delete(ctx, childID); err != nil {
				t.Fatalf("iteration %d: delete child: %v", i, err)
			}
			if err := repo.Delete(ctx, parent.ID); err != nil {
				t.Fatalf("iteration %d: delete parent after child: %v", i, err)
			}
		case errors.Is(createErr, ErrParentNotFound) && deleteErr == nil:
			// Parent deletion won the lock. Child creation found no parent.
		default:
			t.Fatalf("iteration %d: unexpected race result: create=%v, delete=%v", i, createErr, deleteErr)
		}
	}
}

func TestRepositoryIntegrationConcurrentMutualCategoryMove(t *testing.T) {
	repo := integrationRepository(t)
	ctx := context.Background()

	const iterations = 20
	deadlocks := 0

	for i := 0; i < iterations; i++ {
		a, err := repo.Create(ctx, CreateInput{Name: "Move A", Slug: uniqueSlug("move-a")})
		if err != nil {
			t.Fatalf("iteration %d: create A: %v", i, err)
		}
		b, err := repo.Create(ctx, CreateInput{Name: "Move B", Slug: uniqueSlug("move-b")})
		if err != nil {
			_ = repo.Delete(ctx, a.ID)
			t.Fatalf("iteration %d: create B: %v", i, err)
		}

		start := make(chan struct{})
		var wg sync.WaitGroup
		var errA, errB error
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			_, errA = repo.Update(ctx, a.ID, UpdateInput{
				ParentID: NullableString{Set: true, Value: &b.ID},
			})
		}()
		go func() {
			defer wg.Done()
			<-start
			_, errB = repo.Update(ctx, b.ID, UpdateInput{
				ParentID: NullableString{Set: true, Value: &a.ID},
			})
		}()
		close(start)
		wg.Wait()

		var pgErr *pgconn.PgError
		if errors.As(errA, &pgErr) && pgErr.Code == "40P01" {
			deadlocks++
		}
		pgErr = nil
		if errors.As(errB, &pgErr) && pgErr.Code == "40P01" {
			deadlocks++
		}

		// Exactly one move may succeed. The other must see the new hierarchy
		// and reject the operation, or PostgreSQL may abort it as a deadlock.
		oneSucceeded := (errA == nil) != (errB == nil)
		if !oneSucceeded {
			t.Fatalf("iteration %d: expected exactly one successful move, got A=%v B=%v", i, errA, errB)
		}
		otherErr := errA
		if errA == nil {
			otherErr = errB
		}
		if !errors.Is(otherErr, ErrInvalid) &&
			!errors.Is(otherErr, ErrHasChildren) {
			var deadlock *pgconn.PgError
			if !errors.As(otherErr, &deadlock) || deadlock.Code != "40P01" {
				t.Fatalf("iteration %d: unexpected losing move error: %v", i, otherErr)
			}
		}

		// Restore both rows to root before cleanup, regardless of which move won.
		if _, err := repo.Update(ctx, a.ID, UpdateInput{ParentID: NullableString{Set: true}}); err != nil {
			t.Fatalf("iteration %d: restore A: %v", i, err)
		}
		if _, err := repo.Update(ctx, b.ID, UpdateInput{ParentID: NullableString{Set: true}}); err != nil {
			t.Fatalf("iteration %d: restore B: %v", i, err)
		}
		if err := repo.Delete(ctx, a.ID); err != nil {
			t.Fatalf("iteration %d: cleanup A: %v", i, err)
		}
		if err := repo.Delete(ctx, b.ID); err != nil {
			t.Fatalf("iteration %d: cleanup B: %v", i, err)
		}
	}

	if deadlocks > 0 {
		t.Logf("observed %d PostgreSQL deadlocks across %d mutual-move races", deadlocks, iterations)
	} else {
		t.Log("no PostgreSQL deadlock observed in this run; this does not prove the lock-order risk is absent")
	}

}
