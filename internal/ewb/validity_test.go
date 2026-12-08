package ewb

import (
	"testing"
	"time"
)

func ist(y int, m time.Month, d, h, min int) time.Time { return time.Date(y, m, d, h, min, 0, 0, IST) }

func TestValidityDays(t *testing.T) {
	p := DefaultParams()
	for km, want := range map[int]int{0: 1, 1: 1, 200: 1, 201: 2, 400: 2, 401: 3, 650: 4, 4000: 20} {
		if got := ValidityDays(km, false, p); got != want {
			t.Errorf("%d km: %d days, want %d", km, got, want)
		}
	}
	for km, want := range map[int]int{20: 1, 21: 2, 100: 5} {
		if got := ValidityDays(km, true, p); got != want {
			t.Errorf("ODC %d km: %d days, want %d", km, got, want)
		}
	}
	p.KmPerDay = 100 // the rule before 2021, to show the parameter is live
	if ValidityDays(201, false, p) != 3 {
		t.Error("parameter not used")
	}
}

func TestValidUntilRunsToMidnightOfFollowingDay(t *testing.T) {
	want := time.Date(2026, 12, 6, 23, 59, 59, 0, IST)
	if got := ValidUntil(ist(2026, 12, 5, 10, 0), 1); !got.Equal(want) {
		t.Errorf("got %s", got)
	}
	// Generated five minutes before midnight: still runs to the end of the next day.
	if got := ValidUntil(ist(2026, 12, 5, 23, 55), 1); !got.Equal(want) {
		t.Errorf("late night: got %s", got)
	}
	// A UTC timestamp that is already the 6th in India counts from the 6th.
	utc := time.Date(2026, 12, 5, 19, 0, 0, 0, time.UTC) // 00:30 IST on the 6th
	if got := ValidUntil(utc, 1); !got.Equal(want.AddDate(0, 0, 1)) {
		t.Errorf("zone: got %s", got)
	}
	// Month end rolls over.
	if got := ValidUntil(ist(2026, 12, 30, 9, 0), 4); !got.Equal(time.Date(2027, 1, 3, 23, 59, 59, 0, IST)) {
		t.Errorf("rollover: got %s", got)
	}
}

func TestExtensionWindowAndLifeLimit(t *testing.T) {
	p := DefaultParams()
	until := time.Date(2026, 12, 6, 23, 59, 59, 0, IST)
	o, c := ExtensionWindow(until, p)
	if !o.Equal(time.Date(2026, 12, 6, 15, 59, 59, 0, IST)) || !c.Equal(time.Date(2026, 12, 7, 7, 59, 59, 0, IST)) {
		t.Errorf("window %s – %s", o, c)
	}
	if got := LifeLimit(ist(2026, 1, 1, 9, 0), p); !got.Equal(time.Date(2026, 12, 27, 23, 59, 59, 0, IST)) {
		t.Errorf("life %s", got)
	}
	p.MaxLifeDays = 0
	if !LifeLimit(ist(2026, 1, 1, 9, 0), p).IsZero() {
		t.Error("no limit should be zero")
	}
}

func TestParamsValidate(t *testing.T) {
	if err := DefaultParams().Validate(); err != nil {
		t.Fatal(err)
	}
	p := DefaultParams()
	p.KmPerDay = 0
	if p.Validate() == nil {
		t.Error("zero km a day must fail")
	}
	p = DefaultParams()
	p.ExtendAfterHours = -1
	if p.Validate() == nil {
		t.Error("negative window must fail")
	}
}

func TestDistanceBook(t *testing.T) {
	p := DefaultParams()
	b := DistanceBook{}
	if err := b.Set("560058", "400001", 984, p); err != nil {
		t.Fatal(err)
	}
	if km, ok := b.Lookup("400001", "560058"); !ok || km != 984 {
		t.Error("lookup should be symmetric")
	}
	if b.Set("560001", "560001", 150, p) == nil {
		t.Error("same PIN over 100 km must be refused")
	}
	if b.Set("56001", "400001", 10, p) == nil || b.Set("560001", "400001", 5000, p) == nil {
		t.Error("bad PIN or distance must be refused")
	}
	if l := b.Lanes(); len(l) != 1 || l[0].From != "400001" {
		t.Errorf("lanes %v", l)
	}

	// Blank distance is filled from the book.
	km, src, issues := ResolveDistance("400001", "560058", 0, b, p)
	if km != 984 || src != "book" || len(issues) != 0 {
		t.Errorf("auto-fill: %d %s %v", km, src, issues)
	}
	// Up to 10% above the book is accepted: 984 + 98 = 1082.
	if _, _, issues = ResolveDistance("560058", "400001", 1082, b, p); len(issues) != 0 {
		t.Errorf("within tolerance: %v", issues)
	}
	if _, _, issues = ResolveDistance("560058", "400001", 1083, b, p); len(issues) != 1 {
		t.Errorf("above tolerance should be an error: %v", issues)
	}
	// Nothing known: an error, never a guess.
	if km, _, issues = ResolveDistance("560058", "110001", 0, b, p); km != 0 || len(issues) != 1 {
		t.Errorf("unknown lane: %d %v", km, issues)
	}
	if _, _, issues = ResolveDistance("560058", "560058", 120, b, p); len(issues) != 1 {
		t.Errorf("same PIN over cap: %v", issues)
	}
}
