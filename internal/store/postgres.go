package store

import (
	"context"
	"database/sql"

	"github.com/lib/pq"
)

// Postgres reads contracted prices from the supplier_prices table (see db/schema.sql).
type Postgres struct{ DB *sql.DB }

// Prices fetches every requested SKU in one round trip with = ANY($2).
func (p Postgres) Prices(ctx context.Context, supplier string, skus []string) (map[string]int64, error) {
	rows, err := p.DB.QueryContext(ctx,
		`SELECT sku, unit_price_cents FROM supplier_prices WHERE supplier = $1 AND sku = ANY($2)`,
		supplier, pq.Array(skus))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]int64, len(skus))
	for rows.Next() {
		var sku string
		var cents int64
		if err := rows.Scan(&sku, &cents); err != nil {
			return nil, err
		}
		out[sku] = cents
	}
	return out, rows.Err()
}

// Ping is used by the readiness check.
func (p Postgres) Ping(ctx context.Context) error { return p.DB.PingContext(ctx) }
