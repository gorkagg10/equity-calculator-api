package domain_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/gorkagg10/equity-calculator-api/internal/domain"
)

func TestParseQuantity(t *testing.T) {
	tests := []struct {
		name, input, want string
	}{
		{"empty position", "0", "0"},
		{"minimum increment", "0.00000001", "0.00000001"},
		{"maximum", "9999999999.99999999", "9999999999.99999999"},
		{"trailing zeros", "4.000000000", "4"},
		{"negative exponent", "1e-8", "0.00000001"},
		{"positive exponent", "1.25E+2", "125"},
		{"negative", "-1", ""},
		{"precision exceeded", "0.000000011", ""},
		{"range exceeded", "10000000000", ""},
		{"huge exponent", "1e99999999999999999999", ""},
		{"null", "null", ""},
		{"leading zero", "01", ""},
		{"nonfinite", "NaN", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := domain.ParseQuantity(tt.input)
			if tt.want == "" {
				require.ErrorIs(t, err, domain.ErrInvalidQuantity)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.want, got.String())
		})
	}
}

func TestQuantityArithmetic(t *testing.T) {
	tests := []struct {
		name, left, right, want string
		subtract                bool
		wantErr                 error
	}{
		{name: "exact addition", left: "0.1", right: "0.2", want: "0.3"},
		{name: "addition reaches maximum", left: "9999999999.99999998", right: "0.00000001", want: "9999999999.99999999"},
		{name: "addition overflows", left: "9999999999.99999999", right: "0.00000001", wantErr: domain.ErrPositionQuantityOverflow},
		{name: "exact subtraction", left: "0.3", right: "0.2", want: "0.1", subtract: true},
		{name: "liquidation", left: "0.3", right: "0.3", want: "0", subtract: true},
		{name: "negative balance rejected", left: "0.3", right: "0.30000001", subtract: true, wantErr: domain.ErrInsufficientPosition},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			left := mustQuantity(t, tt.left)
			right := mustQuantity(t, tt.right)
			op := left.Add
			if tt.subtract {
				op = left.Subtract
			}
			got, err := op(right)
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.want, got.String())
		})
	}
}

func mustQuantity(t *testing.T, text string) domain.Quantity {
	t.Helper()
	quantity, err := domain.ParseQuantity(text)
	require.NoError(t, err)
	return quantity
}
