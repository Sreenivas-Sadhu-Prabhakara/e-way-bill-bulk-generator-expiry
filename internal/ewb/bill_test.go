package ewb

import (
	"testing"
	"time"
)

// liveBill is generated at 10:00 on 5 Dec for 150 km with the vehicle on it,
// so it is valid to the end of 6 Dec.
func liveBill() Bill {
	gen := ist(2026, 12, 5, 10, 0)
	return Bill{EWBNo: "341001234567", DocNo: "INV 42", DistanceKm: 150, GeneratedAt: gen,
		PartBs: []PartB{{At: gen, VehicleNo: "KA51AB4321", TransMode: 1, FromPlace: "Bengaluru", FromState: 29, Reason: 4}}}
}

func TestGuardStatuses(t *testing.T) {
	p := DefaultParams()
	b := liveBill()
	cases := []struct {
		at   time.Time
		want Status
	}{
		{ist(2026, 12, 5, 12, 0), StatusValid},
		{ist(2026, 12, 6, 12, 0), StatusExpiring}, // 12h left, window opens at 15:59:59
		{ist(2026, 12, 6, 16, 0), StatusExtend},
		{ist(2026, 12, 7, 7, 59), StatusExtend}, // after expiry, inside the 8 hours
		{ist(2026, 12, 7, 8, 0), StatusExpired},
	}
	for _, c := range cases {
		if got := b.Guard(c.at, p); got.Status != c.want {
			t.Errorf("at %s: %s, want %s (%s)", c.at.Format("02 15:04"), got.Status, c.want, got.Advice)
		}
	}
	if row := b.Guard(ist(2026, 12, 6, 23, 0), p); row.MinutesLeft != 59 {
		t.Errorf("minutes left %d", row.MinutesLeft)
	}

	noB := liveBill()
	noB.PartBs = nil
	if got := noB.Guard(ist(2026, 12, 5, 12, 0), p); got.Status != StatusNoPartB || !got.ValidUntil.IsZero() {
		t.Errorf("Part A only: %+v", got)
	}
	b.Closed = "delivered"
	if b.Guard(ist(2026, 12, 9, 0, 0), p).Status != StatusClosed {
		t.Error("closed bill")
	}
}

func TestPortalValidUntilWins(t *testing.T) {
	b := liveBill()
	printed := ist(2026, 12, 7, 23, 59)
	b.PortalValidUntil = &printed
	if until, _ := b.ValidUntil(DefaultParams()); !until.Equal(printed) {
		t.Errorf("got %s", until)
	}
}

func TestBoardOrder(t *testing.T) {
	p := DefaultParams()
	now := ist(2026, 12, 6, 17, 0)
	expired := liveBill()
	expired.EWBNo, expired.GeneratedAt = "100000000001", ist(2026, 12, 1, 9, 0)
	expired.PartBs[0].At = expired.GeneratedAt
	extend := liveBill()
	extend.EWBNo = "100000000002"
	valid := liveBill()
	valid.EWBNo, valid.DistanceKm = "100000000003", 900
	noB := liveBill()
	noB.EWBNo, noB.PartBs = "100000000004", nil
	rows := Board([]Bill{valid, noB, extend, expired}, now, p)
	want := []string{"100000000001", "100000000002", "100000000004", "100000000003"}
	for i, r := range rows {
		if r.EWBNo != want[i] {
			t.Fatalf("order %d: %s (%s), want %s", i, r.EWBNo, r.Status, want[i])
		}
	}
}

func TestApplyPartB(t *testing.T) {
	p := DefaultParams()
	now := ist(2026, 12, 5, 11, 0)

	// First Part B on a Part-A-only bill starts the clock then, whatever reason was given.
	b := liveBill()
	b.PartBs = nil
	nb, err := ApplyPartB(b, PartB{VehicleNo: "ka 01 x 9", TransMode: 1, FromPlace: "Hosur Road", FromState: 29, Reason: 1}, ist(2026, 12, 6, 2, 0), p)
	if err != nil || nb.PartBs[0].Reason != 4 || nb.Vehicle() != "KA01X9" {
		t.Fatalf("%v %+v", err, nb.PartBs)
	}
	if until, _ := nb.ValidUntil(p); !until.Equal(time.Date(2026, 12, 7, 23, 59, 59, 0, IST)) {
		t.Errorf("validity from first Part B: %s", until)
	}
	if len(b.PartBs) != 0 {
		t.Error("input bill must not change")
	}

	// A change of vehicle keeps the original validity.
	b = liveBill()
	nb, err = ApplyPartB(b, PartB{VehicleNo: "KA02CD1111", TransMode: 1, FromPlace: "Tumakuru", FromState: 29, Reason: 1}, now, p)
	if err != nil || len(nb.PartBs) != 2 {
		t.Fatal(err)
	}
	if u1, _ := b.ValidUntil(p); func() bool { u2, _ := nb.ValidUntil(p); return !u1.Equal(u2) }() {
		t.Error("changing vehicle must not move validity")
	}

	bad := []PartB{
		{VehicleNo: "KA02CD1111", TransMode: 1, FromPlace: "X", FromState: 29, Reason: 4},                             // first-time reason again
		{VehicleNo: "KA02CD1111", TransMode: 1, FromPlace: "X", FromState: 29, Reason: 3},                             // others without remarks
		{VehicleNo: "", TransMode: 1, FromPlace: "X", FromState: 29, Reason: 1},                                       // no vehicle
		{TransMode: 2, FromPlace: "X", FromState: 29, Reason: 2},                                                      // rail without RR
		{VehicleNo: "KA02CD1111", TransMode: 1, FromPlace: "X", FromState: 0, Reason: 1},                              // no state
		{VehicleNo: "KA02CD1111", TransMode: 1, FromPlace: "X", FromState: 29, Reason: 1, At: ist(2026, 12, 7, 1, 0)}, // after expiry
	}
	for i, u := range bad {
		if _, err := ApplyPartB(liveBill(), u, now, p); err == nil {
			t.Errorf("case %d should be refused", i)
		}
	}
}

func TestPlanExtension(t *testing.T) {
	p := DefaultParams()
	b := liveBill()
	e := Extension{RemainingKm: 260, Reason: 5, FromPlace: "Chitradurga", FromPIN: "577501", FromState: 29}

	if _, err := PlanExtension(b, e, ist(2026, 12, 6, 12, 0), p); err == nil {
		t.Error("before the window opens must be refused")
	}
	if _, err := PlanExtension(b, e, ist(2026, 12, 7, 9, 0), p); err == nil {
		t.Error("after the window closes must be refused")
	}
	// At 02:00 on the 7th, after expiry but inside eight hours: 260 km is two
	// days, counted from the 7th, so valid to the end of the 9th. (A diverted
	// truck can have further to go than the original distance.)
	got, err := PlanExtension(b, e, ist(2026, 12, 7, 2, 0), p)
	if err != nil || !got.NewValidUntil.Equal(time.Date(2026, 12, 9, 23, 59, 59, 0, IST)) {
		t.Fatalf("%v %s", err, got.NewValidUntil)
	}
	b.Extensions = append(b.Extensions, got)
	if until, _ := b.ValidUntil(p); !until.Equal(got.NewValidUntil) {
		t.Error("the extension should become the validity")
	}

	for i, bad := range []Extension{
		{RemainingKm: 0, Reason: 5, FromPIN: "577501", FromState: 29},
		{RemainingKm: 4500, Reason: 5, FromPIN: "577501", FromState: 29},
		{RemainingKm: 50, Reason: 3, FromPIN: "577501", FromState: 29},
		{RemainingKm: 50, Reason: 99, FromPIN: "577501", FromState: 29},
		{RemainingKm: 50, Reason: 5, FromPIN: "5775", FromState: 29},
	} {
		if _, err := PlanExtension(liveBill(), bad, ist(2026, 12, 6, 20, 0), p); err == nil {
			t.Errorf("bad extension %d accepted", i)
		}
	}

	// Life limit caps the new expiry and then refuses.
	p.MaxLifeDays = 2
	got, err = PlanExtension(liveBill(), Extension{RemainingKm: 150, Reason: 5, FromPIN: "577501", FromState: 29}, ist(2026, 12, 6, 20, 0), p)
	if err != nil || !got.NewValidUntil.Equal(time.Date(2026, 12, 7, 23, 59, 59, 0, IST)) {
		t.Fatalf("capped: %v %s", err, got.NewValidUntil)
	}
	p.MaxLifeDays = 1
	if _, err := PlanExtension(liveBill(), Extension{RemainingKm: 150, Reason: 5, FromPIN: "577501", FromState: 29}, ist(2026, 12, 7, 1, 0), p); err == nil {
		t.Error("past the life limit must be refused")
	}
}
