package ewb

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// TripPlan is a truck carrying several consignments, before a consolidated
// e-way bill (FORM GST EWB-02) is generated for it.
type TripPlan struct {
	VehicleNo  string    `json:"vehicleNo"`
	TransMode  int       `json:"transMode"`
	TransDocNo string    `json:"transDocNo"`
	TransDocDt string    `json:"transDocDate"`
	FromPlace  string    `json:"fromPlace"`
	FromState  int       `json:"fromState"`
	Start      time.Time `json:"start"`
	// Hours is the owner's own estimate of how long the last drop takes.
	Hours int      `json:"hours"`
	EWBs  []string `json:"ewbs"`
}

// TripLeg is how one constituent bill stands against the trip.
type TripLeg struct {
	EWBNo      string    `json:"ewbNo"`
	DocNo      string    `json:"docNo"`
	ToName     string    `json:"toName"`
	ValidUntil time.Time `json:"validUntil,omitzero"`
	OK         bool      `json:"ok"`
	Note       string    `json:"note"`
}

// TripCheck is the verdict on a trip plan.
type TripCheck struct {
	Legs []TripLeg `json:"legs"`
	// Deadline is the earliest expiry among the bills: the truck's own
	// deadline, since one lapsed bill on board is enough to detain it.
	Deadline time.Time `json:"deadline,omitzero"`
	Arrival  time.Time `json:"arrival,omitzero"`
	Ready    bool      `json:"ready"`
	Issues   []string  `json:"issues"`
}

// CheckTrip tests a trip against the bills it carries. A constituent bill
// keeps its own validity inside a consolidated bill, so the consolidated bill
// is only as good as the earliest of them.
func CheckTrip(t TripPlan, bills map[string]*Bill, p Params) TripCheck {
	out := TripCheck{Legs: []TripLeg{}, Issues: []string{}}
	t.VehicleNo = NormaliseID(t.VehicleNo)
	if t.TransMode == 1 && t.VehicleNo == "" {
		out.Issues = append(out.Issues, "a road trip needs the vehicle number")
	}
	if _, ok := TransModes[t.TransMode]; !ok {
		out.Issues = append(out.Issues, "choose road, rail, air or ship")
	}
	if _, ok := States[t.FromState]; !ok {
		out.Issues = append(out.Issues, "give the State the truck starts from")
	}
	if strings.TrimSpace(t.FromPlace) == "" {
		out.Issues = append(out.Issues, "give the place the truck starts from")
	}
	if len(t.EWBs) < 2 {
		out.Issues = append(out.Issues, "a consolidated bill is for two or more consignments")
	}
	if t.Start.IsZero() {
		out.Issues = append(out.Issues, "give the trip's start time")
	}
	if t.Hours < 0 {
		out.Issues = append(out.Issues, "the trip cannot take negative hours")
	}
	out.Arrival = t.Start.Add(time.Duration(t.Hours) * time.Hour)

	seen := map[string]bool{}
	allOK := true
	for _, no := range t.EWBs {
		no = strings.TrimSpace(no)
		leg := TripLeg{EWBNo: no}
		b := bills[no]
		switch {
		case seen[no]:
			leg.Note = "listed twice"
		case b == nil:
			leg.Note = "not a bill on your register"
		case b.Closed != "":
			leg.DocNo, leg.ToName, leg.Note = b.DocNo, b.ToName, "already "+b.Closed
		default:
			leg.DocNo, leg.ToName = b.DocNo, b.ToName
			until, started := b.ValidUntil(p)
			if !started {
				// Generating the consolidated bill enters this vehicle as the
				// first Part B, and the clock starts at the trip start.
				until = ValidUntil(t.Start, ValidityDays(b.DistanceKm, b.ODC, p))
			}
			leg.ValidUntil = until
			switch {
			case !t.Start.IsZero() && t.Start.After(until):
				leg.Note = "expired before the truck leaves — extend it or generate a new bill"
			case !t.Start.IsZero() && out.Arrival.After(until):
				leg.OK = true
				leg.Note = fmt.Sprintf("expires %s, before the estimated last drop — plan an extension", until.Format("02 Jan 15:04"))
			default:
				leg.OK, leg.Note = true, "valid for the trip"
			}
			if out.Deadline.IsZero() || until.Before(out.Deadline) {
				out.Deadline = until
			}
		}
		seen[no] = true
		allOK = allOK && leg.OK
		out.Legs = append(out.Legs, leg)
	}
	sort.SliceStable(out.Legs, func(i, j int) bool {
		return out.Legs[i].ValidUntil.Before(out.Legs[j].ValidUntil)
	})
	out.Ready = allOK && len(out.Issues) == 0
	return out
}

// ApplyTrip records a consolidated bill as generated: every constituent bill
// gets the trip's vehicle as a Part B entry (first time, or a transhipment
// onto this truck).
func ApplyTrip(t TripPlan, bills map[string]*Bill, p Params) error {
	check := CheckTrip(t, bills, p)
	if !check.Ready {
		return errors.New("the trip is not ready: " + strings.Join(append(check.Issues, legNotes(check)...), "; "))
	}
	updated := map[string]Bill{}
	for _, no := range t.EWBs {
		b := bills[strings.TrimSpace(no)]
		reason := 2
		if len(b.PartBs) == 0 {
			reason = 4
		}
		nb, err := ApplyPartB(*b, PartB{At: t.Start, VehicleNo: t.VehicleNo, TransMode: t.TransMode,
			TransDocNo: t.TransDocNo, TransDocDt: t.TransDocDt, FromPlace: t.FromPlace,
			FromState: t.FromState, Reason: reason}, t.Start, p)
		if err != nil {
			return fmt.Errorf("%s: %w", b.EWBNo, err)
		}
		updated[b.EWBNo] = nb
	}
	for no, nb := range updated {
		*bills[no] = nb
	}
	return nil
}

func legNotes(c TripCheck) []string {
	var out []string
	for _, l := range c.Legs {
		if !l.OK {
			out = append(out, l.EWBNo+" "+l.Note)
		}
	}
	return out
}
