package ewb

import (
	"fmt"
	"strings"
	"time"
)

// Level is how serious an Issue is. An Error stops a consignment going into
// the bulk file; a Warn is shown and left to the owner.
type Level string

const (
	Error Level = "error"
	Warn  Level = "warn"
)

// Issue is one finding against a consignment.
type Issue struct {
	Level Level  `json:"level"`
	Field string `json:"field"`
	Msg   string `json:"msg"`
}

// Party is the consignor or consignee as it goes on the bill.
type Party struct {
	GSTIN string `json:"gstin"`
	Name  string `json:"name"`
	Addr1 string `json:"addr1"`
	Addr2 string `json:"addr2"`
	Place string `json:"place"`
	PIN   string `json:"pin"`
	// State is the State of the party's registration (its GSTIN), or the
	// place of supply for an unregistered party.
	State int `json:"state"`
	// ActualState is where the goods physically leave from or arrive at,
	// which differs in bill-to/ship-to and bill-from/dispatch-from cases. 0
	// means the same as State.
	ActualState int `json:"actualState"`
}

func (p Party) actual() int {
	if p.ActualState != 0 {
		return p.ActualState
	}
	return p.State
}

// Item is one line of the invoice.
type Item struct {
	Product  string `json:"product"`
	Desc     string `json:"desc"`
	HSN      string `json:"hsn"`
	Qty      string `json:"qty"` // kept as typed: quantities need no arithmetic here
	Unit     string `json:"unit"`
	Taxable  Paise  `json:"taxable"`
	GSTRate  Rate   `json:"gstRate"`
	CessRate Rate   `json:"cessRate"`
}

// Consignment is one invoice, challan or bill of entry that may need an
// e-way bill — the draft before the portal gives it a number.
type Consignment struct {
	ID              string `json:"id"`
	SupplyType      string `json:"supplyType"` // O outward, I inward
	SubSupplyType   int    `json:"subSupplyType"`
	SubSupplyDesc   string `json:"subSupplyDesc"`
	DocType         string `json:"docType"`
	DocNo           string `json:"docNo"`
	DocDate         string `json:"docDate"` // YYYY-MM-DD
	TransactionType int    `json:"transactionType"`
	From            Party  `json:"from"`
	To              Party  `json:"to"`
	Items           []Item `json:"items"`
	OtherValue      Paise  `json:"otherValue"`
	TransMode       int    `json:"transMode"` // 0 none yet, 1 road, 2 rail, 3 air, 4 ship
	TransporterID   string `json:"transporterId"`
	TransporterName string `json:"transporterName"`
	TransDocNo      string `json:"transDocNo"`
	TransDocDate    string `json:"transDocDate"`
	VehicleNo       string `json:"vehicleNo"`
	ODC             bool   `json:"odc"`        // over-dimensional cargo, or multimodal with a ship leg
	DistanceKm      int    `json:"distanceKm"` // 0: fill from the distance book
	// Force marks a consignment below the threshold that still needs a bill
	// (some movements need one whatever the value).
	Force bool `json:"force"`
	// EWBNo is set once the bill has been generated and recorded.
	EWBNo string `json:"ewbNo"`
}

// Code lists: the values the NIC e-way bill system uses for these fields.
var (
	SubSupplyTypes = map[int]string{1: "Supply", 2: "Import", 3: "Export", 4: "Job Work",
		5: "For Own Use", 6: "Job work Returns", 7: "Sales Return", 8: "Others",
		9: "SKD/CKD/Lots", 10: "Line Sales", 11: "Recipient Not Known", 12: "Exhibition or Fairs"}
	DocTypes = map[string]string{"INV": "Tax Invoice", "BIL": "Bill of Supply", "BOE": "Bill of Entry",
		"CHL": "Delivery Challan", "CNT": "Credit Note", "OTH": "Others"}
	TransModes       = map[int]string{1: "Road", 2: "Rail", 3: "Air", 4: "Ship"}
	TransactionTypes = map[int]string{1: "Regular", 2: "Bill To - Ship To",
		3: "Bill From - Dispatch From", 4: "Combination of 2 and 3"}
	// CommonGSTRates are rates in use when this was written. A rate outside
	// the list is a warning only: rates change.
	CommonGSTRates = []Rate{0, 100, 250, 1000, 1500, 3000, 5000, 6000, 7500, 12000, 18000, 28000, 40000}

	// endedGSTRates are rates from the list above that ended for almost all
	// goods. Documents dated up to lastDay keep them; a later one is a warning
	// only, because a few listed goods stayed. Notification 9/2025-Central Tax
	// (Rate), in force from 22 September 2025:
	// https://www.simpletaxindia.net/2026/12/next-gen-gst-20-december-2026-process.html
	// and, for 28%, https://www.aaptaxlaw.com/gst-online/28-percent-gst-items-goods-with-28-gst-rate-in-india-materials-28-slab.html
	endedGSTRates = map[Rate]struct{ lastDay, stayed string }{
		12000: {"2025-09-21", "a few goods, possibly some bricks and roofing tiles, may still carry it"},
		28000: {"2025-09-21", "pan masala and tobacco kept it up to 31 January 2026"},
	}
)

// tobaccoLastDay is the last day of 28% on pan masala and tobacco products.
const tobaccoLastDay = "2026-01-31"

// endedRateNote says why a rate looks out of date on a document of that day,
// or "" when it does not.
func endedRateNote(it Item, day time.Time) string {
	e, ok := endedGSTRates[it.GSTRate]
	if !ok {
		return ""
	}
	lastDay, hsn := e.lastDay, strings.TrimSpace(it.HSN)
	if it.GSTRate == 28000 && (strings.HasPrefix(hsn, "24") || hsn == "21069020") {
		lastDay = tobaccoLastDay
	}
	if day.Format("2006-01-02") <= lastDay {
		return ""
	}
	return fmt.Sprintf("%s%% GST ended for almost all goods on 22 September 2025 (%s) — check the rate; a return keeps the rate of its original invoice", it.GSTRate, e.stayed)
}

// Totals is the tax and value arithmetic of a consignment, all in paise.
type Totals struct {
	Taxable    Paise `json:"taxable"`
	CGST       Paise `json:"cgst"`
	SGST       Paise `json:"sgst"`
	IGST       Paise `json:"igst"`
	Cess       Paise `json:"cess"`
	Other      Paise `json:"other"`
	Invoice    Paise `json:"invoice"`
	InterState bool  `json:"interState"`
	// Consignment is the value Rule 138 tests against the threshold: the
	// taxable value plus the GST and cess charged on it.
	Consignment Paise `json:"consignment"`
}

// Intra reports whether supply is within one State, so CGST+SGST applies.
func (c Consignment) Intra() bool { return c.From.State == c.To.State }

// ItemTax is the tax on one line: CGST and SGST at half the rate each for a
// supply within a State, IGST at the full rate otherwise.
func ItemTax(it Item, intra bool) (cgst, sgst, igst, cess Paise) {
	if intra {
		half := it.GSTRate / 2
		cgst, sgst = TaxOn(it.Taxable, half), TaxOn(it.Taxable, it.GSTRate-half)
	} else {
		igst = TaxOn(it.Taxable, it.GSTRate)
	}
	return cgst, sgst, igst, TaxOn(it.Taxable, it.CessRate)
}

// Totals adds up the consignment line by line, rounding each line's tax to
// the paisa as an invoice does.
func (c Consignment) Totals() Totals {
	t := Totals{InterState: !c.Intra(), Other: c.OtherValue}
	for _, it := range c.Items {
		cg, sg, ig, ce := ItemTax(it, c.Intra())
		t.Taxable += it.Taxable
		t.CGST += cg
		t.SGST += sg
		t.IGST += ig
		t.Cess += ce
	}
	t.Consignment = t.Taxable + t.CGST + t.SGST + t.IGST + t.Cess
	t.Invoice = t.Consignment + t.Other
	return t
}

// Check is the full verdict on a draft consignment.
type Check struct {
	ID             string  `json:"id"`
	Totals         Totals  `json:"totals"`
	NeedsEWB       bool    `json:"needsEwb"`
	DistanceKm     int     `json:"distanceKm"`
	DistanceSource string  `json:"distanceSource"`
	ValidityDays   int     `json:"validityDays"`
	PartAOnly      bool    `json:"partAOnly"`
	Ready          bool    `json:"ready"`
	Issues         []Issue `json:"issues"`
}

// ParseDay reads a YYYY-MM-DD date (or DD/MM/YYYY, the portal's own form).
func ParseDay(raw string) (time.Time, error) {
	s := strings.TrimSpace(raw)
	for _, layout := range []string{"2006-01-02", "02/01/2006", "02-01-2006"} {
		if t, err := time.ParseInLocation(layout, s, IST); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("%q is not a date (use YYYY-MM-DD)", raw)
}

// CheckConsignment validates a draft against the rules and the owner's own
// GSTIN, resolves its distance and works out its validity. asOf is "now".
func CheckConsignment(c Consignment, ownGSTIN string, book DistanceBook, p Params, asOf time.Time) Check {
	out := Check{ID: c.ID, Totals: c.Totals(), Issues: []Issue{}}
	add := func(l Level, field, msg string, args ...any) {
		out.Issues = append(out.Issues, Issue{l, field, fmt.Sprintf(msg, args...)})
	}

	if c.SupplyType != "O" && c.SupplyType != "I" {
		add(Error, "supplyType", "supply type must be O (outward) or I (inward)")
	}
	if _, ok := SubSupplyTypes[c.SubSupplyType]; !ok {
		add(Error, "subSupplyType", "sub-supply type %d is not one of the e-way bill codes", c.SubSupplyType)
	}
	if c.SubSupplyType == 8 && strings.TrimSpace(c.SubSupplyDesc) == "" {
		add(Error, "subSupplyDesc", "sub-supply type Others needs a description")
	}
	if _, ok := DocTypes[c.DocType]; !ok {
		add(Error, "docType", "document type %q is not INV, BIL, BOE, CHL, CNT or OTH", c.DocType)
	}
	if _, ok := TransactionTypes[c.TransactionType]; !ok {
		add(Error, "transactionType", "transaction type must be 1 to 4")
	}
	if !docNoRE.MatchString(c.DocNo) {
		add(Error, "docNo", "document number %q must be 1–16 letters, digits, / or -", c.DocNo)
	}
	day, dayErr := ParseDay(c.DocDate)
	if dayErr != nil {
		add(Error, "docDate", "%v", dayErr)
	} else {
		today := EndOfDay(asOf)
		if day.After(today) {
			add(Error, "docDate", "the document is dated in the future")
		} else if p.MaxDocAgeDays > 0 {
			age := int(today.Sub(day).Hours() / 24)
			if age > p.MaxDocAgeDays {
				add(Error, "docDate", "the document is %d days old; the limit set is %d days (check current rules)", age, p.MaxDocAgeDays)
			}
		}
	}

	checkParty := func(field string, pt Party) {
		st, err := CheckGSTIN(pt.GSTIN)
		if err != nil {
			add(Error, field+".gstin", "%v", err)
		} else if st != 0 && st != pt.State {
			add(Error, field+".state", "state code %02d does not match the GSTIN's %02d", pt.State, st)
		}
		if _, ok := States[pt.State]; !ok && !(err != nil && pt.State == 0) {
			add(Error, field+".state", "%d is not a state code", pt.State)
		}
		if pt.ActualState != 0 {
			if _, ok := States[pt.ActualState]; !ok {
				add(Error, field+".actualState", "%d is not a state code", pt.ActualState)
			}
		}
		if !ValidPIN(pt.PIN) && !(pt.State == 99 && pt.PIN == "999999") {
			add(Error, field+".pin", "PIN %q is not a six-digit PIN code", pt.PIN)
		}
		if strings.TrimSpace(pt.Place) == "" {
			add(Warn, field+".place", "no place name")
		}
	}
	checkParty("from", c.From)
	checkParty("to", c.To)

	own := NormaliseID(ownGSTIN)
	from, to, tr := NormaliseID(c.From.GSTIN), NormaliseID(c.To.GSTIN), NormaliseID(c.TransporterID)
	switch {
	case own == "":
		add(Error, "settings", "set your own GSTIN under Settings first")
	case c.SupplyType == "O" && from != own:
		add(Error, "from.gstin", "an outward bill is generated by the consignor; the from-GSTIN is not yours")
	case c.SupplyType == "I" && to != own && from != URP:
		add(Warn, "to.gstin", "an inward bill is normally generated by you as the consignee; the to-GSTIN is not yours")
	}
	if from == URP && to == URP {
		add(Error, "gstin", "both parties cannot be unregistered")
	}

	if len(c.Items) == 0 {
		add(Error, "items", "no items")
	}
	for i, it := range c.Items {
		n := i + 1
		if !hsnRE.MatchString(strings.TrimSpace(it.HSN)) {
			add(Error, "items", "item %d: HSN %q must be 4, 6 or 8 digits", n, it.HSN)
		}
		if strings.TrimSpace(it.Product) == "" {
			add(Error, "items", "item %d: no product name", n)
		}
		if it.Taxable <= 0 {
			add(Error, "items", "item %d: taxable value must be more than nil", n)
		}
		if c.Intra() && it.GSTRate%2 != 0 {
			add(Error, "items", "item %d: rate %s%% cannot be split exactly into CGST and SGST", n, it.GSTRate)
		}
		common := false
		for _, r := range CommonGSTRates {
			common = common || r == it.GSTRate
		}
		if !common {
			add(Warn, "items", "item %d: %s%% is not a GST rate this tool knows — check it", n, it.GSTRate)
		} else if note := endedRateNote(it, day); note != "" && dayErr == nil {
			add(Warn, "items", "item %d: %s", n, note)
		}
	}

	out.NeedsEWB = out.Totals.Consignment > p.ThresholdPaise || c.Force
	if !out.NeedsEWB {
		add(Warn, "value", "consignment value ₹%s is not above the ₹%s threshold — no bill needed unless your State's rule or the kind of movement requires one (tick 'generate anyway')",
			out.Totals.Consignment.Rupees(), p.ThresholdPaise.Rupees())
	}

	km, src, dIssues := ResolveDistance(c.From.PIN, c.To.PIN, c.DistanceKm, book, p)
	out.DistanceKm, out.DistanceSource = km, src
	out.Issues = append(out.Issues, dIssues...)
	out.ValidityDays = ValidityDays(km, c.ODC, p)

	vehicle := NormaliseID(c.VehicleNo)
	if tr != "" {
		if !GSTINChecksumOK(tr) {
			add(Warn, "transporterId", "transporter ID %q fails the GSTIN/TRANSIN check character — check it", c.TransporterID)
		}
	}
	switch c.TransMode {
	case 0:
		out.PartAOnly = true
	case 1:
		if vehicle == "" {
			out.PartAOnly = true
		} else if !VehicleLooksValid(vehicle) {
			add(Warn, "vehicleNo", "%q is not a common vehicle number shape — check it", c.VehicleNo)
		}
	case 2, 3, 4:
		if strings.TrimSpace(c.TransDocNo) == "" {
			out.PartAOnly = true
		}
	default:
		add(Error, "transMode", "mode %d is not road, rail, air or ship", c.TransMode)
	}
	if out.PartAOnly {
		exempt := c.Intra() && c.From.actual() == c.To.actual() && km > 0 && km <= p.PartBExemptKm
		if exempt {
			add(Warn, "partB", "Part A only: allowed within the State up to %d km to or from a transporter's place — confirm this movement qualifies", p.PartBExemptKm)
		} else if tr == "" {
			add(Error, "partB", "no vehicle (or transport document) and no transporter ID — somebody has to fill Part B before the goods move")
		} else {
			add(Warn, "partB", "Part A only: the transporter must enter the vehicle before the goods move, and validity only starts then")
		}
	}

	out.Ready = out.NeedsEWB && c.EWBNo == ""
	for _, is := range out.Issues {
		if is.Level == Error {
			out.Ready = false
		}
	}
	return out
}
