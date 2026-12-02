package catalog

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// These tests require a disposable PostgreSQL database with migrations 00001-00006 applied.
func integrationCatalogRepository(t *testing.T) *Repository {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set; skipping PostgreSQL catalog integration test")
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

func createIntegrationProduct(t *testing.T, repo *Repository) Product {
	t.Helper()
	key := fmt.Sprintf("%d", time.Now().UnixNano())
	product, err := repo.Create(context.Background(), CreateInput{
		SKU: "IT" + key, Name: "Integration product " + key,
		Slug: "integration-product-" + key, ProductType: "configurable", BasePrice: stringPtr("100.00"),
	})
	if err != nil {
		t.Fatalf("create integration product: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		// Disable audit triggers only for teardown; otherwise cascading deletes
		// would immediately create new history rows and correctly block hard deletion.
		triggers := []struct{ table, name string }{
			{"products", "products_history"},
			{"catalog_skus", "catalog_skus_history"},
			{"product_variants", "product_variants_history"},
			{"product_options", "product_options_history"},
			{"product_option_values", "product_option_values_history"},
			{"product_variant_options", "product_variant_options_history"},
			{"product_images", "product_images_history"},
			{"product_categories", "product_categories_history"},
		}
		for _, trigger := range triggers {
			_, _ = repo.pool.Exec(ctx, `ALTER TABLE `+trigger.table+` DISABLE TRIGGER `+trigger.name)
		}
		_, _ = repo.pool.Exec(ctx, `DELETE FROM product_history WHERE product_id=$1`, product.ID)
		_, _ = repo.pool.Exec(ctx, `DELETE FROM product_slug_history WHERE product_id=$1`, product.ID)
		_, _ = repo.pool.Exec(ctx, `DELETE FROM products WHERE id=$1`, product.ID)
		for _, trigger := range triggers {
			_, _ = repo.pool.Exec(ctx, `ALTER TABLE `+trigger.table+` ENABLE TRIGGER `+trigger.name)
		}
	})
	return product
}

func stringPtr(value string) *string { return &value }

func TestRepositoryIntegrationDefaultVariantUsesProductNameFallback(t *testing.T) {
	repo := integrationCatalogRepository(t)
	ctx := context.Background()
	product := createIntegrationProduct(t, repo)
	if len(product.Variants) != 1 {
		t.Fatalf("created product variants=%d, want 1", len(product.Variants))
	}
	variant := product.Variants[0]
	if variant.NameOverride != nil {
		t.Fatalf("default variant name_override=%q, want nil", *variant.NameOverride)
	}
	updatedName := product.Name + " renamed"
	_, err := repo.Update(ctx, product.ID, UpdateInput{Name: &updatedName})
	if err != nil {
		t.Fatalf("rename product: %v", err)
	}
	variants, err := repo.ListVariants(ctx, product.ID)
	if err != nil {
		t.Fatalf("list variants: %v", err)
	}
	if variants[0].Name != updatedName {
		t.Fatalf("variant name=%q, want renamed product name %q", variants[0].Name, updatedName)
	}
}

func TestRepositoryIntegrationPublishedStructureRequiresUnpublish(t *testing.T) {
	repo := integrationCatalogRepository(t)
	ctx := context.Background()
	product := createIntegrationProduct(t, repo)
	option, err := repo.CreateOption(ctx, product.ID, CreateOptionInput{Name: "Material", IsRequired: true})
	if err != nil {
		t.Fatalf("create required option: %v", err)
	}
	value, err := repo.CreateOptionValue(ctx, product.ID, option.ID, CreateOptionValueInput{Value: "Birch"})
	if err != nil {
		t.Fatalf("create option value: %v", err)
	}
	if err := repo.SetVariantOption(ctx, product.ID, product.Variants[0].ID, SetVariantOptionInput{OptionID: option.ID, ValueID: value.ID}); err != nil {
		t.Fatalf("assign required option: %v", err)
	}
	if _, err := repo.Publish(ctx, product.ID); err != nil {
		t.Fatalf("publish configured product: %v", err)
	}
	if _, err := repo.CreateVariant(ctx, product.ID, CreateVariantInput{}); !errors.Is(err, ErrConflict) {
		t.Fatalf("CreateVariant error=%v, want ErrConflict for published product", err)
	}
	if _, err := repo.CreateOption(ctx, product.ID, CreateOptionInput{Name: "Size", IsRequired: true}); !errors.Is(err, ErrConflict) {
		t.Fatalf("CreateOption error=%v, want ErrConflict for published product", err)
	}
	if _, err := repo.Unpublish(ctx, product.ID); err != nil {
		t.Fatalf("unpublish product: %v", err)
	}
	newVariant, err := repo.CreateVariant(ctx, product.ID, CreateVariantInput{})
	if err != nil {
		t.Fatalf("create variant after unpublish: %v", err)
	}
	if _, err := repo.Publish(ctx, product.ID); !errors.Is(err, ErrPublicationBlocked) {
		t.Fatalf("Publish error=%v, want ErrPublicationBlocked for incomplete variant", err)
	}
	if err := repo.SetVariantOption(ctx, product.ID, newVariant.ID, SetVariantOptionInput{OptionID: option.ID, ValueID: value.ID}); err != nil {
		t.Fatalf("assign option to new variant: %v", err)
	}
	if _, err := repo.Publish(ctx, product.ID); err != nil {
		t.Fatalf("republish fully configured product: %v", err)
	}
}

func TestRepositoryIntegrationHistoryCapturesProductAndRelatedChanges(t *testing.T) {
	repo := integrationCatalogRepository(t)
	ctx := context.Background()
	product := createIntegrationProduct(t, repo)
	newName := product.Name + " changed"
	if _, err := repo.Update(ctx, product.ID, UpdateInput{Name: &newName}); err != nil {
		t.Fatalf("update product: %v", err)
	}
	if _, err := repo.CreateOption(ctx, product.ID, CreateOptionInput{Name: "Finish"}); err != nil {
		t.Fatalf("create option: %v", err)
	}
	entries, err := repo.ListHistory(ctx, product.ID, 100)
	if err != nil {
		t.Fatalf("list history: %v", err)
	}
	foundUpdate, foundOption := false, false
	for _, entry := range entries {
		if entry.EventType == "UPDATE" && entry.EntityType == "products" && strings.Contains(string(entry.NewData), newName) {
			foundUpdate = true
		}
		if entry.EventType == "INSERT" && entry.EntityType == "product_options" {
			foundOption = true
		}
	}
	if !foundUpdate || !foundOption {
		t.Fatalf("history missing expected product update or option creation: update=%v option=%v entries=%+v", foundUpdate, foundOption, entries)
	}
}

func TestRepositoryIntegrationCategoriesAndImageLifecycle(t *testing.T) {
	repo := integrationCatalogRepository(t)
	ctx := context.Background()
	categorySlug := fmt.Sprintf("catalog-integration-%d", time.Now().UnixNano())
	var categoryID string
	if err := repo.pool.QueryRow(ctx, `INSERT INTO categories(name,slug) VALUES($1,$2) RETURNING id`, "Catalog integration", categorySlug).Scan(&categoryID); err != nil {
		t.Fatalf("create integration category: %v", err)
	}
	t.Cleanup(func() { _, _ = repo.pool.Exec(context.Background(), `DELETE FROM categories WHERE id=$1`, categoryID) })
	product := createIntegrationProduct(t, repo)
	if _, err := repo.SetCategories(ctx, product.ID, SetCategoriesInput{CategoryIDs: []string{categoryID}, PrimaryCategoryID: &categoryID}); err != nil {
		t.Fatalf("assign product category: %v", err)
	}
	image, err := repo.CreateImage(ctx, product.ID, CreateImageInput{ImageURL: "https://cdn.example.test/product.png", IsPrimary: true})
	if err != nil {
		t.Fatalf("create product image: %v", err)
	}
	newAlt := "Updated image description"
	updated, err := repo.UpdateImage(ctx, product.ID, image.ID, UpdateImageInput{AltText: NullableString{Set: true, Value: &newAlt}})
	if err != nil {
		t.Fatalf("update product image: %v", err)
	}
	if updated.AltText == nil || *updated.AltText != newAlt {
		t.Fatalf("updated alt_text=%v, want %q", updated.AltText, newAlt)
	}
	if err := repo.DeleteImage(ctx, product.ID, image.ID); err != nil {
		t.Fatalf("delete product image: %v", err)
	}
	got, err := repo.Get(ctx, product.ID)
	if err != nil {
		t.Fatalf("get product after relation changes: %v", err)
	}
	if len(got.Categories) != 1 || got.Categories[0].ID != categoryID || !got.Categories[0].IsPrimary {
		t.Fatalf("product categories=%+v, want one primary category", got.Categories)
	}
	if len(got.Images) != 0 {
		t.Fatalf("product images=%d after deletion, want 0", len(got.Images))
	}
}
