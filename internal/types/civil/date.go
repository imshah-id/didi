// Package civil provides a calendar date without time or zone, which is what
// a "pregão" (trading session) date is.
package civil

import (
	"fmt"
	"strings"
	"time"
)

// Date is a calendar day. The zero value means "unset".
type Date struct {
	Year  int
	Month time.Month
	Day   int
}

// Of builds a Date.
func Of(y int, m time.Month, d int) Date { return Date{y, m, d} }

// IsZero reports whether the date is unset.
func (d Date) IsZero() bool { return d == Date{} }

// String renders ISO-8601 (YYYY-MM-DD).
func (d Date) String() string {
	return fmt.Sprintf("%04d-%02d-%02d", d.Year, int(d.Month), d.Day)
}

// Compact renders AAAAMMDD, the COTAHIST wire format.
func (d Date) Compact() string {
	return fmt.Sprintf("%04d%02d%02d", d.Year, int(d.Month), d.Day)
}

// Time returns midnight UTC of the date.
func (d Date) Time() time.Time {
	return time.Date(d.Year, d.Month, d.Day, 0, 0, 0, 0, time.UTC)
}

// Before reports whether d precedes o.
func (d Date) Before(o Date) bool { return d.String() < o.String() }

// After reports whether d follows o.
func (d Date) After(o Date) bool { return d.String() > o.String() }

// MarshalJSON encodes ISO-8601; the zero value encodes as null.
func (d Date) MarshalJSON() ([]byte, error) {
	if d.IsZero() {
		return []byte("null"), nil
	}
	return []byte(`"` + d.String() + `"`), nil
}

// UnmarshalJSON accepts "YYYY-MM-DD", "AAAAMMDD" or null.
func (d *Date) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	if s == "null" || s == "" {
		*d = Date{}
		return nil
	}
	v, err := Parse(s)
	if err != nil {
		return err
	}
	*d = v
	return nil
}

// Parse accepts "YYYY-MM-DD" or "AAAAMMDD".
func Parse(s string) (Date, error) {
	s = strings.TrimSpace(s)
	var t time.Time
	var err error
	switch len(s) {
	case 10:
		t, err = time.Parse("2006-01-02", s)
	case 8:
		t, err = time.Parse("20060102", s)
	default:
		return Date{}, fmt.Errorf("civil: %q is not a date (want YYYY-MM-DD or AAAAMMDD)", s)
	}
	if err != nil {
		return Date{}, fmt.Errorf("civil: %q: %w", s, err)
	}
	return Date{t.Year(), t.Month(), t.Day()}, nil
}

// MustParse is Parse that panics; for tests and constants.
func MustParse(s string) Date {
	d, err := Parse(s)
	if err != nil {
		panic(err)
	}
	return d
}

// Today returns the current local date.
func Today() Date {
	t := time.Now()
	return Date{t.Year(), t.Month(), t.Day()}
}

// FromTime converts the calendar part of t.
func FromTime(t time.Time) Date { return Date{t.Year(), t.Month(), t.Day()} }

// AddDays returns d shifted by n calendar days.
func (d Date) AddDays(n int) Date { return FromTime(d.Time().AddDate(0, 0, n)) }

// Weekday of the date.
func (d Date) Weekday() time.Weekday { return d.Time().Weekday() }

// IsWeekend reports Saturday or Sunday.
func (d Date) IsWeekend() bool {
	wd := d.Weekday()
	return wd == time.Saturday || wd == time.Sunday
}

// WeekdaysBetween lists the weekdays in (after, upTo], oldest first. It knows
// nothing about exchange holidays: a weekday with no file is a holiday or a
// not-yet-published day, and callers must treat its absence as normal.
func WeekdaysBetween(after, upTo Date) []Date {
	var out []Date
	for d := after.AddDays(1); !d.After(upTo); d = d.AddDays(1) {
		if !d.IsWeekend() {
			out = append(out, d)
		}
	}
	return out
}

// WeekdaysSince counts weekdays in (d, today].
func WeekdaysSince(d, today Date) int { return len(WeekdaysBetween(d, today)) }
