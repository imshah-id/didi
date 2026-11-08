// Package dec holds exact decimal representations used across Didi.
//
// COTAHIST stores every monetary value as an integer with two implied
// decimal places. We keep that representation (cents as int64) end to end and
// only format to a decimal string at the edge, so no binary floating point is
// ever involved.
package dec

import (
	"fmt"
	"strconv"
	"strings"
)

// Cents is a monetary amount with exactly two decimal places, stored as an
// integer number of hundredths. The currency is carried separately (MODREF).
type Cents int64

// String renders the amount as a plain decimal, e.g. 4130 -> "41.30".
func (c Cents) String() string {
	neg := c < 0
	if neg {
		c = -c
	}
	s := fmt.Sprintf("%d.%02d", int64(c)/100, int64(c)%100)
	if neg {
		return "-" + s
	}
	return s
}

// MarshalJSON encodes the amount as a JSON string to avoid any client-side
// float conversion.
func (c Cents) MarshalJSON() ([]byte, error) {
	return []byte(`"` + c.String() + `"`), nil
}

// UnmarshalJSON accepts both a quoted decimal string and a bare integer
// (interpreted as cents).
func (c *Cents) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	if strings.Contains(s, ".") {
		v, err := ParseDecimal(s)
		if err != nil {
			return err
		}
		*c = v
		return nil
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return err
	}
	*c = Cents(n)
	return nil
}

// ParseDecimal parses "41.30", "41.3", "41" or "-0.05" into Cents.
func ParseDecimal(s string) (Cents, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, fmt.Errorf("dec: empty decimal")
	}
	neg := false
	if s[0] == '-' {
		neg = true
		s = s[1:]
	}
	intPart, fracPart, _ := strings.Cut(s, ".")
	if intPart == "" {
		intPart = "0"
	}
	switch len(fracPart) {
	case 0:
		fracPart = "00"
	case 1:
		fracPart += "0"
	case 2:
	default:
		return 0, fmt.Errorf("dec: %q has more than two decimal places", s)
	}
	i, err := strconv.ParseInt(intPart, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("dec: %q: %w", s, err)
	}
	f, err := strconv.ParseInt(fracPart, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("dec: %q: %w", s, err)
	}
	v := Cents(i*100 + f)
	if neg {
		v = -v
	}
	return v, nil
}

// ParseImplied parses a COTAHIST numeric field whose last two digits are the
// implied fraction, e.g. "0000000004130" -> 4130 cents (41.30).
func ParseImplied(field string) (Cents, error) {
	n, err := strconv.ParseInt(field, 10, 64)
	if err != nil {
		return 0, err
	}
	return Cents(n), nil
}
