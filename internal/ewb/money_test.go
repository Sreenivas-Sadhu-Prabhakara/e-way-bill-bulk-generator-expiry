package ewb

import "testing"

func TestParsePaise(t *testing.T) {
	cases := map[string]Paise{"": 0, "0": 0, "50000": 5000000, "1,23,456.7": 12345670, "₹ 500": 50000,
		"Rs.12.05": 1205, ".5": 50, "99999.99": 9999999}
	for in, want := range cases {
		got, err := ParsePaise(in)
		if err != nil || got != want {
			t.Errorf("ParsePaise(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"-5", "1.234", "abc", "12.", "1e5"} {
		if _, err := ParsePaise(bad); err == nil {
			t.Errorf("ParsePaise(%q) should fail", bad)
		}
	}
}

func TestRupees(t *testing.T) {
	for p, want := range map[Paise]string{0: "0.00", 5: "0.05", 12345: "123.45", -250: "-2.50"} {
		if got := p.Rupees(); got != want {
			t.Errorf("%d.Rupees() = %q, want %q", p, got, want)
		}
	}
}

func TestParseRateAndString(t *testing.T) {
	cases := map[string]Rate{"18": 18000, "18%": 18000, "0.25": 250, "1.5": 1500, "0.125": 125, "": 0, "40": 40000}
	for in, want := range cases {
		got, err := ParseRate(in)
		if err != nil || got != want {
			t.Errorf("ParseRate(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"101", "-1", "0.1234", "x"} {
		if _, err := ParseRate(bad); err == nil {
			t.Errorf("ParseRate(%q) should fail", bad)
		}
	}
	for r, want := range map[Rate]string{18000: "18", 9000: "9", 125: "0.125", 1500: "1.5", 0: "0"} {
		if got := r.String(); got != want {
			t.Errorf("Rate(%d).String() = %q, want %q", r, got, want)
		}
	}
}

func TestTaxOnRoundsHalfUp(t *testing.T) {
	// 18% of ₹100.03 is ₹18.0054 → ₹18.01; 9% of ₹0.05 is 0.45 paise → 0.
	if got := TaxOn(10003, 18000); got != 1801 {
		t.Errorf("got %d", got)
	}
	if got := TaxOn(5, 9000); got != 0 {
		t.Errorf("got %d", got)
	}
	// 2.5% of ₹0.30 is 0.75 paise → 1 paisa.
	if got := TaxOn(30, 2500); got != 1 {
		t.Errorf("got %d", got)
	}
	if TaxOn(-100, 18000) != 0 || TaxOn(100, 0) != 0 {
		t.Error("no tax on nothing")
	}
}

func TestGSTIN(t *testing.T) {
	// 27AAPFU0939F1ZV is the specimen GSTIN widely used in GST documentation.
	if !GSTINChecksumOK("27AAPFU0939F1ZV") {
		t.Fatal("specimen GSTIN should pass")
	}
	if GSTINChecksumOK("27AAPFU0939F1ZW") {
		t.Fatal("altered check character should fail")
	}
	if st, err := CheckGSTIN(" 29abcde1234f1zw "); err != nil || st != 29 {
		t.Fatalf("got %d, %v", st, err)
	}
	if st, err := CheckGSTIN("urp"); err != nil || st != 0 {
		t.Fatalf("URP: %d %v", st, err)
	}
	for _, bad := range []string{"29ABCDE1234F1Z", "00ABCDE1234F1ZW", "29ABCDE1234F1ZX", "X9ABCDE1234F1ZW"} {
		if _, err := CheckGSTIN(bad); err == nil {
			t.Errorf("CheckGSTIN(%q) should fail", bad)
		}
	}
}

func TestShapes(t *testing.T) {
	for _, v := range []string{"KA01AB1234", "DL1CAB1234", "MH12X1", "22BH1234AA", "TRKA2026AB1"} {
		if !VehicleLooksValid(v) {
			t.Errorf("%s should look valid", v)
		}
	}
	for _, v := range []string{"1234", "KAAB1234", "KA01AB12345"} {
		if VehicleLooksValid(v) {
			t.Errorf("%s should not look valid", v)
		}
	}
	if NormaliseID(" ka-01 ab 1234 ") != "KA01AB1234" {
		t.Error("normalise")
	}
	if !ValidPIN("560001") || ValidPIN("060001") || ValidPIN("56001") {
		t.Error("PIN shape")
	}
	if !ValidEWBNo("341001234567") || !ValidEWBNo("34100123456789") || ValidEWBNo("34100123456") ||
		ValidEWBNo("3410012345678") || ValidEWBNo("34100123456A") {
		t.Error("EWB number shape")
	}
}
