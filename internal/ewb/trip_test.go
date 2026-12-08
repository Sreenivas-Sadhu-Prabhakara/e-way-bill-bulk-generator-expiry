package ewb

import (
	"encoding/json"
	"strings"
	"testing"
)

func tripBills() map[string]*Bill {
	a := liveBill() // valid to end of 6 Dec
	b := liveBill()
	b.EWBNo, b.DistanceKm = "341001234568", 450 // 3 days: end of 8 Dec
	c := liveBill()
	c.EWBNo, c.PartBs = "341001234569", nil // Part A only
	return map[string]*Bill{a.EWBNo: &a, b.EWBNo: &b, c.EWBNo: &c}
}

func trip() TripPlan {
	return TripPlan{VehicleNo: "KA51AB9999", TransMode: 1, FromPlace: "Bengaluru", FromState: 29,
		Start: ist(2026, 12, 6, 6, 0), Hours: 20, EWBs: []string{"341001234568", "341001234567", "341001234569"}}
}

func TestCheckTrip(t *testing.T) {
	p := DefaultParams()
	chk := CheckTrip(trip(), tripBills(), p)
	if !chk.Ready || len(chk.Legs) != 3 {
		t.Fatalf("%+v", chk)
	}
	// Earliest expiry is the end of 6 Dec, and arrival at 02:00 on the 7th is after it.
	if chk.Legs[0].EWBNo != "341001234567" || !strings.Contains(chk.Legs[0].Note, "plan an extension") {
		t.Errorf("first leg %+v", chk.Legs[0])
	}
	if !chk.Deadline.Equal(chk.Legs[0].ValidUntil) {
		t.Error("deadline should be the earliest expiry")
	}

	late := trip()
	late.Start = ist(2026, 12, 7, 9, 0)
	if chk = CheckTrip(late, tripBills(), p); chk.Ready {
		t.Error("an expired constituent must block the trip")
	}
	dup := trip()
	dup.EWBs = []string{"341001234567", "341001234567"}
	if CheckTrip(dup, tripBills(), p).Ready {
		t.Error("a duplicate must block")
	}
	one := trip()
	one.EWBs = one.EWBs[:1]
	if CheckTrip(one, tripBills(), p).Ready {
		t.Error("one bill is not a consolidation")
	}
	unknown := trip()
	unknown.EWBs = append(unknown.EWBs, "999999999999")
	if CheckTrip(unknown, tripBills(), p).Ready {
		t.Error("an unknown bill must block")
	}
}

func TestApplyTripUpdatesEveryBill(t *testing.T) {
	p := DefaultParams()
	bills := tripBills()
	if err := ApplyTrip(trip(), bills, p); err != nil {
		t.Fatal(err)
	}
	for no, b := range bills {
		if b.Vehicle() != "KA51AB9999" {
			t.Errorf("%s vehicle %s", no, b.Vehicle())
		}
	}
	if bills["341001234569"].PartBs[0].Reason != 4 || bills["341001234567"].PartBs[1].Reason != 2 {
		t.Error("first time for the Part-A bill, transhipment for the others")
	}
	late := trip()
	late.Start = ist(2026, 12, 7, 9, 0)
	fresh := tripBills()
	if err := ApplyTrip(late, fresh, p); err == nil || fresh["341001234568"].Vehicle() != "KA51AB4321" {
		t.Error("a refused trip must change nothing")
	}
}

func TestPayloads(t *testing.T) {
	c := sample()
	r := BuildGenRequest(c, 984)
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	s := string(raw)
	for _, want := range []string{`"docDate":"07/12/2026"`, `"fromPincode":560058`, `"igstValue":8725.03`,
		`"totalValue":57500.50`, `"totInvValue":66725.53`, `"transDistance":"984"`, `"vehicleNo":"KA51AB4321"`,
		`"vehicleType":"R"`, `"transMode":"1"`, `"igstRate":18`, `"cgstRate":0`, `"hsnCode":630260`, `"taxableAmount":12500.50`} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %s in %s", want, s)
		}
	}
	// Intra-State halves the rate.
	c.To = Party{GSTIN: buyerKA, Name: "Mysuru Agencies", Place: "Mysuru", PIN: "570001", State: 29}
	r = BuildGenRequest(c, 150)
	if r.ItemList[1].CgstRate != "2.5" || r.ItemList[1].SgstRate != "2.5" || r.ItemList[1].IgstRate != "0" {
		t.Errorf("%+v", r.ItemList[1])
	}
	// Part A only leaves the vehicle fields empty.
	c.VehicleNo = ""
	if r = BuildGenRequest(c, 150); r.VehicleType != "" || r.VehicleNo != "" {
		t.Error("no vehicle type without a vehicle")
	}

	b := liveBill()
	u := BuildVehicleUpdate(b.EWBNo, PartB{VehicleNo: "ka02cd1111", TransMode: 1, FromPlace: "Tumakuru", FromState: 29, Reason: 1})
	raw, _ = json.Marshal(u)
	if !strings.Contains(string(raw), `"ewbNo":341001234567`) || !strings.Contains(string(raw), `"reasonCode":"1"`) || u.VehicleNo != "KA02CD1111" {
		t.Errorf("%s", raw)
	}
	x := BuildExtend(b, Extension{RemainingKm: 120, Reason: 5, FromPIN: "577501", FromPlace: "Chitradurga", FromState: 29})
	if x.VehicleNo != "KA51AB4321" || x.RemainingDistance != 120 || x.ConsignmentStatus != "M" {
		t.Errorf("%+v", x)
	}
	cw := BuildConsolidated(trip())
	raw, _ = json.Marshal(cw)
	if !strings.Contains(string(raw), `"tripSheetEwbBills":[{"ewbNo":341001234568}`) {
		t.Errorf("%s", raw)
	}
}
