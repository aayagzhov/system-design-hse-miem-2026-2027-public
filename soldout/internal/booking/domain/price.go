package domain

import (
	"fmt"
	"math/big"

	"github.com/nikolaysavelev/soldout/internal/booking/api"
)

// MaxSeatPrice оставляет место для четырёх позиций в numeric(12,2) заказа.
const MaxSeatPrice int64 = 249999999999

// SectorPrice — политика booking. Изменять её можно только до начала продаж.
type SectorPrice struct {
	BaseMinor int64
	StepSize  int64
	GrowthBPS int64
}

// Quote: base*(1+growth/10000)^floor(sold/step), округление вверх один раз.
// Целочисленная арифметика не накапливает ошибки float64 и округлений по ступеням.
func (p SectorPrice) Quote(sold int64) (int64, error) {
	if p.BaseMinor <= 0 || p.BaseMinor > MaxSeatPrice || p.StepSize <= 0 || p.GrowthBPS < 0 || p.GrowthBPS > 10000 || sold < 0 {
		return 0, fmt.Errorf("%w: неверная политика цены", api.ErrValidation)
	}
	tier := sold / p.StepSize
	// Ограничиваем сложность big.Int для повреждённых счётчиков/параметров.
	if tier > 10000 {
		return 0, fmt.Errorf("%w: слишком много ступеней цены", api.ErrValidation)
	}
	exp := big.NewInt(tier)
	numerator := new(big.Int).Exp(big.NewInt(10000+p.GrowthBPS), exp, nil)
	numerator.Mul(numerator, big.NewInt(p.BaseMinor))
	denominator := new(big.Int).Exp(big.NewInt(10000), exp, nil)
	rounded := new(big.Int).Sub(denominator, big.NewInt(1))
	rounded.Add(rounded, numerator).Quo(rounded, denominator)
	if !rounded.IsInt64() || rounded.Int64() > MaxSeatPrice {
		return 0, fmt.Errorf("%w: цена превысила допустимую сумму заказа", api.ErrValidation)
	}
	return rounded.Int64(), nil
}
