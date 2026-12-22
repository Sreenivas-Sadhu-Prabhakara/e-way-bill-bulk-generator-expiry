package ewb

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// URP is how the e-way bill system writes an unregistered person in place of
// a GSTIN.
const URP = "URP"

const gstinChars = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ"

// GSTINChecksumOK reports whether the fifteenth character of a GSTIN is the
// check character computed from the first fourteen (the mod-36 scheme every
// GSTIN carries).
func GSTINChecksumOK(gstin string) bool {
	if len(gstin) != 15 {
		return false
	}
	sum := 0
	for i := 0; i < 14; i++ {
		v := strings.IndexByte(gstinChars, gstin[i])
		if v < 0 {
			return false
		}
		factor := 1
		if i%2 == 1 {
			factor = 2
		}
		p := v * factor
		sum += p/36 + p%36
	}
	return gstin[14] == gstinChars[(36-sum%36)%36]
}

// NormaliseID upper-cases and strips spaces from a GSTIN, transporter ID or
// vehicle number as typed.
func NormaliseID(raw string) string {
	r := strings.NewReplacer(" ", "", "-", "", ".", "")
	return strings.ToUpper(r.Replace(strings.TrimSpace(raw)))
}

// CheckGSTIN validates a GSTIN and returns its state code. URP is accepted
// and returns state 0, because an unregistered party has no GSTIN state.
func CheckGSTIN(raw string) (int, error) {
	g := NormaliseID(raw)
	if g == URP {
		return 0, nil
	}
	if len(g) != 15 {
		return 0, fmt.Errorf("GSTIN %q is not 15 characters", raw)
	}
	state := int(g[0]-'0')*10 + int(g[1]-'0')
	if g[0] < '0' || g[0] > '9' || g[1] < '0' || g[1] > '9' {
		return 0, fmt.Errorf("GSTIN %q does not start with a two-digit state code", raw)
	}
	if _, ok := States[state]; !ok {
		return 0, fmt.Errorf("GSTIN %q starts with %02d, which is not a state code", raw, state)
	}
	if !GSTINChecksumOK(g) {
		return 0, fmt.Errorf("GSTIN %q fails its check character — a character is mistyped", raw)
	}
	return state, nil
}

// States maps the GST state codes used on e-way bills to their names. 99 is
// used on an e-way bill for a party outside India (export or import).
var States = map[int]string{
	1: "Jammu and Kashmir", 2: "Himachal Pradesh", 3: "Punjab", 4: "Chandigarh",
	5: "Uttarakhand", 6: "Haryana", 7: "Delhi", 8: "Rajasthan", 9: "Uttar Pradesh",
	10: "Bihar", 11: "Sikkim", 12: "Arunachal Pradesh", 13: "Nagaland", 14: "Manipur",
	15: "Mizoram", 16: "Tripura", 17: "Meghalaya", 18: "Assam", 19: "West Bengal",
	20: "Jharkhand", 21: "Odisha", 22: "Chhattisgarh", 23: "Madhya Pradesh",
	24: "Gujarat", 26: "Dadra and Nagar Haveli and Daman and Diu", 27: "Maharashtra",
	29: "Karnataka", 30: "Goa", 31: "Lakshadweep", 32: "Kerala", 33: "Tamil Nadu",
	34: "Puducherry", 35: "Andaman and Nicobar Islands", 36: "Telangana",
	37: "Andhra Pradesh", 38: "Ladakh", 97: "Other Territory", 99: "Outside India",
}

var (
	pinRE = regexp.MustCompile(`^[1-9][0-9]{5}$`)
	// The common shapes of an Indian registration mark: the state series
	// (KA01AB1234, DL1CAB1234), the Bharat series (22BH1234AA) and a
	// temporary registration (TR...). Anything else is a warning, not an
	// error, because the portal also accepts defence and other series.
	vehicleRE = []*regexp.Regexp{
		regexp.MustCompile(`^[A-Z]{2}[0-9]{1,2}[A-Z]{0,3}[0-9]{1,4}$`),
		regexp.MustCompile(`^[0-9]{2}BH[0-9]{4}[A-Z]{1,2}$`),
		regexp.MustCompile(`^TR[A-Z0-9]{5,13}$`),
	}
	hsnRE    = regexp.MustCompile(`^[0-9]{4}([0-9]{2}){0,2}$`)
	docNoRE  = regexp.MustCompile(`^[A-Za-z0-9/-]{1,16}$`)
	digitsRE = regexp.MustCompile(`^[0-9]+$`)
)

// EWBNoLengths are the digit counts an e-way bill number may have. Twelve is
// the format up to 31 December 2026. GSTN advisory 687 of 4 November 2026
// proposes fourteen from 1 January 2027. Both are accepted whatever the date:
// twelve-digit bills can still be running, and be extended, after the change.
// https://www.caalley.com/gst26/gst_advisory1104.pdf
var EWBNoLengths = []int{12, 14}

// ValidPIN reports whether a PIN code has the six-digit Indian shape.
func ValidPIN(pin string) bool { return pinRE.MatchString(strings.TrimSpace(pin)) }

// VehicleLooksValid reports whether a normalised vehicle number has one of
// the common Indian registration shapes.
func VehicleLooksValid(v string) bool {
	for _, re := range vehicleRE {
		if re.MatchString(v) {
			return true
		}
	}
	return false
}

// ValidEWBNo reports whether s is all digits and has one of EWBNoLengths.
func ValidEWBNo(s string) bool {
	s = strings.TrimSpace(s)
	return digitsRE.MatchString(s) && slices.Contains(EWBNoLengths, len(s))
}
