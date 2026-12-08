package ewb

import (
	"errors"
	"fmt"
	"time"
)

// IST is India Standard Time. An e-way bill's validity runs to midnight in
// India, so every date calculation here is done in IST whatever the
// computer's own zone is.
var IST = time.FixedZone("IST", 5*3600+1800)

// Params are every number the tool's rules depend on. Each one is shown in
// the interface and editable there, because the rules have been amended
// before and the notified figure is what counts, not this file.
type Params struct {
	// ThresholdPaise: an e-way bill is needed when the consignment value
	// exceeds this. Rule 138(1) sets fifty thousand rupees; some States set a
	// different figure for movement inside the State. Check current rules.
	ThresholdPaise Paise `json:"thresholdPaise"`
	// KmPerDay: Rule 138(10) — one day of validity for each 200 km or part
	// of it, for ordinary cargo. Check current rules.
	KmPerDay int `json:"kmPerDay"`
	// ODCKmPerDay: one day for each 20 km or part, for over-dimensional cargo
	// or a multimodal movement with a ship leg. Check current rules.
	ODCKmPerDay int `json:"odcKmPerDay"`
	// ExtendBeforeHours / ExtendAfterHours: the window around expiry in which
	// the portal accepts an extension (eight hours either side when this was
	// written). Check current rules.
	ExtendBeforeHours int `json:"extendBeforeHours"`
	ExtendAfterHours  int `json:"extendAfterHours"`
	// MaxLifeDays: the longest an e-way bill may be kept alive by extensions,
	// counted from generation; 0 means no limit. The portal announced a 360
	// day cap. Check current rules.
	MaxLifeDays int `json:"maxLifeDays"`
	// MaxDocAgeDays: how old the invoice or challan may be when its e-way
	// bill is generated; 0 means no limit. The portal announced 180 days.
	// Check current rules.
	MaxDocAgeDays int `json:"maxDocAgeDays"`
	// DistanceTolerancePct: how far above the portal's own PIN-to-PIN figure
	// an entered distance may go (ten per cent on the portal).
	DistanceTolerancePct int `json:"distanceTolerancePct"`
	// SamePINMaxKm: the most distance the portal accepts when the source and
	// destination PIN are the same.
	SamePINMaxKm int `json:"samePinMaxKm"`
	// MaxDistanceKm: the longest distance the portal accepts on one bill.
	MaxDistanceKm int `json:"maxDistanceKm"`
	// PartBExemptKm: within one State, movement up to this distance between
	// a business and a transporter's place may leave Part B (the vehicle)
	// blank — Rule 138(3) proviso, fifty kilometres as amended.
	PartBExemptKm int `json:"partBExemptKm"`
	// WarnHours: how long before expiry a live bill turns amber on the guard.
	// The tool's own convention.
	WarnHours int `json:"warnHours"`
}

// DefaultParams are the figures the tool starts with.
func DefaultParams() Params {
	return Params{
		ThresholdPaise:       5000000,
		KmPerDay:             200,
		ODCKmPerDay:          20,
		ExtendBeforeHours:    8,
		ExtendAfterHours:     8,
		MaxLifeDays:          360,
		MaxDocAgeDays:        180,
		DistanceTolerancePct: 10,
		SamePINMaxKm:         100,
		MaxDistanceKm:        4000,
		PartBExemptKm:        50,
		WarnHours:            12,
	}
}

// Validate refuses a parameter set the arithmetic cannot use.
func (p Params) Validate() error {
	switch {
	case p.ThresholdPaise < 0:
		return errors.New("the threshold cannot be negative")
	case p.KmPerDay < 1 || p.KmPerDay > 10000:
		return fmt.Errorf("%d km a day is not a usable validity rule", p.KmPerDay)
	case p.ODCKmPerDay < 1 || p.ODCKmPerDay > 10000:
		return fmt.Errorf("%d km a day for over-dimensional cargo is not usable", p.ODCKmPerDay)
	case p.ExtendBeforeHours < 0 || p.ExtendBeforeHours > 72 || p.ExtendAfterHours < 0 || p.ExtendAfterHours > 72:
		return errors.New("the extension window must be 0 to 72 hours either side of expiry")
	case p.MaxLifeDays < 0 || p.MaxDocAgeDays < 0:
		return errors.New("a day limit cannot be negative; use 0 for no limit")
	case p.DistanceTolerancePct < 0 || p.DistanceTolerancePct > 100:
		return errors.New("the distance tolerance must be 0 to 100 per cent")
	case p.SamePINMaxKm < 0 || p.MaxDistanceKm < 1 || p.PartBExemptKm < 0:
		return errors.New("distance limits must be positive")
	case p.WarnHours < 0 || p.WarnHours > 240:
		return errors.New("the warning must be 0 to 240 hours before expiry")
	}
	return nil
}
