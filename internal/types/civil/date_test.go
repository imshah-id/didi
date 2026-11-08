package civil

import (
	"testing"
	"time"
)

func TestWeekdaysBetween(t *testing.T) {
	// 2026-11-06 is a Friday; 2026-11-08 a Sunday; 2026-11-10 a Tuesday.
	fri := Of(2026, 11, 6)
	if fri.Weekday() != time.Friday {
		t.Fatalf("calendar assumption broken: %s is %s", fri, fri.Weekday())
	}
	if got := WeekdaysBetween(fri, Of(2026, 11, 8)); len(got) != 0 {
		t.Errorf("Fri→Sun: %v", got)
	}
	got := WeekdaysBetween(fri, Of(2026, 11, 10))
	if len(got) != 2 || got[0] != Of(2026, 11, 9) || got[1] != Of(2026, 11, 10) {
		t.Errorf("Fri→Tue: %v", got)
	}
	if WeekdaysSince(fri, fri) != 0 || WeekdaysSince(fri, Of(2026, 11, 13)) != 5 {
		t.Errorf("WeekdaysSince: %d %d", WeekdaysSince(fri, fri), WeekdaysSince(fri, Of(2026, 11, 13)))
	}
	if WeekdaysBetween(Of(2026, 11, 10), fri) != nil {
		t.Error("inverted range should be empty")
	}
}

func TestParseFormats(t *testing.T) {
	a, err := Parse("2026-03-02")
	if err != nil || a != Of(2026, 3, 2) {
		t.Fatal(a, err)
	}
	b, err := Parse("20260302")
	if err != nil || b != a {
		t.Fatal(b, err)
	}
	if _, err := Parse("02/03/2026"); err == nil {
		t.Error("accepted unsupported format")
	}
	if a.Compact() != "20260302" || a.String() != "2026-03-02" {
		t.Error(a.Compact(), a.String())
	}
}
