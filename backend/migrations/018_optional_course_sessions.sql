-- Catalog-level optional procedures fill gaps; existing procedures are mandatory.
ALTER TABLE procedures ADD COLUMN is_optional BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE appointments ADD COLUMN is_optional BOOLEAN NOT NULL DEFAULT FALSE;
