package ewb

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

// ConsignmentColumns is the header of the import sheet. One row per invoice
// line; rows with the same doc_type, doc_no and from_gstin make one
// consignment, with the header fields read from its first row. Columns may
// come in any order and any but doc_no, from_gstin, to_gstin and the item
// columns may be left out.
var ConsignmentColumns = []string{
	"supply_type", "sub_supply_type", "sub_supply_desc", "doc_type", "doc_no", "doc_date", "transaction_type",
	"from_gstin", "from_name", "from_addr1", "from_addr2", "from_place", "from_pin", "from_state", "from_actual_state",
	"to_gstin", "to_name", "to_addr1", "to_addr2", "to_place", "to_pin", "to_state", "to_actual_state",
	"product", "description", "hsn", "qty", "unit", "taxable", "gst_rate", "cess_rate", "other_value",
	"trans_mode", "transporter_id", "transporter_name", "trans_doc_no", "trans_doc_date", "vehicle_no",
	"odc", "distance_km", "force",
}

type row map[string]string

func (r row) get(k string) string { return strings.TrimSpace(r[k]) }

func parseIntField(r row, k string, fallback int) (int, error) {
	s := r.get(k)
	if s == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0, fmt.Errorf("%s %q is not a whole number", k, s)
	}
	return n, nil
}

func parseBool(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "1", "y", "yes", "true", "t":
		return true
	}
	return false
}

// ParseMode accepts a mode code or its name.
func ParseMode(s string) (int, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	switch s {
	case "":
		return 0, nil
	case "1", "road":
		return 1, nil
	case "2", "rail":
		return 2, nil
	case "3", "air":
		return 3, nil
	case "4", "ship":
		return 4, nil
	}
	return 0, fmt.Errorf("transport mode %q is not road, rail, air or ship", s)
}

func readRows(rd io.Reader) ([]row, error) {
	cr := csv.NewReader(rd)
	cr.FieldsPerRecord = -1
	cr.TrimLeadingSpace = true
	header, err := cr.Read()
	if err != nil {
		return nil, errors.New("the file is empty or not a CSV")
	}
	for i := range header {
		header[i] = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(header[i], "\ufeff")))
	}
	var out []row
	for {
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("the CSV could not be read: %w", err)
		}
		r := row{}
		blank := true
		for i, v := range rec {
			if i < len(header) {
				r[header[i]] = v
				blank = blank && strings.TrimSpace(v) == ""
			}
		}
		if blank {
			r = nil
		}
		out = append(out, r)
	}
	return out, nil
}

func partyFrom(r row, prefix string) (Party, error) {
	p := Party{GSTIN: NormaliseID(r.get(prefix + "_gstin")), Name: r.get(prefix + "_name"),
		Addr1: r.get(prefix + "_addr1"), Addr2: r.get(prefix + "_addr2"), Place: r.get(prefix + "_place"),
		PIN: r.get(prefix + "_pin")}
	if p.GSTIN == "" {
		return p, fmt.Errorf("%s_gstin is empty (write URP for an unregistered party)", prefix)
	}
	gstState, _ := CheckGSTIN(p.GSTIN) // a bad GSTIN is reported by the check, not here
	var err error
	if p.State, err = parseIntField(r, prefix+"_state", gstState); err != nil {
		return p, err
	}
	if p.ActualState, err = parseIntField(r, prefix+"_actual_state", 0); err != nil {
		return p, err
	}
	return p, nil
}

// ReadConsignmentsCSV reads the import sheet. A row that cannot be read is a
// warning naming its line; the rest of the file still comes in.
func ReadConsignmentsCSV(rd io.Reader) ([]Consignment, []string, error) {
	rows, err := readRows(rd)
	if err != nil {
		return nil, nil, err
	}
	var out []Consignment
	var warnings []string
	index := map[string]int{}
	for n, r := range rows {
		line := n + 2
		if r == nil {
			continue
		}
		warn := func(err error) { warnings = append(warnings, fmt.Sprintf("line %d: %v", line, err)) }

		item := Item{Product: r.get("product"), Desc: r.get("description"), HSN: r.get("hsn"),
			Qty: r.get("qty"), Unit: r.get("unit")}
		if item.Taxable, err = ParsePaise(r.get("taxable")); err != nil {
			warn(err)
			continue
		}
		if item.GSTRate, err = ParseRate(r.get("gst_rate")); err != nil {
			warn(err)
			continue
		}
		if item.CessRate, err = ParseRate(r.get("cess_rate")); err != nil {
			warn(err)
			continue
		}

		docType := strings.ToUpper(r.get("doc_type"))
		if docType == "" {
			docType = "INV"
		}
		key := docType + "/" + r.get("doc_no") + "/" + NormaliseID(r.get("from_gstin"))
		if i, ok := index[key]; ok {
			out[i].Items = append(out[i].Items, item)
			if out[i].OtherValue == 0 {
				if v, err := ParsePaise(r.get("other_value")); err == nil {
					out[i].OtherValue = v
				}
			}
			continue
		}

		c := Consignment{SupplyType: strings.ToUpper(r.get("supply_type")), SubSupplyDesc: r.get("sub_supply_desc"),
			DocType: docType, DocNo: r.get("doc_no"), DocDate: r.get("doc_date"),
			TransporterID: NormaliseID(r.get("transporter_id")), TransporterName: r.get("transporter_name"),
			TransDocNo: r.get("trans_doc_no"), TransDocDate: r.get("trans_doc_date"),
			VehicleNo: NormaliseID(r.get("vehicle_no")), ODC: parseBool(r.get("odc")), Force: parseBool(r.get("force")),
			Items: []Item{item}}
		if c.DocNo == "" {
			warn(errors.New("doc_no is empty"))
			continue
		}
		if c.SupplyType == "" {
			c.SupplyType = "O"
		}
		if d := c.DocDate; d != "" {
			if t, err := ParseDay(d); err == nil {
				c.DocDate = t.Format("2006-01-02")
			}
		}
		if d := c.TransDocDate; d != "" {
			if t, err := ParseDay(d); err == nil {
				c.TransDocDate = t.Format("2006-01-02")
			}
		}
		bad := false
		for _, f := range []struct {
			k        string
			dst      *int
			fallback int
		}{{"sub_supply_type", &c.SubSupplyType, 1}, {"transaction_type", &c.TransactionType, 1}, {"distance_km", &c.DistanceKm, 0}} {
			if *f.dst, err = parseIntField(r, f.k, f.fallback); err != nil {
				warn(err)
				bad = true
			}
		}
		if c.TransMode, err = ParseMode(r.get("trans_mode")); err != nil {
			warn(err)
			bad = true
		}
		if c.TransMode == 0 && c.VehicleNo != "" {
			c.TransMode = 1
		}
		if c.OtherValue, err = ParsePaise(r.get("other_value")); err != nil {
			warn(err)
			bad = true
		}
		if c.From, err = partyFrom(r, "from"); err != nil {
			warn(err)
			bad = true
		}
		if c.To, err = partyFrom(r, "to"); err != nil {
			warn(err)
			bad = true
		}
		if bad {
			continue
		}
		index[key] = len(out)
		out = append(out, c)
	}
	return out, warnings, nil
}

// ReadDistancesCSV reads a from_pin,to_pin,km sheet into the book.
func ReadDistancesCSV(rd io.Reader, book DistanceBook, p Params) (int, []string, error) {
	rows, err := readRows(rd)
	if err != nil {
		return 0, nil, err
	}
	added := 0
	var warnings []string
	for n, r := range rows {
		if r == nil {
			continue
		}
		km, err := strconv.Atoi(r.get("km"))
		if err == nil {
			err = book.Set(r.get("from_pin"), r.get("to_pin"), km, p)
		}
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("line %d: %v", n+2, err))
			continue
		}
		added++
	}
	return added, warnings, nil
}

// WriteGuardCSV writes the guard board as a sheet.
func WriteGuardCSV(w io.Writer, rows []GuardRow) error {
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"ewb_no", "document", "consignee", "vehicle", "distance_km", "status", "valid_until", "hours_left", "extension_window_opens", "extension_window_closes", "advice"})
	for _, r := range rows {
		until, opens, closes, hours := "", "", "", ""
		if !r.ValidUntil.IsZero() {
			until, opens, closes = FormatIST(r.ValidUntil), FormatIST(r.WindowOpens), FormatIST(r.WindowCloses)
			hours = strconv.FormatFloat(float64(r.MinutesLeft)/60, 'f', 1, 64)
		}
		_ = cw.Write([]string{r.EWBNo, r.DocNo, r.ToName, r.Vehicle, strconv.Itoa(r.DistanceKm), string(r.Status), until, hours, opens, closes, r.Advice})
	}
	cw.Flush()
	return cw.Error()
}

// ParseLocal reads a date-time typed in India ("2026-12-08T14:30", "2026-12-08 14:30") as IST.
func ParseLocal(raw string) (time.Time, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}, nil
	}
	for _, layout := range []string{"2006-01-02T15:04", "2006-01-02 15:04", "2006-01-02T15:04:05", "02/01/2006 15:04", "02/01/2006 03:04:05 PM", time.RFC3339} {
		if t, err := time.ParseInLocation(layout, s, IST); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("%q is not a date and time (use YYYY-MM-DD HH:MM)", raw)
}
