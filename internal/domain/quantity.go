package domain

import "fmt"

const quantityScale = 8

// Quantity is a nonnegative amount of asset units. Its zero value represents
// an empty holding; an execution must have a positive quantity.
type Quantity struct {
	units int64
}

func ParseQuantity(text string) (Quantity, error) {
	units, err := parseFixedDecimal(text, quantityScale)
	if err != nil {
		return Quantity{}, fmt.Errorf("%w: %w", ErrInvalidQuantity, err)
	}
	return Quantity{units: units}, nil
}

func (q Quantity) String() string {
	return formatFixedDecimal(q.units, quantityScale)
}

func (q Quantity) IsZero() bool {
	return q.units == 0
}

func (q Quantity) Add(other Quantity) (Quantity, error) {
	if q.units > maxFixedCoefficient-other.units {
		return Quantity{}, ErrPositionQuantityOverflow
	}
	return Quantity{units: q.units + other.units}, nil
}

func (q Quantity) Subtract(other Quantity) (Quantity, error) {
	if q.units < other.units {
		return Quantity{}, ErrInsufficientPosition
	}
	return Quantity{units: q.units - other.units}, nil
}
