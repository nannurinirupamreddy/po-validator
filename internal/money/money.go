// Package money parses and formats prices as integer cents, so no float rounding
// ever leaks into a price comparison.
package money

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

var ErrInvalid = errors.New("invalid amount")

// maxCents caps parsed amounts at $10 billion so sums of many lines cannot overflow int64.
const maxCents = 1_000_000_000_000

// ParseCents turns a decimal string like "12.5" or "12.50" into 1250.
// It rejects negatives, more than 2 decimal places, exponents and empty input.
func ParseCents(s string) (int64, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, fmt.Errorf("%w: empty", ErrInvalid)
	}
	whole, frac, hasDot := strings.Cut(s, ".")
	if whole == "" || !allDigits(whole) || (hasDot && (frac == "" || !allDigits(frac))) {
		return 0, fmt.Errorf("%w: %q is not a plain decimal", ErrInvalid, s)
	}
	if len(frac) > 2 {
		return 0, fmt.Errorf("%w: %q has more than 2 decimal places", ErrInvalid, s)
	}
	for len(frac) < 2 {
		frac += "0"
	}
	if len(whole) > 11 {
		return 0, fmt.Errorf("%w: %q is too large", ErrInvalid, s)
	}
	w, _ := strconv.ParseInt(whole, 10, 64)
	f, _ := strconv.ParseInt(frac, 10, 64)
	c := w*100 + f
	if c > maxCents {
		return 0, fmt.Errorf("%w: %q is too large", ErrInvalid, s)
	}
	return c, nil
}

// Format renders cents as "12.50".
func Format(c int64) string {
	sign := ""
	if c < 0 {
		sign, c = "-", -c
	}
	return fmt.Sprintf("%s%d.%02d", sign, c/100, c%100)
}

func allDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
