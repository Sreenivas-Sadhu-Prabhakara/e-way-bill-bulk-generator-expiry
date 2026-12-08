// Package ewb holds the pure logic of the e-way bill tool: validating a
// consignment before a bill is generated, working out how long a bill stays
// valid, guarding live bills against expiry, and shaping the request bodies an
// e-way bill API client sends. Nothing here touches the network or the disk.
package ewb

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// Paise is money in paise. Every amount in the tool is an integer count of
// paise so that totals and tax never pick up binary floating-point error.
type Paise int64

// ParsePaise reads a rupee amount such as "1,23,456.7" or "₹ 500" into paise.
// More than two decimal places is refused rather than rounded: an invoice
// value is already in paise and a third digit is a typing mistake.
func ParsePaise(raw string) (Paise, error) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "₹")
	s = strings.TrimPrefix(s, "Rs.")
	s = strings.TrimPrefix(s, "Rs")
	s = strings.ReplaceAll(strings.TrimSpace(s), ",", "")
	if s == "" {
		return 0, nil
	}
	if strings.HasPrefix(s, "-") {
		return 0, fmt.Errorf("%q is negative; an invoice value cannot be", raw)
	}
	whole, frac, hasDot := strings.Cut(s, ".")
	if whole == "" {
		whole = "0"
	}
	if hasDot && (len(frac) == 0 || len(frac) > 2) {
		return 0, fmt.Errorf("%q is not an amount in rupees and paise", raw)
	}
	for len(frac) < 2 {
		frac += "0"
	}
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil || w > 1e13 {
		return 0, fmt.Errorf("%q is not an amount in rupees", raw)
	}
	f, err := strconv.ParseInt(frac, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%q is not an amount in rupees and paise", raw)
	}
	return Paise(w*100 + f), nil
}

// Rupees formats paise as a plain decimal with two places, "12345.60".
func (p Paise) Rupees() string {
	sign := ""
	if p < 0 {
		sign, p = "-", -p
	}
	return fmt.Sprintf("%s%d.%02d", sign, p/100, p%100)
}

// Number is the amount as a JSON number with exactly two decimals, built from
// the integer so no float ever sits between the invoice and the payload.
func (p Paise) Number() json.Number { return json.Number(p.Rupees()) }

// Rate is a tax rate in thousandths of a per cent: 18% is 18000, 0.25% is
// 250 and the 0.125% half of it is 125. Integer, so halving a GST rate into
// its CGST and SGST shares is exact.
type Rate int64

// ParseRate reads "18", "18%" or "0.25" into a Rate.
func ParseRate(raw string) (Rate, error) {
	s := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(raw), "%"))
	if s == "" {
		return 0, nil
	}
	whole, frac, hasDot := strings.Cut(s, ".")
	if whole == "" {
		whole = "0"
	}
	if hasDot && (len(frac) == 0 || len(frac) > 3) {
		return 0, fmt.Errorf("%q is not a rate this tool can hold exactly", raw)
	}
	for len(frac) < 3 {
		frac += "0"
	}
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil || w < 0 || w > 100 {
		return 0, fmt.Errorf("%q is not a percentage between 0 and 100", raw)
	}
	f, err := strconv.ParseInt(frac, 10, 64)
	if err != nil || f < 0 {
		return 0, fmt.Errorf("%q is not a percentage", raw)
	}
	r := Rate(w*1000 + f)
	if r > 100000 {
		return 0, fmt.Errorf("%q is more than 100 per cent", raw)
	}
	return r, nil
}

// String formats the rate without trailing zeros: "18", "0.25", "1.5".
func (r Rate) String() string {
	s := fmt.Sprintf("%d.%03d", r/1000, r%1000)
	s = strings.TrimRight(s, "0")
	return strings.TrimSuffix(s, ".")
}

// Number is the rate as a JSON number.
func (r Rate) Number() json.Number { return json.Number(r.String()) }

// TaxOn is the tax at rate r on base, rounded half up to the nearest paisa.
func TaxOn(base Paise, r Rate) Paise {
	if base <= 0 || r <= 0 {
		return 0
	}
	n := int64(base) * int64(r)
	return Paise((n + 50000) / 100000)
}
