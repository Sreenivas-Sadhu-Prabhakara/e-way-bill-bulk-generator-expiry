package ewb

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// PartB is one entry of vehicle details on a bill. The first one starts the
// validity clock; later ones are a change of vehicle and leave it alone.
type PartB struct {
	At         time.Time `json:"at"`
	VehicleNo  string    `json:"vehicleNo"`
	TransMode  int       `json:"transMode"`
	TransDocNo string    `json:"transDocNo"`
	TransDocDt string    `json:"transDocDate"`
	FromPlace  string    `json:"fromPlace"`
	FromState  int       `json:"fromState"`
	Reason     int       `json:"reason"`
	Remarks    string    `json:"remarks"`
}

// Extension is one validity extension the owner recorded.
type Extension struct {
	At            time.Time `json:"at"`
	RemainingKm   int       `json:"remainingKm"`
	Reason        int       `json:"reason"`
	Remarks       string    `json:"remarks"`
	FromPlace     string    `json:"fromPlace"`
	FromPIN       string    `json:"fromPin"`
	FromState     int       `json:"fromState"`
	NewValidUntil time.Time `json:"newValidUntil"`
}

// Bill is a generated e-way bill the guard watches.
type Bill struct {
	EWBNo         string      `json:"ewbNo"`
	ConsignmentID string      `json:"consignmentId"`
	DocNo         string      `json:"docNo"`
	ToName        string      `json:"toName"`
	FromPIN       string      `json:"fromPin"`
	ToPIN         string      `json:"toPin"`
	DistanceKm    int         `json:"distanceKm"`
	ODC           bool        `json:"odc"`
	ValuePaise    Paise       `json:"valuePaise"`
	GeneratedAt   time.Time   `json:"generatedAt"`
	PartBs        []PartB     `json:"partBs"`
	Extensions    []Extension `json:"extensions"`
	// PortalValidUntil is the "valid upto" the portal printed, when the owner
	// typed it in. It wins over the computed figure: it is what an officer
	// on the road will read.
	PortalValidUntil *time.Time `json:"portalValidUntil,omitempty"`
	Closed           string     `json:"closed"` // "", "delivered" or "cancelled"
	ClosedAt         *time.Time `json:"closedAt,omitempty"`
}

// Part-B update reasons and extension reasons, as the NIC system codes them.
var (
	PartBReasons     = map[int]string{1: "Due to Break Down", 2: "Due to Transhipment", 3: "Others", 4: "First Time"}
	ExtensionReasons = map[int]string{1: "Natural Calamity", 2: "Law and Order Situation", 4: "Transhipment", 5: "Accident", 99: "Others"}
)

// Vehicle is the vehicle currently on the bill, or "".
func (b *Bill) Vehicle() string {
	if len(b.PartBs) == 0 {
		return ""
	}
	return b.PartBs[len(b.PartBs)-1].VehicleNo
}

// ValidUntil is when the bill stops being valid, and false while it has no
// Part B (validity has not started). The last extension wins, then the
// portal's printed figure, then the computation from the first Part B.
func (b *Bill) ValidUntil(p Params) (time.Time, bool) {
	if n := len(b.Extensions); n > 0 {
		return b.Extensions[n-1].NewValidUntil, true
	}
	if b.PortalValidUntil != nil {
		return *b.PortalValidUntil, true
	}
	if len(b.PartBs) == 0 {
		return time.Time{}, false
	}
	return ValidUntil(b.PartBs[0].At, ValidityDays(b.DistanceKm, b.ODC, p)), true
}

// Status names where a bill stands on the guard.
type Status string

const (
	StatusClosed   Status = "closed"    // delivered or cancelled
	StatusNoPartB  Status = "no-part-b" // the truck may not move yet
	StatusValid    Status = "valid"
	StatusExpiring Status = "expiring"   // inside the warning, window not yet open
	StatusExtend   Status = "extend-now" // inside the extension window
	StatusExpired  Status = "expired"    // past the window: cannot be extended
)

var statusRank = map[Status]int{StatusExpired: 0, StatusExtend: 1, StatusNoPartB: 2,
	StatusExpiring: 3, StatusValid: 4, StatusClosed: 5}

// GuardRow is one line of the expiry guard.
type GuardRow struct {
	EWBNo        string    `json:"ewbNo"`
	DocNo        string    `json:"docNo"`
	ToName       string    `json:"toName"`
	Vehicle      string    `json:"vehicle"`
	DistanceKm   int       `json:"distanceKm"`
	Status       Status    `json:"status"`
	ValidUntil   time.Time `json:"validUntil,omitzero"`
	MinutesLeft  int64     `json:"minutesLeft"`
	WindowOpens  time.Time `json:"windowOpens,omitzero"`
	WindowCloses time.Time `json:"windowCloses,omitzero"`
	LifeLimit    time.Time `json:"lifeLimit,omitzero"`
	Extensions   int       `json:"extensions"`
	Advice       string    `json:"advice"`
}

// Guard is the state of one bill at now.
func (b *Bill) Guard(now time.Time, p Params) GuardRow {
	row := GuardRow{EWBNo: b.EWBNo, DocNo: b.DocNo, ToName: b.ToName, Vehicle: b.Vehicle(),
		DistanceKm: b.DistanceKm, Extensions: len(b.Extensions), LifeLimit: LifeLimit(b.GeneratedAt, p)}
	if b.Closed != "" {
		row.Status, row.Advice = StatusClosed, "Closed: "+b.Closed+"."
		return row
	}
	until, started := b.ValidUntil(p)
	if !started {
		row.Status = StatusNoPartB
		row.Advice = "No vehicle on the bill: enter Part B before the goods move. Validity starts when you do."
		return row
	}
	row.ValidUntil = until
	row.MinutesLeft = int64(until.Sub(now) / time.Minute)
	row.WindowOpens, row.WindowCloses = ExtensionWindow(until, p)
	lifeOver := !row.LifeLimit.IsZero() && !now.Before(row.LifeLimit)
	switch {
	case now.After(row.WindowCloses) || (now.After(until) && lifeOver):
		row.Status = StatusExpired
		row.Advice = "Expired and past the extension window. Goods still on the road need a fresh e-way bill before they move again."
	case !now.Before(row.WindowOpens):
		row.Status = StatusExtend
		row.Advice = fmt.Sprintf("Extension window is open until %s. Extend now if the goods will not arrive in time.", row.WindowCloses.Format("02 Jan 15:04"))
		if lifeOver {
			row.Advice = "The bill has reached the extension life limit you set; it cannot be extended again."
		}
	case row.MinutesLeft <= int64(p.WarnHours)*60:
		row.Status = StatusExpiring
		row.Advice = fmt.Sprintf("Expires soon. The extension window opens at %s.", row.WindowOpens.Format("02 Jan 15:04"))
	default:
		row.Status = StatusValid
		row.Advice = "Valid."
	}
	return row
}

// Board is every bill's guard row, most urgent first.
func Board(bills []Bill, now time.Time, p Params) []GuardRow {
	rows := make([]GuardRow, 0, len(bills))
	for i := range bills {
		rows = append(rows, bills[i].Guard(now, p))
	}
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if statusRank[a.Status] != statusRank[b.Status] {
			return statusRank[a.Status] < statusRank[b.Status]
		}
		if a.Status == StatusExpired {
			return a.MinutesLeft > b.MinutesLeft // most recently expired first
		}
		return a.MinutesLeft < b.MinutesLeft
	})
	return rows
}

// ApplyPartB checks a vehicle update and, if it is acceptable, returns the
// bill with it added. The bill passed in is not changed.
func ApplyPartB(b Bill, u PartB, now time.Time, p Params) (Bill, error) {
	if b.Closed != "" {
		return b, fmt.Errorf("bill %s is %s", b.EWBNo, b.Closed)
	}
	if u.At.IsZero() {
		u.At = now
	}
	if u.At.Before(b.GeneratedAt) {
		return b, errors.New("a vehicle cannot be entered before the bill was generated")
	}
	if until, started := b.ValidUntil(p); started && u.At.After(until) {
		return b, fmt.Errorf("the bill expired at %s; Part B cannot be updated on an expired bill — extend it first if the window is open", until.Format("02 Jan 2006 15:04"))
	}
	if _, ok := TransModes[u.TransMode]; !ok {
		return b, errors.New("choose road, rail, air or ship")
	}
	u.VehicleNo = NormaliseID(u.VehicleNo)
	if u.TransMode == 1 && u.VehicleNo == "" {
		return b, errors.New("a road movement needs a vehicle number")
	}
	if u.TransMode != 1 && strings.TrimSpace(u.TransDocNo) == "" {
		return b, errors.New("rail, air and ship need the transport document number")
	}
	if len(b.PartBs) == 0 {
		u.Reason = 4
	} else if u.Reason == 4 || PartBReasons[u.Reason] == "" {
		return b, errors.New("give the reason for changing the vehicle: break down, transhipment or others")
	}
	if u.Reason == 3 && strings.TrimSpace(u.Remarks) == "" {
		return b, errors.New("reason Others needs remarks")
	}
	if _, ok := States[u.FromState]; !ok {
		return b, errors.New("give the State the vehicle starts from")
	}
	if strings.TrimSpace(u.FromPlace) == "" {
		return b, errors.New("give the place the vehicle starts from")
	}
	b.PartBs = append(append([]PartB{}, b.PartBs...), u)
	return b, nil
}

// PlanExtension checks an extension and returns the bill's new expiry. The
// extended validity is worked out from the remaining distance, counted from
// the moment of extension the same way a new bill's is.
func PlanExtension(b Bill, e Extension, now time.Time, p Params) (Extension, error) {
	if e.At.IsZero() {
		e.At = now
	}
	if b.Closed != "" {
		return e, fmt.Errorf("bill %s is %s", b.EWBNo, b.Closed)
	}
	until, started := b.ValidUntil(p)
	if !started {
		return e, errors.New("the bill has no Part B yet, so its validity has not started")
	}
	opens, closes := ExtensionWindow(until, p)
	if e.At.Before(opens) {
		return e, fmt.Errorf("too early: the window opens at %s", opens.Format("02 Jan 2006 15:04"))
	}
	if e.At.After(closes) {
		return e, fmt.Errorf("too late: the window closed at %s", closes.Format("02 Jan 2006 15:04"))
	}
	if e.RemainingKm < 1 {
		return e, errors.New("give the distance still to go")
	}
	if e.RemainingKm > p.MaxDistanceKm {
		return e, fmt.Errorf("%d km to go is more than the %d km the portal accepts", e.RemainingKm, p.MaxDistanceKm)
	}
	if ExtensionReasons[e.Reason] == "" {
		return e, errors.New("choose a reason for the extension")
	}
	if e.Reason == 99 && strings.TrimSpace(e.Remarks) == "" {
		return e, errors.New("reason Others needs remarks")
	}
	if !ValidPIN(e.FromPIN) {
		return e, errors.New("give the six-digit PIN where the goods are now")
	}
	if _, ok := States[e.FromState]; !ok {
		return e, errors.New("give the State where the goods are now")
	}
	e.NewValidUntil = ValidUntil(e.At, ValidityDays(e.RemainingKm, b.ODC, p))
	if limit := LifeLimit(b.GeneratedAt, p); !limit.IsZero() {
		if !e.At.Before(limit) {
			return e, fmt.Errorf("the bill reached the %d-day life limit on %s", p.MaxLifeDays, limit.Format("02 Jan 2006"))
		}
		if e.NewValidUntil.After(limit) {
			e.NewValidUntil = limit
		}
	}
	return e, nil
}
