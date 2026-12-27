package domain

import "fmt"

const unitPriceScale = 4

// UnitPrice is a positive execution price. Its zero value is not a valid price.
type UnitPrice struct {
	units int64
}

func ParseUnitPrice(text string) (UnitPrice, error) {
	units, err := parseFixedDecimal(text, unitPriceScale)
	if err != nil {
		return UnitPrice{}, fmt.Errorf("%w: %w", ErrInvalidUnitPrice, err)
	}
	if units == 0 {
		return UnitPrice{}, ErrInvalidUnitPrice
	}
	return UnitPrice{units: units}, nil
}

func (p UnitPrice) String() string {
	return formatFixedDecimal(p.units, unitPriceScale)
}

func (p UnitPrice) IsZero() bool {
	return p.units == 0
}
