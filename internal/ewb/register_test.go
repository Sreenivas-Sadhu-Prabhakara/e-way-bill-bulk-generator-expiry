package ewb

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestRegisterFlow(t *testing.T) {
	now := ist(2026, 12, 8, 9, 0)
	r := New()
	r.Settings.OwnGSTIN = ownKA
	c, err := r.PutConsignment(sample())
	if err != nil {
		t.Fatal(err)
	}
	if c.ID != "INV/INV/26-27/0042/"+ownKA {
		t.Fatalf("id %s", c.ID)
	}
	// No distance anywhere yet: not ready, so the batch is empty.
	if b, _ := r.BuildBatch(nil, now); b.Count != 0 {
		t.Fatal("unready consignment in the batch")
	}
	if _, err := r.BuildBatch([]string{c.ID}, now); err == nil {
		t.Fatal("naming an unready consignment must fail")
	}
	c.DistanceKm = 990
	if c, err = r.PutConsignment(c); err != nil {
		t.Fatal(err)
	}
	b, err := r.BuildBatch(nil, now)
	if err != nil || b.Count != 1 || b.UserGstin != ownKA || b.BillLists[0].TransDistance != "990" {
		t.Fatalf("%v %+v", err, b)
	}

	if _, err := r.RecordBill(Generated{ConsignmentID: c.ID, EWBNo: "12345", GeneratedAt: now}, now); err == nil {
		t.Fatal("short EWB number must be refused")
	}
	bill, err := r.RecordBill(Generated{ConsignmentID: c.ID, EWBNo: "341001234567", GeneratedAt: now}, now)
	if err != nil {
		t.Fatal(err)
	}
	if bill.DistanceKm != 990 || bill.Vehicle() != "KA51AB4321" || bill.ValuePaise != 6087553 {
		t.Fatalf("%+v", bill)
	}
	// The lane is learnt for next time.
	if km, ok := r.Distances.Lookup("400002", "560058"); !ok || km != 990 {
		t.Error("distance not learnt")
	}
	if _, err := r.RecordBill(Generated{ConsignmentID: c.ID, EWBNo: "341001234568", GeneratedAt: now}, now); err == nil {
		t.Fatal("a document billed twice must be refused")
	}
	if _, err := r.PutConsignment(c); err == nil {
		t.Fatal("a billed document cannot be edited")
	}
	if err := r.RemoveConsignment(c.ID); err == nil {
		t.Fatal("a billed document cannot be deleted")
	}
	if b, _ := r.BuildBatch(nil, now); b.Count != 0 {
		t.Fatal("a billed document must not be batched again")
	}
	if err := r.CloseBill("341001234567", "lost", now); err == nil {
		t.Fatal("unknown close")
	}
	if err := r.CloseBill("341001234567", "delivered", now); err != nil {
		t.Fatal(err)
	}
	if err := r.CloseBill("341001234567", "delivered", now); err == nil {
		t.Fatal("double close")
	}
	if err := r.ReopenBill("341001234567"); err != nil || r.Bills[0].Closed != "" {
		t.Fatal("reopen")
	}
}

func TestPutConsignmentRekeys(t *testing.T) {
	r := New()
	c, _ := r.PutConsignment(sample())
	c.DocNo = "INV/26-27/0043"
	if _, err := r.PutConsignment(c); err != nil {
		t.Fatal(err)
	}
	if len(r.Consignments) != 1 || r.Consignments[0].DocNo != "INV/26-27/0043" {
		t.Fatalf("%+v", r.Consignments)
	}
}

const importSheet = "\ufeffdoc_no,doc_date,from_gstin,from_name,from_place,from_pin,to_gstin,to_name,to_place,to_pin,product,hsn,qty,unit,taxable,gst_rate,vehicle_no,distance_km,other_value\n" +
	"INV-1,07/12/2026,29ABCDE1234F1ZW,Sri Ganesha,Bengaluru,560058,27PQRSX5678K1ZY,Mahalaxmi,Mumbai,400002,Utensils,7323,120,NOS,\"45,000\",5,KA51AB4321,,500\n" +
	"INV-1,07/12/2026,29ABCDE1234F1ZW,Sri Ganesha,Bengaluru,560058,27PQRSX5678K1ZY,Mahalaxmi,Mumbai,400002,Towels,630260,200,NOS,12500.50,5,KA51AB4321,,\n" +
	",,,,,,,,,,,,,,,,,,\n" +
	"INV-2,2026-12-07,29ABCDE1234F1ZW,Sri Ganesha,Bengaluru,560058,URP,Walk-in,Mysuru,570001,Rice,1006,50,BAG,60000,5,,140,\n" +
	"INV-3,2026-12-07,29ABCDE1234F1ZW,Sri Ganesha,Bengaluru,560058,27PQRSX5678K1ZY,M,Mumbai,400002,Rice,1006,50,BAG,60.001,5,,,\n" +
	"INV-4,2026-12-07,29ABCDE1234F1ZW,Sri Ganesha,Bengaluru,560058,27PQRSX5678K1ZY,M,Mumbai,400002,Rice,1006,50,BAG,600,5,,,\n"

func TestReadConsignmentsCSV(t *testing.T) {
	cs, warnings, err := ReadConsignmentsCSV(strings.NewReader(importSheet))
	if err != nil {
		t.Fatal(err)
	}
	if len(cs) != 3 || len(warnings) != 1 || !strings.Contains(warnings[0], "line 6") {
		t.Fatalf("%d consignments, warnings %v", len(cs), warnings)
	}
	first := cs[0]
	if len(first.Items) != 2 || first.Items[0].Taxable != 4500000 || first.Items[1].GSTRate != 5000 ||
		first.OtherValue != 50000 || first.DocDate != "2026-12-07" || first.TransMode != 1 || first.From.State != 29 || first.To.State != 27 {
		t.Fatalf("%+v", first)
	}
	if cs[1].To.GSTIN != URP || cs[1].DistanceKm != 140 || cs[1].TransMode != 0 {
		t.Fatalf("%+v", cs[1])
	}
	if _, _, err := ReadConsignmentsCSV(strings.NewReader("")); err == nil {
		t.Fatal("empty file")
	}
}

func TestDistancesCSVAndGuardCSV(t *testing.T) {
	b := DistanceBook{}
	n, warnings, err := ReadDistancesCSV(strings.NewReader("from_pin,to_pin,km\n560058,400002,984\n560058,560058,300\nx,y,z\n"), b, DefaultParams())
	if err != nil || n != 1 || len(warnings) != 2 {
		t.Fatalf("%d %v %v", n, warnings, err)
	}
	var buf bytes.Buffer
	rows := Board([]Bill{liveBill()}, ist(2026, 12, 6, 17, 0), DefaultParams())
	if err := WriteGuardCSV(&buf, rows); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "341001234567,INV 42,,KA51AB4321,150,extend-now,2026-12-06 23:59,7.0,") {
		t.Fatalf("%s", buf.String())
	}
}

func TestParseLocal(t *testing.T) {
	for _, s := range []string{"2026-12-08T14:30", "2026-12-08 14:30", "08/12/2026 14:30", "08/12/2026 02:30:00 PM"} {
		got, err := ParseLocal(s)
		if err != nil || !got.Equal(ist(2026, 12, 8, 14, 30)) {
			t.Errorf("%s: %s %v", s, got, err)
		}
	}
	if _, err := ParseLocal("tomorrow"); err == nil {
		t.Error("nonsense accepted")
	}
}

func TestRecordBillNumberLengths(t *testing.T) {
	// Either side of the proposed change on 1 January 2027, both lengths go in.
	for _, now := range []time.Time{ist(2026, 12, 31, 23, 0), ist(2027, 1, 1, 9, 0)} {
		for _, no := range []string{"341001234567", "34100123456789"} {
			r := New()
			r.Settings.OwnGSTIN = ownKA
			c := sample()
			c.DistanceKm = 990
			c, _ = r.PutConsignment(c)
			b, err := r.RecordBill(Generated{ConsignmentID: c.ID, EWBNo: no, GeneratedAt: now}, now)
			if err != nil || b.EWBNo != no {
				t.Errorf("%s on %s: %v", no, now, err)
			}
			if raw, err := json.Marshal(BuildVehicleUpdate(b.EWBNo, PartB{})); err != nil || !strings.Contains(string(raw), `"ewbNo":`+no) {
				t.Errorf("payload for %s: %v %s", no, err, raw)
			}
		}
	}
	// Any other length is questioned, and goes in once the owner confirms it.
	now := ist(2027, 1, 1, 9, 0)
	r := New()
	r.Settings.OwnGSTIN = ownKA
	c := sample()
	c.DistanceKm = 990
	c, _ = r.PutConsignment(c)
	for _, g := range []Generated{{EWBNo: "3410012345678"}, {EWBNo: "34100123456A", OddLength: true}, {EWBNo: "", OddLength: true}} {
		g.ConsignmentID, g.GeneratedAt = c.ID, now
		if _, err := r.RecordBill(g, now); err == nil {
			t.Errorf("%q must not be recorded", g.EWBNo)
		}
	}
	if _, err := r.RecordBill(Generated{ConsignmentID: c.ID, EWBNo: "3410012345678", GeneratedAt: now, OddLength: true}, now); err != nil {
		t.Error(err)
	}
}
