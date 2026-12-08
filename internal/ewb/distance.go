package ewb

import (
	"fmt"
	"sort"
	"strings"
)

// DistanceBook is the owner's own table of PIN-to-PIN road distances, keyed
// by the two PIN codes in ascending order so that A→B and B→A are one entry.
// It fills up from the figures the portal accepted on earlier bills, so a
// regular lane is typed once and auto-filled after that. The tool has no map
// and makes no network call, so it never estimates a distance it was not
// given.
type DistanceBook map[string]int

// PairKey is the book key for two PIN codes.
func PairKey(a, b string) string {
	a, b = strings.TrimSpace(a), strings.TrimSpace(b)
	if b < a {
		a, b = b, a
	}
	return a + "-" + b
}

// Lookup returns the recorded distance between two PIN codes.
func (d DistanceBook) Lookup(a, b string) (int, bool) {
	km, ok := d[PairKey(a, b)]
	return km, ok
}

// Set records a distance, refusing anything the portal would also refuse.
func (d DistanceBook) Set(a, b string, km int, p Params) error {
	if !ValidPIN(a) || !ValidPIN(b) {
		return fmt.Errorf("%q and %q must both be six-digit PIN codes", a, b)
	}
	if km < 1 || km > p.MaxDistanceKm {
		return fmt.Errorf("%d km is outside 1 to %d km", km, p.MaxDistanceKm)
	}
	if strings.TrimSpace(a) == strings.TrimSpace(b) && km > p.SamePINMaxKm {
		return fmt.Errorf("%d km for the same PIN is more than the %d km the portal allows", km, p.SamePINMaxKm)
	}
	d[PairKey(a, b)] = km
	return nil
}

// Lane is one entry of the book, for listing and export.
type Lane struct {
	From string `json:"from"`
	To   string `json:"to"`
	Km   int    `json:"km"`
}

// Lanes lists the book in PIN order.
func (d DistanceBook) Lanes() []Lane {
	out := make([]Lane, 0, len(d))
	for k, km := range d {
		a, b, _ := strings.Cut(k, "-")
		out = append(out, Lane{From: a, To: b, Km: km})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].From != out[j].From {
			return out[i].From < out[j].From
		}
		return out[i].To < out[j].To
	})
	return out
}

// ResolveDistance decides the distance a consignment goes out with. An
// entered figure is checked against the book; a blank one is filled from it.
// source is "entered", "book" or "" when nothing is known.
func ResolveDistance(fromPIN, toPIN string, entered int, book DistanceBook, p Params) (km int, source string, issues []Issue) {
	same := strings.TrimSpace(fromPIN) == strings.TrimSpace(toPIN)
	known, inBook := book.Lookup(fromPIN, toPIN)
	switch {
	case entered > 0:
		km, source = entered, "entered"
		if inBook {
			limit := known + known*p.DistanceTolerancePct/100
			if entered > limit {
				issues = append(issues, Issue{Error, "distance", fmt.Sprintf(
					"%d km is more than %d%% above the %d km recorded for this lane (limit %d km)",
					entered, p.DistanceTolerancePct, known, limit)})
			}
		}
	case inBook:
		km, source = known, "book"
	default:
		issues = append(issues, Issue{Error, "distance",
			"no distance entered and this PIN pair is not in your distance book — type the figure the portal shows"})
		return 0, "", issues
	}
	if same && km > p.SamePINMaxKm {
		issues = append(issues, Issue{Error, "distance", fmt.Sprintf(
			"source and destination PIN are the same; the portal allows at most %d km", p.SamePINMaxKm)})
	}
	if km > p.MaxDistanceKm {
		issues = append(issues, Issue{Error, "distance", fmt.Sprintf("%d km is more than the %d km the portal accepts", km, p.MaxDistanceKm)})
	}
	return km, source, issues
}
