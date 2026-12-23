ALTER TABLE holds DROP CONSTRAINT holds_price_snapshot;
ALTER TABLE holds DROP COLUMN price_sold_count;
ALTER TABLE holds DROP COLUMN price_minor;
ALTER TABLE holds DROP COLUMN sector_id;
DROP TABLE booking_sector_prices;
