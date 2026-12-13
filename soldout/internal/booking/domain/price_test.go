package domain

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/nikolaysavelev/soldout/internal/booking/api"
)

func TestPriceSteps(t *testing.T) {
	p := SectorPrice{BaseMinor: 10001, StepSize: 2, GrowthBPS: 1000}
	for sold, want := range map[int64]int64{0: 10001, 1: 10001, 2: 11002, 3: 11002, 4: 12102} {
		got, err := p.Quote(sold)
		if err != nil || got != want {
			t.Errorf("sold=%d: %d %v, ожидалось %d", sold, got, err, want)
		}
	}
}

func TestInvalidPrices(t *testing.T) {
	for _, p := range []SectorPrice{{0, 1, 1000}, {100, 0, 1000}, {100, 1, -1}, {100, 1, 10001}, {MaxSeatPrice, 1, 1000}} {
		if _, err := p.Quote(1); !errors.Is(err, api.ErrValidation) {
			t.Errorf("%+v: %v", p, err)
		}
	}
	if _, err := (SectorPrice{100, 1, 1000}).Quote(-1); err == nil {
		t.Fatal("отрицательные продажи")
	}
	if _, err := (SectorPrice{100, 1, 1000}).Quote(10001); err == nil {
		t.Fatal("слишком большой ordinal")
	}
}

func TestOrderUsesFrozenMixedPrices(t *testing.T) {
	now := time.Now()
	user, event := uuid.New(), uuid.New()
	holds := holdsFor(user, event, now, 2)
	holds[0].PriceMinor, holds[1].PriceMinor = 10001, 11002
	o, err := NewOrder(holds, user, "mixed", now)
	if err != nil || o.AmountMinor != 21003 {
		t.Fatalf("%+v %v", o, err)
	}
	holds[0].PriceMinor = 0
	if _, err := NewOrder(holds, user, "unpriced", now); !errors.Is(err, api.ErrValidation) {
		t.Fatal(err)
	}
}
