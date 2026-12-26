package domain

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

const (
	fixedPrecision      = 18
	maxFixedCoefficient = 999_999_999_999_999_999
)

var decimalNumber = regexp.MustCompile(`^(-?)(0|[1-9][0-9]*)(\.([0-9]+))?([eE]([+-]?[0-9]+))?$`)

func parseFixedDecimal(text string, scale int) (int64, error) {
	parts := decimalNumber.FindStringSubmatch(text)
	if parts == nil {
		return 0, fmt.Errorf("expected a decimal number")
	}

	fraction := parts[4]
	digits := strings.TrimLeft(parts[2]+fraction, "0")
	if digits == "" {
		return 0, nil
	}
	if parts[1] == "-" {
		return 0, fmt.Errorf("must not be negative")
	}

	var exponent int64
	if parts[6] != "" {
		var err error
		exponent, err = strconv.ParseInt(parts[6], 10, 32)
		if err != nil {
			return 0, fmt.Errorf("decimal exponent out of range")
		}
	}

	// Shift the significant digits into storage units without rounding.
	significant := strings.TrimRight(digits, "0")
	shift := exponent + int64(scale) - int64(len(fraction)) + int64(len(digits)-len(significant))
	if shift < 0 {
		return 0, fmt.Errorf("exceeds %d decimal places", scale)
	}
	if int64(len(significant))+shift > fixedPrecision {
		return 0, fmt.Errorf("exceeds numeric(%d,%d) range", fixedPrecision, scale)
	}
	units, err := strconv.ParseInt(significant+strings.Repeat("0", int(shift)), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("parsing fixed-point coefficient: %w", err)
	}
	return units, nil
}

func formatFixedDecimal(units int64, scale int) string {
	digits := strconv.FormatInt(units, 10)
	if len(digits) <= scale {
		digits = strings.Repeat("0", scale+1-len(digits)) + digits
	}
	whole, fraction := digits[:len(digits)-scale], digits[len(digits)-scale:]
	if fraction = strings.TrimRight(fraction, "0"); fraction == "" {
		return whole
	}
	return whole + "." + fraction
}
