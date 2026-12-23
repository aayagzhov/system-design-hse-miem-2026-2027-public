-- booking: COUNT оплаченных мест конкретного сектора вместо чтения всех мест события.
CREATE INDEX CONCURRENTLY IF NOT EXISTS holds_sector_confirmed_idx ON holds(event_id, sector_id) WHERE status = 'confirmed';
