-- booking: политика цены сектора и неизменяемый снимок цены hold.
CREATE TABLE booking_sector_prices (
    event_id uuid NOT NULL,
    sector_id uuid NOT NULL,
    base_minor bigint NOT NULL DEFAULT 500000 CHECK (base_minor > 0 AND base_minor <= 249999999999),
    step_size integer NOT NULL DEFAULT 100 CHECK (step_size > 0),
    growth_bps integer NOT NULL DEFAULT 1000 CHECK (growth_bps BETWEEN 0 AND 10000),
    PRIMARY KEY (event_id, sector_id)
);
COMMENT ON TABLE booking_sector_prices IS 'booking: неизменяемая во время продаж политика динамической цены, без FK в catalog';
ALTER TABLE holds ADD COLUMN sector_id uuid;
ALTER TABLE holds ADD COLUMN price_minor bigint CHECK (price_minor > 0 AND price_minor <= 249999999999);
ALTER TABLE holds ADD COLUMN price_sold_count bigint CHECK (price_sold_count >= 0);
ALTER TABLE holds ADD CONSTRAINT holds_price_snapshot CHECK (
    (sector_id IS NULL AND price_minor IS NULL AND price_sold_count IS NULL) OR
    (sector_id IS NOT NULL AND price_minor IS NOT NULL AND price_sold_count IS NOT NULL)
);
