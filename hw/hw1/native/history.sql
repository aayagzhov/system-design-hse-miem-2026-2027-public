BEGIN;
-- Искусственный предзаполненный стенд: 119000 проданных мест в остальных секторах.
-- Не результаты реальных студентов/продаж. Новый сценарий покупает свободный сектор 1 события 1.
INSERT INTO booking_sector_prices(event_id,sector_id)
SELECT e.id,s.id FROM events e JOIN sectors s ON s.venue_id=e.venue_id;
INSERT INTO holds(id,event_id,seat_id,user_id,status,expires_at,created_at,sector_id,price_minor,price_sold_count)
SELECT md5('history-hold-'||s.id)::uuid,e.id,s.id,md5('history-user-'||s.id)::uuid,
'confirmed',now()-interval '1 day',now()-interval '2 days',s.sector_id,
ceil(500000*power(1.1::numeric,((s.id-1)%1000)/100)),(s.id-1)%1000
FROM seats s JOIN sectors sec ON sec.id=s.sector_id JOIN events e ON e.venue_id=sec.venue_id
WHERE s.id>1000;
INSERT INTO orders(id,event_id,user_id,status,amount,idempotency_key,created_at,updated_at)
SELECT id,event_id,user_id,'paid',price_minor::numeric/100,'history-'||id,created_at,created_at FROM holds;
INSERT INTO order_items(order_id,hold_id) SELECT id,id FROM holds;
INSERT INTO tickets(id,order_id,event_id,seat_id,code,issued_at) SELECT id,id,event_id,seat_id,'history-'||id,created_at FROM holds;
INSERT INTO notifications(id,user_id,kind,payload,status,created_at,order_id,event_id,attempts,updated_at)
SELECT id,user_id,'tickets_issued',jsonb_build_object('order_id',id),'sent',created_at,id,event_id,1,created_at FROM holds;
INSERT INTO catalog_seat_state(event_id,seat_id,sector_id,state,version) SELECT event_id,seat_id,sector_id,'sold',1 FROM holds;
INSERT INTO catalog_sector_version(event_id,sector_id,version) SELECT event_id,sector_id,1000 FROM holds GROUP BY event_id,sector_id;
ANALYZE;

COMMIT;
