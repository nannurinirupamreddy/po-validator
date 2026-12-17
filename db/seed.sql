INSERT INTO supplier_prices (supplier, sku, unit_price_cents) VALUES
    ('acme-industrial', 'BOLT-M8',     45),
    ('acme-industrial', 'NUT-M8',      12),
    ('acme-industrial', 'GLOVE-NITRL', 899),
    ('northwind-supply', 'PALLET-STD', 2450)
ON CONFLICT (supplier, sku) DO UPDATE SET unit_price_cents = EXCLUDED.unit_price_cents;
