package domain_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/gorkagg10/equity-calculator-api/internal/domain"
)

func TestParseUnitPrice(t *testing.T) {
	tests := []struct {
		name, input, want string
	}{
		{"minimum increment", "0.0001", "0.0001"},
		{"maximum", "99999999999999.9999", "99999999999999.9999"},
		{"canonical formatting", "150.25000", "150.25"},
		{"scientific notation", "25e-4", "0.0025"},
		{"zero", "0", ""},
		{"negative", "-0.01", ""},
		{"precision exceeded", "1.00001", ""},
		{"range exceeded", "100000000000000", ""},
		{"not numeric", "EUR", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := domain.ParseUnitPrice(tt.input)
			if tt.want == "" {
				require.ErrorIs(t, err, domain.ErrInvalidUnitPrice)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.want, got.String())
		})
	}
}
