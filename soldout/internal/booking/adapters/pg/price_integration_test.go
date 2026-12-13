package pg_test

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	bookingpg "github.com/nikolaysavelev/soldout/internal/booking/adapters/pg"
	"github.com/nikolaysavelev/soldout/internal/booking/api"
	"github.com/nikolaysavelev/soldout/internal/booking/app"
	"github.com/nikolaysavelev/soldout/internal/platform/db"
	"github.com/nikolaysavelev/soldout/internal/platform/outbox"
)

func TestDynamicPriceBoundaryAndConcurrency(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	url := testDatabaseURL(t, ctx)
	if err := db.Migrate(ctx, url, slog.Default()); err != nil {
		t.Fatal(err)
	}
	pool, err := db.NewPool(ctx, url, db.PoolOptions{MaxConns: 30}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := db.Seed(ctx, pool, 3000, nil); err != nil {
		t.Fatal(err)
	}
	event := uuid.MustParse("10000000-0000-4000-8000-000000000001")
	venue := uuid.MustParse("20000000-0000-4000-8000-000000000001")
	sector := uuid.MustParse("30000000-0000-4000-8000-0000000003e9")
	if _, err := pool.Exec(ctx, `INSERT INTO booking_sector_prices(event_id,sector_id,base_minor,step_size,growth_bps) VALUES ($1,$2,10001,2,1000)`, event, sector); err != nil {
		t.Fatal(err)
	}
	svc := app.New(bookingpg.New(pool, bookingpg.WithOutbox(outbox.NewWriter(outbox.Options{DeleteAfterInsert: false}))), fakeCatalog{event, venue}, fakeQueue{}, fakePayment{}, fakeTickets{}, app.Options{HoldTTL: time.Minute}, slog.Default())
	hold := func(seat int64) api.Hold {
		t.Helper()
		h, err := svc.CreateHold(ctx, api.CreateHoldInput{EventID: event, SeatID: seat, UserID: uuid.New(), AdmissionToken: "ok"})
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	pay := func(h api.Hold) api.Order {
		t.Helper()
		o, _, err := svc.CreateOrder(ctx, api.CreateOrderInput{HoldIDs: []uuid.UUID{h.ID}, UserID: h.UserID, IdempotencyKey: uuid.NewString()})
		if err != nil || o.AmountMinor != h.PriceMinor {
			t.Fatalf("order %+v: %v", o, err)
		}
		p, err := svc.PayOrder(ctx, api.PayOrderInput{OrderID: o.ID})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	frozen := hold(1)
	first := hold(2)
	if frozen.PriceMinor != 10001 || frozen.PriceSoldCount != 0 {
		t.Fatal(frozen)
	}
	firstOrder := pay(first)
	second := hold(3)
	if second.PriceMinor != 10001 || second.PriceSoldCount != 1 {
		t.Fatal(second)
	}
	pay(second)
	after := hold(4)
	if after.PriceMinor != 11002 || after.PriceSoldCount != 2 {
		t.Fatal(after)
	}
	// Повтор оплаты не двигает границу и не добавляет outbox-событие.
	if _, err := svc.PayOrder(ctx, api.PayOrderInput{OrderID: firstOrder.ID}); err != nil {
		t.Fatal(err)
	}
	var outboxCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM outbox`).Scan(&outboxCount); err != nil || outboxCount != 2 {
		t.Fatalf("outbox %d %v", outboxCount, err)
	}
	old, err := svc.GetHold(ctx, frozen.ID)
	if err != nil || old.PriceMinor != 10001 {
		t.Fatalf("цена изменилась: %+v %v", old, err)
	}
	pay(frozen)
	// Отмена и rollback не считаются продажей.
	if err := svc.ReleaseHold(ctx, after.ID); err != nil {
		t.Fatal(err)
	}
	const workers = 20
	results := make(chan api.Hold, workers)
	errs := make(chan error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			h, err := svc.CreateHold(ctx, api.CreateHoldInput{EventID: event, SeatID: int64(10 + i), UserID: uuid.New(), AdmissionToken: "ok"})
			if err != nil {
				errs <- err
				return
			}
			results <- h
		}(i)
	}
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	for h := range results {
		if h.PriceMinor != 11002 || h.PriceSoldCount != 3 {
			t.Errorf("ordinal=3: %+v", h)
		}
	}
	// Гонка pay и hold на том же месте не должна порождать deadlock.
	contested := hold(100)
	o, _, err := svc.CreateOrder(ctx, api.CreateOrderInput{HoldIDs: []uuid.UUID{contested.ID}, UserID: contested.UserID, IdempotencyKey: uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, err := svc.PayOrder(ctx, api.PayOrderInput{OrderID: o.ID})
		if err != nil {
			t.Error(err)
		}
	}()
	for i := 0; i < 20; i++ {
		_, err := svc.CreateHold(ctx, api.CreateHoldInput{EventID: event, SeatID: 100, UserID: uuid.New(), AdmissionToken: "ok"})
		if !errors.Is(err, api.ErrSeatHeld) && !errors.Is(err, api.ErrSeatSold) {
			t.Errorf("конфликт места: %v", err)
		}
	}
	wg.Wait()
	// Проверка суммы по всем заказам (I7) и цен по одному ordinal (I8).
	var bad int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM (SELECT o.id FROM orders o JOIN order_items oi ON oi.order_id=o.id JOIN holds h ON h.id=oi.hold_id GROUP BY o.id HAVING o.amount*100<>sum(h.price_minor)) b`).Scan(&bad); err != nil || bad != 0 {
		t.Fatalf("I7 %d %v", bad, err)
	}
}

// Политика и hold должны откатываться вместе при ошибке внутри транзакции.
func TestPriceQuoteRollback(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	url := testDatabaseURL(t, ctx)
	if err := db.Migrate(ctx, url, slog.Default()); err != nil {
		t.Fatal(err)
	}
	pool, err := db.NewPool(ctx, url, db.PoolOptions{MaxConns: 2}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	store := bookingpg.New(pool)
	event, sector := uuid.New(), uuid.New()
	boom := errors.New("ожидаемый rollback")
	err = store.InTx(ctx, func(tx app.Tx) error {
		price, sold, err := tx.QuotePrice(ctx, event, sector)
		if err != nil {
			return err
		}
		if price != 500000 || sold != 0 {
			t.Errorf("%d %d", price, sold)
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatal(err)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM booking_sector_prices`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("после rollback осталась политика: %d %v", n, err)
	}
}
