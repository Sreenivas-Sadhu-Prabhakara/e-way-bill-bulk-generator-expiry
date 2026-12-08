package ewb

import "time"

// ValidityDays is how many days an e-way bill is valid for a distance, under
// Rule 138(10): one day for the first KmPerDay km and one more for every
// further KmPerDay km or part of it — which is simply the distance divided by
// KmPerDay, rounded up, and never less than one.
func ValidityDays(km int, odc bool, p Params) int {
	per := p.KmPerDay
	if odc {
		per = p.ODCKmPerDay
	}
	if per < 1 {
		per = 1
	}
	if km < 1 {
		return 1
	}
	return (km + per - 1) / per
}

// ValidUntil is the last instant a bill whose validity started at start is
// valid, for a given number of days. The explanation to Rule 138(10) counts
// a day as the period expiring at midnight of the day after the date of
// generation, so a one-day bill made at 10:00 on the 5th is good until the
// end of the 6th, and each further day adds a midnight.
func ValidUntil(start time.Time, days int) time.Time {
	s := start.In(IST)
	y, m, d := s.Date()
	return time.Date(y, m, d+days, 23, 59, 59, 0, IST)
}

// EndOfDay is 23:59:59 IST on the date of t.
func EndOfDay(t time.Time) time.Time { return ValidUntil(t, 0) }

// ExtensionWindow is the span in which the portal accepts an extension of a
// bill that expires at until.
func ExtensionWindow(until time.Time, p Params) (opens, closes time.Time) {
	return until.Add(-time.Duration(p.ExtendBeforeHours) * time.Hour),
		until.Add(time.Duration(p.ExtendAfterHours) * time.Hour)
}

// LifeLimit is the last instant a bill generated at generated can be kept
// alive by extensions, or the zero time when there is no limit.
func LifeLimit(generated time.Time, p Params) time.Time {
	if p.MaxLifeDays == 0 {
		return time.Time{}
	}
	return ValidUntil(generated, p.MaxLifeDays)
}
