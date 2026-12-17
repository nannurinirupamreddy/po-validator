CREATE TABLE IF NOT EXISTS supplier_prices (
    supplier          TEXT   NOT NULL,
    sku               TEXT   NOT NULL,
    unit_price_cents  BIGINT NOT NULL CHECK (unit_price_cents >= 0),
    PRIMARY KEY (supplier, sku)
);
