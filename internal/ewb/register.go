package ewb

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// Settings are the owner's own details.
type Settings struct {
	OwnGSTIN string `json:"ownGstin"`
	OwnName  string `json:"ownName"`
}

// Register is everything the tool keeps: drafts, generated bills, the
// distance book and the settings. It is what the data file holds.
type Register struct {
	Settings     Settings      `json:"settings"`
	Params       Params        `json:"params"`
	Consignments []Consignment `json:"consignments"`
	Bills        []Bill        `json:"bills"`
	Distances    DistanceBook  `json:"distances"`
}

// New is an empty register with the default parameters.
func New() *Register {
	return &Register{Params: DefaultParams(), Consignments: []Consignment{}, Bills: []Bill{}, Distances: DistanceBook{}}
}

// Normalise fills anything a hand-edited or older file left out.
func (r *Register) Normalise() {
	if r.Params.KmPerDay == 0 {
		r.Params = DefaultParams()
	}
	if r.Consignments == nil {
		r.Consignments = []Consignment{}
	}
	if r.Bills == nil {
		r.Bills = []Bill{}
	}
	if r.Distances == nil {
		r.Distances = DistanceBook{}
	}
}

// ConsignmentID is the natural key of a document: its type, number and the
// GSTIN that issued it, the same triple the portal refuses to bill twice.
func ConsignmentID(c Consignment) string {
	return strings.ToUpper(c.DocType + "/" + strings.TrimSpace(c.DocNo) + "/" + NormaliseID(c.From.GSTIN))
}

// PutConsignment adds or replaces a draft. A consignment that already has a
// bill cannot be edited: the bill is what was declared.
func (r *Register) PutConsignment(c Consignment) (Consignment, error) {
	c.DocType = strings.ToUpper(strings.TrimSpace(c.DocType))
	c.SupplyType = strings.ToUpper(strings.TrimSpace(c.SupplyType))
	c.DocNo = strings.TrimSpace(c.DocNo)
	c.From.GSTIN, c.To.GSTIN = NormaliseID(c.From.GSTIN), NormaliseID(c.To.GSTIN)
	c.VehicleNo, c.TransporterID = NormaliseID(c.VehicleNo), NormaliseID(c.TransporterID)
	if c.DocNo == "" {
		return c, errors.New("a consignment needs a document number")
	}
	if c.TransactionType == 0 {
		c.TransactionType = 1
	}
	if c.Items == nil {
		c.Items = []Item{}
	}
	id := ConsignmentID(c)
	if c.ID != "" && c.ID != id {
		// The key fields changed: the old draft is replaced by the new one.
		if old := r.findConsignment(c.ID); old >= 0 {
			if r.Consignments[old].EWBNo != "" {
				return c, errors.New("this document already has an e-way bill and cannot be changed")
			}
			r.Consignments = append(r.Consignments[:old], r.Consignments[old+1:]...)
		}
	}
	c.ID = id
	if i := r.findConsignment(id); i >= 0 {
		if r.Consignments[i].EWBNo != "" {
			return c, fmt.Errorf("%s %s already has e-way bill %s", c.DocType, c.DocNo, r.Consignments[i].EWBNo)
		}
		r.Consignments[i] = c
		return c, nil
	}
	r.Consignments = append(r.Consignments, c)
	return c, nil
}

// RemoveConsignment deletes a draft that has no bill.
func (r *Register) RemoveConsignment(id string) error {
	i := r.findConsignment(id)
	if i < 0 {
		return fmt.Errorf("no consignment %q", id)
	}
	if r.Consignments[i].EWBNo != "" {
		return errors.New("this document has an e-way bill; close the bill instead")
	}
	r.Consignments = append(r.Consignments[:i], r.Consignments[i+1:]...)
	return nil
}

func (r *Register) findConsignment(id string) int {
	for i := range r.Consignments {
		if r.Consignments[i].ID == id {
			return i
		}
	}
	return -1
}

// Checks runs CheckConsignment over every draft.
func (r *Register) Checks(now time.Time) []Check {
	out := make([]Check, 0, len(r.Consignments))
	for _, c := range r.Consignments {
		out = append(out, CheckConsignment(c, r.Settings.OwnGSTIN, r.Distances, r.Params, now))
	}
	return out
}

// BuildBatch collects the generate requests for the given drafts, or for
// every ready one when ids is empty. A named draft that is not ready is an
// error, so nothing half-checked reaches the bulk file.
func (r *Register) BuildBatch(ids []string, now time.Time) (Batch, error) {
	b := Batch{GeneratedBy: "Open MSME e-way bill bulk generator", UserGstin: NormaliseID(r.Settings.OwnGSTIN),
		PreparedAt: FormatIST(now), BillLists: []GenRequest{}}
	want := map[string]bool{}
	for _, id := range ids {
		if id = strings.TrimSpace(id); id != "" {
			want[id] = true
		}
	}
	for _, c := range r.Consignments {
		if len(want) > 0 && !want[c.ID] {
			continue
		}
		chk := CheckConsignment(c, r.Settings.OwnGSTIN, r.Distances, r.Params, now)
		if !chk.Ready {
			if len(want) > 0 {
				return b, fmt.Errorf("%s %s is not ready: %s", c.DocType, c.DocNo, firstError(chk))
			}
			continue
		}
		delete(want, c.ID)
		b.BillLists = append(b.BillLists, BuildGenRequest(c, chk.DistanceKm))
	}
	for id := range want {
		return b, fmt.Errorf("no consignment %q", id)
	}
	b.Count = len(b.BillLists)
	return b, nil
}

func firstError(c Check) string {
	for _, is := range c.Issues {
		if is.Level == Error {
			return is.Msg
		}
	}
	if !c.NeedsEWB {
		return "below the threshold"
	}
	return "already has a bill"
}

// Generated is what the owner types in from the portal (or their API
// client's response) once a bill exists.
type Generated struct {
	ConsignmentID string     `json:"consignmentId"`
	EWBNo         string     `json:"ewbNo"`
	GeneratedAt   time.Time  `json:"generatedAt"`
	ValidUntil    *time.Time `json:"validUntil,omitempty"`
	// OddLength is set when the owner has confirmed a number whose length is
	// not in EWBNoLengths: the format may change again.
	OddLength bool `json:"oddLength,omitempty"`
}

// RecordBill turns a draft into a guarded bill. If the draft carried a
// vehicle, that is the first Part B at the moment of generation. The
// distance used is added to the book when the lane was not in it, so the
// next bill on this lane fills itself in.
func (r *Register) RecordBill(g Generated, now time.Time) (Bill, error) {
	g.EWBNo = strings.TrimSpace(g.EWBNo)
	if !digitsRE.MatchString(g.EWBNo) {
		return Bill{}, fmt.Errorf("%q is not an e-way bill number: type its digits only", g.EWBNo)
	}
	if !ValidEWBNo(g.EWBNo) && !g.OddLength {
		return Bill{}, fmt.Errorf("%s has %d digits; an e-way bill number has 12, or 14 from 1 January 2027 — check it, then confirm it to record it as it is", g.EWBNo, len(g.EWBNo))
	}
	if r.findBill(g.EWBNo) >= 0 {
		return Bill{}, fmt.Errorf("bill %s is already recorded", g.EWBNo)
	}
	i := r.findConsignment(g.ConsignmentID)
	if i < 0 {
		return Bill{}, fmt.Errorf("no consignment %q", g.ConsignmentID)
	}
	c := r.Consignments[i]
	if c.EWBNo != "" {
		return Bill{}, fmt.Errorf("%s %s already has bill %s", c.DocType, c.DocNo, c.EWBNo)
	}
	if g.GeneratedAt.IsZero() {
		g.GeneratedAt = now
	}
	if g.GeneratedAt.After(now.Add(5 * time.Minute)) {
		return Bill{}, errors.New("the generation time is in the future")
	}
	chk := CheckConsignment(c, r.Settings.OwnGSTIN, r.Distances, r.Params, g.GeneratedAt)
	if chk.DistanceKm < 1 {
		return Bill{}, errors.New("the consignment has no distance; enter the one the portal accepted")
	}
	b := Bill{EWBNo: g.EWBNo, ConsignmentID: c.ID, DocNo: c.DocType + " " + c.DocNo, ToName: c.To.Name,
		FromPIN: c.From.PIN, ToPIN: c.To.PIN, DistanceKm: chk.DistanceKm, ODC: c.ODC,
		ValuePaise: chk.Totals.Invoice, GeneratedAt: g.GeneratedAt, PartBs: []PartB{}, Extensions: []Extension{},
		PortalValidUntil: g.ValidUntil}
	if !chk.PartAOnly {
		b.PartBs = append(b.PartBs, PartB{At: g.GeneratedAt, VehicleNo: NormaliseID(c.VehicleNo), TransMode: c.TransMode,
			TransDocNo: c.TransDocNo, TransDocDt: c.TransDocDate, FromPlace: c.From.Place, FromState: c.From.actual(), Reason: 4})
	}
	if g.ValidUntil != nil && len(b.PartBs) == 0 {
		return Bill{}, errors.New("a Part-A-only bill has no validity yet; leave 'valid until' blank")
	}
	if _, known := r.Distances.Lookup(c.From.PIN, c.To.PIN); !known {
		_ = r.Distances.Set(c.From.PIN, c.To.PIN, chk.DistanceKm, r.Params) // best effort: a refused lane just stays unlearnt
	}
	r.Consignments[i].EWBNo = g.EWBNo
	r.Bills = append(r.Bills, b)
	return b, nil
}

func (r *Register) findBill(no string) int {
	for i := range r.Bills {
		if r.Bills[i].EWBNo == no {
			return i
		}
	}
	return -1
}

// Bill returns a pointer to a recorded bill.
func (r *Register) Bill(no string) (*Bill, error) {
	i := r.findBill(strings.TrimSpace(no))
	if i < 0 {
		return nil, fmt.Errorf("no bill %q on the register", no)
	}
	return &r.Bills[i], nil
}

// BillMap indexes the bills by number for trip checks.
func (r *Register) BillMap() map[string]*Bill {
	m := make(map[string]*Bill, len(r.Bills))
	for i := range r.Bills {
		m[r.Bills[i].EWBNo] = &r.Bills[i]
	}
	return m
}

// CloseBill marks a bill delivered or cancelled.
func (r *Register) CloseBill(no, how string, at time.Time) error {
	b, err := r.Bill(no)
	if err != nil {
		return err
	}
	if how != "delivered" && how != "cancelled" {
		return errors.New(`close a bill as "delivered" or "cancelled"`)
	}
	if b.Closed != "" {
		return fmt.Errorf("bill %s is already %s", no, b.Closed)
	}
	b.Closed, b.ClosedAt = how, &at
	return nil
}

// ReopenBill undoes a close made in error.
func (r *Register) ReopenBill(no string) error {
	b, err := r.Bill(no)
	if err != nil {
		return err
	}
	b.Closed, b.ClosedAt = "", nil
	return nil
}

// SortedBills lists the bills newest first.
func (r *Register) SortedBills() []Bill {
	out := append([]Bill{}, r.Bills...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].GeneratedAt.After(out[j].GeneratedAt) })
	return out
}
