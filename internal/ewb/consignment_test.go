package ewb

import (
	"strings"
	"testing"
)

const (
	ownKA   = "29ABCDE1234F1ZW" // consignor, Karnataka
	buyerMH = "27PQRSX5678K1ZY" // consignee, Maharashtra
	buyerKA = "29AAAAT9999T1ZU" // a second Karnataka party; also used as a transporter
)

// sample is an inter-State invoice from Bengaluru to Mumbai: two lines at
// 5%, so IGST applies.
func sample() Consignment {
	return Consignment{
		SupplyType: "O", SubSupplyType: 1, DocType: "INV", DocNo: "INV/26-27/0042", DocDate: "2026-12-07",
		TransactionType: 1,
		From:            Party{GSTIN: ownKA, Name: "Sri Ganesha Traders", Addr1: "12 KR Road", Place: "Bengaluru", PIN: "560058", State: 29},
		To:              Party{GSTIN: buyerMH, Name: "Mahalaxmi Stores", Addr1: "4 Kalbadevi", Place: "Mumbai", PIN: "400002", State: 27},
		Items: []Item{
			{Product: "Steel utensils", HSN: "7323", Qty: "120", Unit: "NOS", Taxable: 4500000, GSTRate: 5000},
			{Product: "Cotton towels", HSN: "630260", Qty: "200", Unit: "NOS", Taxable: 1250050, GSTRate: 5000},
		},
		OtherValue: 50000, TransMode: 1, VehicleNo: "KA51 AB 4321", TransporterID: buyerKA, TransporterName: "Kaveri Roadlines",
	}
}

func book() DistanceBook {
	b := DistanceBook{}
	_ = b.Set("560058", "400002", 984, DefaultParams())
	return b
}

func hasIssue(c Check, level Level, field string) bool {
	for _, is := range c.Issues {
		if is.Level == level && strings.HasPrefix(is.Field, field) {
			return true
		}
	}
	return false
}

func TestTotalsInterState(t *testing.T) {
	tot := sample().Totals()
	// IGST: 5% of 45,000.00 = 2,250.00; 5% of 12,500.50 = 625.025 → 625.03.
	if tot.IGST != 225000+62503 || tot.CGST != 0 || tot.SGST != 0 || !tot.InterState {
		t.Fatalf("tax %+v", tot)
	}
	if tot.Taxable != 5750050 || tot.Consignment != 5750050+287503 || tot.Invoice != tot.Consignment+50000 {
		t.Fatalf("totals %+v", tot)
	}
}

func TestTotalsIntraStateSplitsExactly(t *testing.T) {
	c := sample()
	c.To = Party{GSTIN: buyerKA, Name: "Mysuru Agencies", Place: "Mysuru", PIN: "570001", State: 29}
	tot := c.Totals()
	// 2.5% + 2.5% of 45,000 = 1,125 each; 2.5% + 2.5% of 12,500.50 = 312.5125 → 312.51 each.
	if tot.CGST != 112500+31251 || tot.SGST != tot.CGST || tot.IGST != 0 {
		t.Fatalf("tax %+v", tot)
	}
}

func TestCheckReadyConsignment(t *testing.T) {
	chk := CheckConsignment(sample(), ownKA, book(), DefaultParams(), ist(2026, 12, 8, 9, 0))
	if !chk.Ready || !chk.NeedsEWB || chk.PartAOnly {
		t.Fatalf("should be ready: %+v", chk)
	}
	if chk.DistanceKm != 984 || chk.DistanceSource != "book" || chk.ValidityDays != 5 {
		t.Fatalf("distance %d from %s, %d days", chk.DistanceKm, chk.DistanceSource, chk.ValidityDays)
	}
}

func TestCheckThreshold(t *testing.T) {
	p := DefaultParams()
	c := sample()
	c.Items = []Item{{Product: "Towels", HSN: "6302", Qty: "1", Unit: "NOS", Taxable: 4761904, GSTRate: 5000}}
	// 47,619.04 + 5% (2,380.95) = 49,999.99: not above fifty thousand.
	chk := CheckConsignment(c, ownKA, book(), p, ist(2026, 12, 8, 9, 0))
	if chk.NeedsEWB || chk.Ready || chk.Totals.Consignment != 4999999 {
		t.Fatalf("below threshold: %+v", chk.Totals)
	}
	c.Items[0].Taxable = 4761905 // 47,619.05 + 2,380.95 = 50,000.00, still not above
	if CheckConsignment(c, ownKA, book(), p, ist(2026, 12, 8, 9, 0)).NeedsEWB {
		t.Fatal("exactly the threshold does not exceed it")
	}
	c.Items[0].Taxable = 4761906
	if !CheckConsignment(c, ownKA, book(), p, ist(2026, 12, 8, 9, 0)).NeedsEWB {
		t.Fatal("one paisa over needs a bill")
	}
	c.Items[0].Taxable = 100
	c.Force = true
	if !CheckConsignment(c, ownKA, book(), p, ist(2026, 12, 8, 9, 0)).Ready {
		t.Fatal("forced consignment should be ready")
	}
}

func TestCheckCatchesMistakes(t *testing.T) {
	now := ist(2026, 12, 8, 9, 0)
	cases := []struct {
		name  string
		edit  func(*Consignment)
		field string
	}{
		{"bad GSTIN", func(c *Consignment) { c.To.GSTIN = "27PQRSX5678K1ZZ" }, "to.gstin"},
		{"state mismatch", func(c *Consignment) { c.To.State = 29 }, "to.state"},
		{"bad PIN", func(c *Consignment) { c.To.PIN = "40002" }, "to.pin"},
		{"not my bill", func(c *Consignment) { c.From.GSTIN = buyerKA }, "from.gstin"},
		{"future date", func(c *Consignment) { c.DocDate = "2026-12-09" }, "docDate"},
		{"stale document", func(c *Consignment) { c.DocDate = "2026-05-01" }, "docDate"},
		{"long doc no", func(c *Consignment) { c.DocNo = "INV/2026-27/000042" }, "docNo"},
		{"bad HSN", func(c *Consignment) { c.Items[0].HSN = "73231" }, "items"},
		{"no items", func(c *Consignment) { c.Items = nil }, "items"},
		{"others needs desc", func(c *Consignment) { c.SubSupplyType = 8 }, "subSupplyDesc"},
		{"distance too far over", func(c *Consignment) { c.DistanceKm = 1200 }, "distance"},
		{"no vehicle no transporter", func(c *Consignment) { c.VehicleNo, c.TransporterID = "", "" }, "partB"},
		{"both URP", func(c *Consignment) { c.SupplyType = "I"; c.From.GSTIN = URP; c.To.GSTIN = URP }, "gstin"},
	}
	for _, tc := range cases {
		c := sample()
		tc.edit(&c)
		chk := CheckConsignment(c, ownKA, book(), DefaultParams(), now)
		if chk.Ready || !hasIssue(chk, Error, tc.field) {
			t.Errorf("%s: expected an error on %s, got %+v", tc.name, tc.field, chk.Issues)
		}
	}
}

func TestCheckPartAOnly(t *testing.T) {
	now := ist(2026, 12, 8, 9, 0)
	c := sample()
	c.VehicleNo = ""
	chk := CheckConsignment(c, ownKA, book(), DefaultParams(), now)
	if !chk.PartAOnly || !chk.Ready || !hasIssue(chk, Warn, "partB") {
		t.Fatalf("transporter fills Part B: %+v", chk)
	}
	// Short intra-State hop to a transporter's godown, no transporter ID.
	c.TransporterID = ""
	c.To = Party{GSTIN: buyerKA, Name: "Godown", Place: "Bengaluru", PIN: "560099", State: 29}
	c.DistanceKm = 30
	chk = CheckConsignment(c, ownKA, book(), DefaultParams(), now)
	if !chk.Ready || !hasIssue(chk, Warn, "partB") {
		t.Fatalf("within %d km exemption: %+v", DefaultParams().PartBExemptKm, chk.Issues)
	}
	c.VehicleNo = "WEIRD99"
	c.TransMode = 1
	if chk = CheckConsignment(c, ownKA, book(), DefaultParams(), now); !hasIssue(chk, Warn, "vehicleNo") || !chk.Ready {
		t.Fatalf("odd vehicle number is only a warning: %+v", chk.Issues)
	}
}

func TestCheckUncommonRateWarnsOnly(t *testing.T) {
	c := sample()
	c.Items[1].GSTRate = 14000
	chk := CheckConsignment(c, ownKA, book(), DefaultParams(), ist(2026, 12, 8, 9, 0))
	if !chk.Ready || !hasIssue(chk, Warn, "items") {
		t.Fatalf("%+v", chk.Issues)
	}
}

func TestEndedGSTRatesByDocumentDate(t *testing.T) {
	p := DefaultParams()
	p.MaxDocAgeDays = 0 // these documents are older than the portal's limit
	for _, tc := range []struct {
		hsn  string
		rate Rate
		day  string
		warn bool
	}{
		{"7323", 12000, "2025-09-21", false},
		{"7323", 12000, "2025-09-22", true},
		{"8703", 28000, "2025-09-21", false},
		{"8703", 28000, "2025-09-22", true},
		{"2402", 28000, "2026-01-31", false},
		{"2402", 28000, "2026-02-01", true},
		{"21069020", 28000, "2026-01-31", false},
		{"21069020", 28000, "2026-02-01", true},
		{"2402", 12000, "2026-01-31", true},
		{"7323", 5000, "2026-12-07", false},
		{"8414", 18000, "2026-12-07", false},
	} {
		c := sample()
		c.DocDate = tc.day
		c.Items = []Item{{Product: "Goods", HSN: tc.hsn, Qty: "1", Unit: "NOS", Taxable: 9000000, GSTRate: tc.rate}}
		chk := CheckConsignment(c, ownKA, book(), p, ist(2026, 12, 8, 9, 0))
		if hasIssue(chk, Warn, "items") != tc.warn || !chk.Ready {
			t.Errorf("%s at %s%% on %s: want warning %v, ready; got %+v", tc.hsn, tc.rate, tc.day, tc.warn, chk.Issues)
		}
	}
}
