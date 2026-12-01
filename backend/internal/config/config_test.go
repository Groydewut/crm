package config

import (
	"testing"
)

func TestLoadRequiresDatabaseURL(t *testing.T) {
	t.Setenv("DATABASE_URL", "")
	_, err := Load()
	if err == nil {
		t.Fatal("expected an error when DATABASE_URL is missing")
	}
}

func TestLoadAcceptsValidConfiguration(t *testing.T) {
	t.Setenv("APP_ENV", "test")
	t.Setenv("HTTP_ADDR", ":8080")
	t.Setenv("DATABASE_URL", "postgres://app:secret@localhost:5432/business_management?sslmode=disable")
	t.Setenv("DB_MAX_CONNS", "10")
	t.Setenv("DB_MIN_CONNS", "1")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.DBMaxConns != 10 || cfg.DBMinConns != 1 {
		t.Fatalf("unexpected pool limits: max=%d min=%d", cfg.DBMaxConns, cfg.DBMinConns)
	}
}

func TestLoadRejectsInvalidDatabaseURL(t *testing.T) {
	t.Setenv("DATABASE_URL", "mysql://localhost/app")
	if _, err := Load(); err == nil {
		t.Fatal("expected invalid database URL to be rejected")
	}
}

func TestGetCSVTrimsAndDropsEmptyValues(t *testing.T) {
	const key = "TEST_CSV_VALUES"
	t.Setenv(key, " http://localhost:3000, ,https://example.com ")
	got := getCSV(key)
	if len(got) != 2 || got[0] != "http://localhost:3000" || got[1] != "https://example.com" {
		t.Fatalf("unexpected CSV values: %#v", got)
	}
}
