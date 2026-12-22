package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/e-way-bill-bulk-generator-expiry/internal/ewb"
)

// maxBodyBytes caps every request body. A sheet of a few thousand invoice
// lines is well inside it.
const maxBodyBytes = 8 << 20

// Server wires the local web interface and the JSON API over one Store.
// Everything is same-origin on the loopback address; there is no outbound
// request of any kind.
type Server struct {
	store *Store
	ui    fs.FS
	now   func() time.Time
	mux   *http.ServeMux
}

// NewServer builds the router. now is the clock, so tests can fix the time.
func NewServer(store *Store, ui fs.FS, now func() time.Time) *Server {
	s := &Server{store: store, ui: ui, now: now, mux: http.NewServeMux()}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.Handle("GET /", http.FileServerFS(s.ui))

	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/batch.json", s.handleBatch)
	s.mux.HandleFunc("GET /api/guard.csv", s.handleGuardCSV)
	s.mux.HandleFunc("GET /api/template.csv", s.handleTemplate)

	s.mux.HandleFunc("PUT /api/consignment", s.handlePutConsignment)
	s.mux.HandleFunc("DELETE /api/consignment", s.handleDeleteConsignment)
	s.mux.HandleFunc("POST /api/consignments.csv", s.handleImportConsignments)
	s.mux.HandleFunc("POST /api/bill", s.handleRecordBill)
	s.mux.HandleFunc("POST /api/partb", s.handlePartB)
	s.mux.HandleFunc("POST /api/extend", s.handleExtend)
	s.mux.HandleFunc("POST /api/close", s.handleClose)
	s.mux.HandleFunc("POST /api/trip", s.handleTrip)
	s.mux.HandleFunc("PUT /api/distance", s.handlePutDistance)
	s.mux.HandleFunc("DELETE /api/distance", s.handleDeleteDistance)
	s.mux.HandleFunc("POST /api/distances.csv", s.handleImportDistances)
	s.mux.HandleFunc("PUT /api/settings", s.handlePutSettings)
}

// ---------- reads ----------

type code struct {
	Code  string `json:"code"`
	Label string `json:"label"`
}

func intCodes(m map[int]string) []code {
	out := make([]code, 0, len(m))
	keys := make([]int, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Ints(keys)
	for _, k := range keys {
		out = append(out, code{fmt.Sprint(k), m[k]})
	}
	return out
}

type stateResponse struct {
	Now          string             `json:"now"`
	DataFile     string             `json:"dataFile"`
	Settings     ewb.Settings       `json:"settings"`
	Params       ewb.Params         `json:"params"`
	Defaults     ewb.Params         `json:"defaults"`
	Consignments []ewb.Consignment  `json:"consignments"`
	Checks       []ewb.Check        `json:"checks"`
	Bills        []ewb.Bill         `json:"bills"`
	Board        []ewb.GuardRow     `json:"board"`
	Lanes        []ewb.Lane         `json:"lanes"`
	Codes        map[string][]code  `json:"codes"`
	Counts       map[ewb.Status]int `json:"counts"`
	EWBNoLengths []int              `json:"ewbNoLengths"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	now := s.now()
	docTypes := []code{}
	for _, k := range []string{"INV", "BIL", "BOE", "CHL", "CNT", "OTH"} {
		docTypes = append(docTypes, code{k, ewb.DocTypes[k]})
	}
	out := stateResponse{Now: ewb.FormatIST(now), DataFile: s.store.Path(), Defaults: ewb.DefaultParams(),
		Counts: map[ewb.Status]int{}, EWBNoLengths: ewb.EWBNoLengths,
		Codes: map[string][]code{
			"states": intCodes(ewb.States), "subSupply": intCodes(ewb.SubSupplyTypes), "docTypes": docTypes,
			"modes": intCodes(ewb.TransModes), "partB": intCodes(ewb.PartBReasons), "extension": intCodes(ewb.ExtensionReasons),
			"transaction": intCodes(ewb.TransactionTypes),
		}}
	s.store.Read(func(reg *ewb.Register) {
		out.Settings, out.Params = reg.Settings, reg.Params
		out.Consignments = append([]ewb.Consignment{}, reg.Consignments...)
		out.Checks = reg.Checks(now)
		out.Bills = reg.SortedBills()
		out.Board = ewb.Board(reg.Bills, now, reg.Params)
		out.Lanes = reg.Distances.Lanes()
	})
	for _, row := range out.Board {
		out.Counts[row.Status]++
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleBatch(w http.ResponseWriter, r *http.Request) {
	var ids []string
	if raw := r.URL.Query().Get("ids"); raw != "" {
		ids = strings.Split(raw, ",")
	}
	var batch ewb.Batch
	var err error
	s.store.Read(func(reg *ewb.Register) { batch, err = reg.BuildBatch(ids, s.now()) })
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if batch.Count == 0 {
		writeError(w, http.StatusBadRequest, errors.New("no consignment is ready for a bill"))
		return
	}
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="ewb-batch-%s.ewb.json"`, s.now().In(ewb.IST).Format("20060102-1504")))
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(batch)
}

func (s *Server) handleGuardCSV(w http.ResponseWriter, r *http.Request) {
	var rows []ewb.GuardRow
	s.store.Read(func(reg *ewb.Register) { rows = ewb.Board(reg.Bills, s.now(), reg.Params) })
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="ewb-expiry-guard.csv"`)
	_ = ewb.WriteGuardCSV(w, rows)
}

func (s *Server) handleTemplate(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="ewb-consignments-template.csv"`)
	_, _ = io.WriteString(w, strings.Join(ewb.ConsignmentColumns, ",")+"\n")
}

// ---------- consignments ----------

// itemIn and consignmentIn carry amounts and rates as the strings the owner
// typed, so the conversion to paise happens once, exactly, in Go.
type itemIn struct {
	Product  string `json:"product"`
	Desc     string `json:"desc"`
	HSN      string `json:"hsn"`
	Qty      string `json:"qty"`
	Unit     string `json:"unit"`
	Taxable  string `json:"taxable"`
	GSTRate  string `json:"gstRate"`
	CessRate string `json:"cessRate"`
}

type consignmentIn struct {
	ewb.Consignment
	Items      []itemIn `json:"items"`
	OtherValue string   `json:"otherValue"`
}

func (in consignmentIn) toConsignment() (ewb.Consignment, error) {
	c := in.Consignment
	var err error
	if c.OtherValue, err = ewb.ParsePaise(in.OtherValue); err != nil {
		return c, err
	}
	c.Items = []ewb.Item{}
	for i, it := range in.Items {
		item := ewb.Item{Product: it.Product, Desc: it.Desc, HSN: strings.TrimSpace(it.HSN), Qty: it.Qty, Unit: it.Unit}
		if item.Taxable, err = ewb.ParsePaise(it.Taxable); err != nil {
			return c, fmt.Errorf("item %d: %w", i+1, err)
		}
		if item.GSTRate, err = ewb.ParseRate(it.GSTRate); err != nil {
			return c, fmt.Errorf("item %d: %w", i+1, err)
		}
		if item.CessRate, err = ewb.ParseRate(it.CessRate); err != nil {
			return c, fmt.Errorf("item %d: %w", i+1, err)
		}
		c.Items = append(c.Items, item)
	}
	return c, nil
}

func (s *Server) handlePutConsignment(w http.ResponseWriter, r *http.Request) {
	var in consignmentIn
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	c, err := in.toConsignment()
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved ewb.Consignment
	var check ewb.Check
	if err := s.store.Write(func(reg *ewb.Register) error {
		var err error
		if saved, err = reg.PutConsignment(c); err != nil {
			return err
		}
		check = ewb.CheckConsignment(saved, reg.Settings.OwnGSTIN, reg.Distances, reg.Params, s.now())
		return nil
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"consignment": saved, "check": check})
}

func (s *Server) handleDeleteConsignment(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	if err := s.store.Write(func(reg *ewb.Register) error { return reg.RemoveConsignment(id) }); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"removed": id})
}

func (s *Server) handleImportConsignments(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, fmt.Errorf("that file is too large to import: %w", err))
		return
	}
	imported, warnings, err := ewb.ReadConsignmentsCSV(strings.NewReader(string(body)))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if warnings == nil {
		warnings = []string{}
	}
	added := 0
	if err := s.store.Write(func(reg *ewb.Register) error {
		for _, c := range imported {
			if _, err := reg.PutConsignment(c); err != nil {
				warnings = append(warnings, fmt.Sprintf("%s %s: %v", c.DocType, c.DocNo, err))
				continue
			}
			added++
		}
		return nil
	}); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"imported": added, "warnings": warnings})
}

// ---------- bills ----------

type billIn struct {
	ConsignmentID string `json:"consignmentId"`
	EWBNo         string `json:"ewbNo"`
	GeneratedAt   string `json:"generatedAt"`
	ValidUntil    string `json:"validUntil"`
	OddLength     bool   `json:"oddLength"`
}

func (s *Server) handleRecordBill(w http.ResponseWriter, r *http.Request) {
	var in billIn
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	g := ewb.Generated{ConsignmentID: in.ConsignmentID, EWBNo: in.EWBNo, OddLength: in.OddLength}
	var err error
	if g.GeneratedAt, err = ewb.ParseLocal(in.GeneratedAt); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if strings.TrimSpace(in.ValidUntil) != "" {
		v, err := ewb.ParseLocal(in.ValidUntil)
		if err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		g.ValidUntil = &v
	}
	var bill ewb.Bill
	if err := s.store.Write(func(reg *ewb.Register) error {
		var err error
		bill, err = reg.RecordBill(g, s.now())
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, bill)
}

type partBIn struct {
	EWBNo      string `json:"ewbNo"`
	At         string `json:"at"`
	VehicleNo  string `json:"vehicleNo"`
	TransMode  int    `json:"transMode"`
	TransDocNo string `json:"transDocNo"`
	TransDocDt string `json:"transDocDate"`
	FromPlace  string `json:"fromPlace"`
	FromState  int    `json:"fromState"`
	Reason     int    `json:"reason"`
	Remarks    string `json:"remarks"`
	Record     bool   `json:"record"`
}

// handlePartB checks a vehicle update and returns the request body for it;
// with record set it also saves the update on the bill.
func (s *Server) handlePartB(w http.ResponseWriter, r *http.Request) {
	var in partBIn
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	at, err := ewb.ParseLocal(in.At)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	u := ewb.PartB{At: at, VehicleNo: in.VehicleNo, TransMode: in.TransMode, TransDocNo: in.TransDocNo,
		TransDocDt: in.TransDocDt, FromPlace: in.FromPlace, FromState: in.FromState, Reason: in.Reason, Remarks: in.Remarks}
	var out map[string]any
	if err := s.store.Write(func(reg *ewb.Register) error {
		b, err := reg.Bill(in.EWBNo)
		if err != nil {
			return err
		}
		nb, err := ewb.ApplyPartB(*b, u, s.now(), reg.Params)
		if err != nil {
			return err
		}
		last := nb.PartBs[len(nb.PartBs)-1]
		out = map[string]any{"payload": ewb.BuildVehicleUpdate(nb.EWBNo, last), "guard": nb.Guard(s.now(), reg.Params), "recorded": in.Record}
		if !in.Record {
			return errNoSave
		}
		*b = nb
		return nil
	}); err != nil && !errors.Is(err, errNoSave) {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// errNoSave lets a preview run inside Write for its lock and then skip the save.
var errNoSave = errors.New("preview only")

type extendIn struct {
	EWBNo       string `json:"ewbNo"`
	At          string `json:"at"`
	RemainingKm int    `json:"remainingKm"`
	Reason      int    `json:"reason"`
	Remarks     string `json:"remarks"`
	FromPlace   string `json:"fromPlace"`
	FromPIN     string `json:"fromPin"`
	FromState   int    `json:"fromState"`
	Record      bool   `json:"record"`
}

func (s *Server) handleExtend(w http.ResponseWriter, r *http.Request) {
	var in extendIn
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	at, err := ewb.ParseLocal(in.At)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	e := ewb.Extension{At: at, RemainingKm: in.RemainingKm, Reason: in.Reason, Remarks: in.Remarks,
		FromPlace: in.FromPlace, FromPIN: strings.TrimSpace(in.FromPIN), FromState: in.FromState}
	var out map[string]any
	if err := s.store.Write(func(reg *ewb.Register) error {
		b, err := reg.Bill(in.EWBNo)
		if err != nil {
			return err
		}
		planned, err := ewb.PlanExtension(*b, e, s.now(), reg.Params)
		if err != nil {
			return err
		}
		out = map[string]any{"payload": ewb.BuildExtend(*b, planned), "newValidUntil": planned.NewValidUntil, "recorded": in.Record}
		if !in.Record {
			return errNoSave
		}
		b.Extensions = append(b.Extensions, planned)
		return nil
	}); err != nil && !errors.Is(err, errNoSave) {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

type closeIn struct {
	EWBNo string `json:"ewbNo"`
	How   string `json:"how"` // delivered, cancelled or reopen
}

func (s *Server) handleClose(w http.ResponseWriter, r *http.Request) {
	var in closeIn
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(reg *ewb.Register) error {
		if in.How == "reopen" {
			return reg.ReopenBill(in.EWBNo)
		}
		return reg.CloseBill(in.EWBNo, in.How, s.now())
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"ewbNo": in.EWBNo, "how": in.How})
}

type tripIn struct {
	VehicleNo  string   `json:"vehicleNo"`
	TransMode  int      `json:"transMode"`
	TransDocNo string   `json:"transDocNo"`
	TransDocDt string   `json:"transDocDate"`
	FromPlace  string   `json:"fromPlace"`
	FromState  int      `json:"fromState"`
	Start      string   `json:"start"`
	Hours      int      `json:"hours"`
	EWBs       []string `json:"ewbs"`
	Record     bool     `json:"record"`
}

func (s *Server) handleTrip(w http.ResponseWriter, r *http.Request) {
	var in tripIn
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	start, err := ewb.ParseLocal(in.Start)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	t := ewb.TripPlan{VehicleNo: in.VehicleNo, TransMode: in.TransMode, TransDocNo: in.TransDocNo, TransDocDt: in.TransDocDt,
		FromPlace: in.FromPlace, FromState: in.FromState, Start: start, Hours: in.Hours, EWBs: in.EWBs}
	var out map[string]any
	if err := s.store.Write(func(reg *ewb.Register) error {
		bills := reg.BillMap()
		check := ewb.CheckTrip(t, bills, reg.Params)
		out = map[string]any{"check": check, "payload": ewb.BuildConsolidated(t), "recorded": false}
		if !in.Record {
			return errNoSave
		}
		if err := ewb.ApplyTrip(t, bills, reg.Params); err != nil {
			return err
		}
		out["recorded"] = true
		return nil
	}); err != nil && !errors.Is(err, errNoSave) {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// ---------- distances and settings ----------

func (s *Server) handlePutDistance(w http.ResponseWriter, r *http.Request) {
	var in ewb.Lane
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(reg *ewb.Register) error { return reg.Distances.Set(in.From, in.To, in.Km, reg.Params) }); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, in)
}

func (s *Server) handleDeleteDistance(w http.ResponseWriter, r *http.Request) {
	key := ewb.PairKey(r.URL.Query().Get("from"), r.URL.Query().Get("to"))
	if err := s.store.Write(func(reg *ewb.Register) error {
		if _, ok := reg.Distances[key]; !ok {
			return fmt.Errorf("no lane %s in the book", key)
		}
		delete(reg.Distances, key)
		return nil
	}); err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"removed": key})
}

func (s *Server) handleImportDistances(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, err)
		return
	}
	var added int
	var warnings []string
	if err := s.store.Write(func(reg *ewb.Register) error {
		added, warnings, err = ewb.ReadDistancesCSV(strings.NewReader(string(body)), reg.Distances, reg.Params)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if warnings == nil {
		warnings = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"imported": added, "warnings": warnings})
}

type settingsIn struct {
	Settings *ewb.Settings `json:"settings"`
	Params   *ewb.Params   `json:"params"`
}

func (s *Server) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	var in settingsIn
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(reg *ewb.Register) error {
		if in.Params != nil {
			if err := in.Params.Validate(); err != nil {
				return err
			}
			reg.Params = *in.Params
		}
		if in.Settings != nil {
			g := ewb.NormaliseID(in.Settings.OwnGSTIN)
			if st, err := ewb.CheckGSTIN(g); err != nil || st == 0 {
				return fmt.Errorf("your own GSTIN: %v", errOr(err, "an unregistered person cannot generate as URP"))
			}
			reg.Settings = ewb.Settings{OwnGSTIN: g, OwnName: strings.TrimSpace(in.Settings.OwnName)}
		}
		return nil
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.handleState(w, r)
}

func errOr(err error, msg string) string {
	if err != nil {
		return err.Error()
	}
	return msg
}

// ---------- plumbing ----------

func decodeBody(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(true)
	_ = encoder.Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
