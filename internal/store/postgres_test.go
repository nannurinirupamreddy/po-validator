package store

import (
	"context"
	"database/sql"
	"os"
	"testing"

	_ "github.com/lib/pq"
)

// Integration test: runs only when DATABASE_URL points at a Postgres with db/schema.sql applied.
func TestPostgresPrices(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL not set")
	}
	db, err := sql.Open("postgres", url)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if _, err := db.ExecContext(ctx, `DELETE FROM supplier_prices WHERE supplier IN ('t-acme','t-other')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO supplier_prices VALUES
		('t-acme','BOLT',45),('t-acme','NUT',12),('t-other','BOLT',99)`); err != nil {
		t.Fatal(err)
	}
	got, err := Postgres{DB: db}.Prices(ctx, "t-acme", []string{"BOLT", "NUT", "MISSING"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got["BOLT"] != 45 || got["NUT"] != 12 {
		t.Fatalf("got %v", got)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO supplier_prices VALUES ('t-acme','NEG',-1)`); err == nil {
		t.Fatal("negative price should violate the CHECK constraint")
	}
}
