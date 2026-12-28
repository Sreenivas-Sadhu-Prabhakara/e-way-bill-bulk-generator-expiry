package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/e-way-bill-bulk-generator-expiry/internal/ewb"
)

type harness struct {
	t    *testing.T
	srv  *httptest.Server
	now  time.Time
	path string
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	path := filepath.Join(t.TempDir(), "data.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{t: t, now: time.Date(2026, 12, 8, 9, 0, 0, 0, ewb.IST), path: path}
	ui := fstest.MapFS{"index.html": {Data: []byte("<title>EWB</title>")}}
	h.srv = httptest.NewServer(NewServer(store, ui, func() time.Time { return h.now }))
	t.Cleanup(h.srv.Close)
	return h
}

func (h *harness) do(method, path, body string, wantStatus int) []byte {
	h.t.Helper()
	req, _ := http.NewRequest(method, h.srv.URL+path, strings.NewReader(body))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != wantStatus {
		h.t.Fatalf("%s %s: status %d, want %d: %s", method, path, resp.StatusCode, wantStatus, raw)
	}
	return raw
}

func decode[T any](t *testing.T, raw []byte) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatalf("%v: %s", err, raw)
	}
	return v
}

const sheet = "doc_no,doc_date,from_gstin,from_name,from_place,from_pin,to_gstin,to_name,to_place,to_pin,product,hsn,qty,unit,taxable,gst_rate,vehicle_no,transporter_id,distance_km\n" +
	"INV-101,2026-12-07,29ABCDE1234F1ZW,Sri Ganesha Traders,Bengaluru,560058,27PQRSX5678K1ZY,Mahalaxmi Stores,Mumbai,400002,Steel utensils,7323,120,NOS,48000,5,KA51AB4321,,984\n" +
	"INV-102,2026-12-07,29ABCDE1234F1ZW,Sri Ganesha Traders,Bengaluru,560058,29AAAAT9999T1ZU,Mysuru Agencies,Mysuru,570001,Rice,1006,50,BAG,90000,5,,29AAAAT9999T1ZU,150\n" +
	"INV-103,2026-12-07,29ABCDE1234F1ZW,Sri Ganesha Traders,Bengaluru,560058,29AAAAT9999T1ZU,Mysuru Agencies,Mysuru,570001,Rice,1006,1,BAG,1000,5,KA51AB4321,,150\n"

func TestEndToEnd(t *testing.T) {
	h := newHarness(t)

	if !strings.Contains(string(h.do("GET", "/", "", 200)), "<title>EWB</title>") {
		t.Fatal("interface not served")
	}
	h.do("PUT", "/api/settings", `{"settings":{"ownGstin":"29ABCDE1234F1ZX","ownName":"x"}}`, 400)
	h.do("PUT", "/api/settings", `{"settings":{"ownGstin":"29abcde1234f1zw","ownName":"Sri Ganesha Traders"}}`, 200)
	h.do("PUT", "/api/settings", `{"params":{"kmPerDay":0}}`, 400)

	imp := decode[map[string]any](t, h.do("POST", "/api/consignments.csv", sheet, 200))
	if imp["imported"].(float64) != 3 {
		t.Fatalf("%v", imp)
	}

	state := decode[stateResponse](t, h.do("GET", "/api/state", "", 200))
	if len(state.Checks) != 3 || !state.Checks[0].Ready || !state.Checks[1].Ready || state.Checks[2].Ready {
		t.Fatalf("checks %+v", state.Checks)
	}
	if !state.Checks[1].PartAOnly {
		t.Fatal("INV-102 has no vehicle: Part A only")
	}

	batch := decode[ewb.Batch](t, h.do("GET", "/api/batch.json", "", 200))
	if batch.Count != 2 || batch.BillLists[0].DocNo != "INV-101" || batch.BillLists[1].CgstValue != "2250.00" {
		t.Fatalf("%+v", batch)
	}
	h.do("GET", "/api/batch.json?ids="+state.Checks[2].ID, "", 400)

	if !slices.Equal(state.EWBNoLengths, []int{12, 14}) {
		t.Fatalf("lengths %v", state.EWBNoLengths)
	}

	// Record both bills as the portal returned them.
	h.do("POST", "/api/bill", `{"consignmentId":"`+state.Checks[0].ID+`","ewbNo":"341001234567","generatedAt":"2026-12-08 08:30"}`, 200)
	h.do("POST", "/api/bill", `{"consignmentId":"`+state.Checks[1].ID+`","ewbNo":"34100123456","generatedAt":"2026-12-08 08:40"}`, 400) // 11 digits, not confirmed
	h.do("POST", "/api/bill", `{"consignmentId":"`+state.Checks[1].ID+`","ewbNo":"341001234568","generatedAt":"2026-12-08 08:40"}`, 200)
	h.do("POST", "/api/bill", `{"consignmentId":"`+state.Checks[1].ID+`","ewbNo":"341001234569","generatedAt":"2026-12-08 08:40"}`, 400)

	state = decode[stateResponse](t, h.do("GET", "/api/state", "", 200))
	if state.Counts[ewb.StatusNoPartB] != 1 || state.Counts[ewb.StatusValid] != 1 || state.Board[0].EWBNo != "341001234568" {
		t.Fatalf("board %+v", state.Board)
	}

	// Part B preview changes nothing; recording starts the clock.
	pb := `{"ewbNo":"341001234568","at":"2026-12-08 10:00","vehicleNo":"KA 05 MN 2222","transMode":1,"fromPlace":"Bengaluru","fromState":29,"reason":4,"remarks":"","record":false}`
	prev := decode[map[string]any](t, h.do("POST", "/api/partb", pb, 200))
	if prev["payload"].(map[string]any)["vehicleNo"] != "KA05MN2222" {
		t.Fatalf("%v", prev)
	}
	state = decode[stateResponse](t, h.do("GET", "/api/state", "", 200))
	if state.Counts[ewb.StatusNoPartB] != 1 {
		t.Fatal("preview must not save")
	}
	h.do("POST", "/api/partb", strings.Replace(pb, `"record":false`, `"record":true`, 1), 200)
	state = decode[stateResponse](t, h.do("GET", "/api/state", "", 200))
	if state.Counts[ewb.StatusNoPartB] != 0 || state.Counts[ewb.StatusValid] != 2 {
		t.Fatalf("after Part B %+v", state.Counts)
	}

	// Late on the 9th the 150 km bill is in its extension window.
	h.now = time.Date(2026, 12, 9, 20, 0, 0, 0, ewb.IST)
	state = decode[stateResponse](t, h.do("GET", "/api/state", "", 200))
	if state.Board[0].EWBNo != "341001234568" || state.Board[0].Status != ewb.StatusExtend {
		t.Fatalf("%+v", state.Board[0])
	}
	ext := `{"ewbNo":"341001234568","at":"","remainingKm":40,"reason":5,"remarks":"","fromPlace":"Maddur","fromPin":"571428","fromState":29,"record":true}`
	got := decode[map[string]any](t, h.do("POST", "/api/extend", ext, 200))
	if !strings.HasPrefix(got["newValidUntil"].(string), "2026-12-10T23:59:59") {
		t.Fatalf("%v", got)
	}
	h.do("POST", "/api/extend", strings.Replace(ext, `"reason":5`, `"reason":7`, 1), 400)

	// A consolidated trip of both bills.
	trip := `{"vehicleNo":"KA51AB9999","transMode":1,"transDocNo":"","transDocDate":"","fromPlace":"Bengaluru","fromState":29,"start":"2026-12-09 21:00","hours":10,"ewbs":["341001234567","341001234568"],"record":false}`
	tr := decode[map[string]any](t, h.do("POST", "/api/trip", trip, 200))
	if tr["check"].(map[string]any)["ready"] != true {
		t.Fatalf("%v", tr)
	}
	h.do("POST", "/api/trip", strings.Replace(trip, `"record":false`, `"record":true`, 1), 200)
	state = decode[stateResponse](t, h.do("GET", "/api/state", "", 200))
	for _, b := range state.Bills {
		if b.Vehicle() != "KA51AB9999" {
			t.Fatalf("%s still on %s", b.EWBNo, b.Vehicle())
		}
	}

	csv := string(h.do("GET", "/api/guard.csv", "", 200))
	if !strings.HasPrefix(csv, "ewb_no,") || !strings.Contains(csv, "341001234568") {
		t.Fatal(csv)
	}
	h.do("POST", "/api/close", `{"ewbNo":"341001234567","how":"delivered"}`, 200)
	h.do("POST", "/api/close", `{"ewbNo":"341001234567","how":"delivered"}`, 400)

	// Distance book.
	h.do("PUT", "/api/distance", `{"from":"560058","to":"110001","km":2150}`, 200)
	h.do("PUT", "/api/distance", `{"from":"560058","to":"110001","km":9000}`, 400)
	h.do("DELETE", "/api/distance?from=110001&to=560058", "", 200)
	h.do("DELETE", "/api/distance?from=110001&to=560058", "", 404)
	h.do("POST", "/api/distances.csv", "from_pin,to_pin,km\n560058,600001,346\n", 200)

	// Everything survived to disk with owner-only permissions.
	info, err := os.Stat(h.path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("data file %v %v", info, err)
	}
	reopened, err := OpenStore(h.path)
	if err != nil {
		t.Fatal(err)
	}
	reopened.Read(func(r *ewb.Register) {
		if len(r.Bills) != 2 || len(r.Bills[1].Extensions) != 1 || r.Distances["560058-600001"] != 346 {
			t.Fatalf("reloaded %+v", r)
		}
	})

	h.do("PUT", "/api/consignment", `{"docNo":"X","unknown":1}`, 400)
	h.do("DELETE", "/api/consignment?id="+state.Checks[0].ID, "", 400)
	h.do("DELETE", "/api/consignment?id="+state.Checks[2].ID, "", 200)
}

func TestPutConsignmentFromForm(t *testing.T) {
	h := newHarness(t)
	h.do("PUT", "/api/settings", `{"settings":{"ownGstin":"29ABCDE1234F1ZW","ownName":"S"}}`, 200)
	body := `{"supplyType":"O","subSupplyType":1,"docType":"INV","docNo":"F-1","docDate":"2026-12-08","transactionType":1,
	"from":{"gstin":"29ABCDE1234F1ZW","name":"S","place":"Bengaluru","pin":"560058","state":29},
	"to":{"gstin":"33LMNOP4321Q1ZB","name":"T","place":"Chennai","pin":"600001","state":33},
	"items":[{"product":"Fans","hsn":"8414","qty":"10","unit":"NOS","taxable":"60,000.10","gstRate":"18","cessRate":""}],
	"otherValue":"","transMode":1,"vehicleNo":"ka01ab1234","distanceKm":346}`
	res := decode[map[string]json.RawMessage](t, h.do("PUT", "/api/consignment", body, 200))
	chk := decode[ewb.Check](t, res["check"])
	if !chk.Ready || chk.Totals.IGST != 1080002 || chk.ValidityDays != 2 {
		t.Fatalf("%+v", chk)
	}
	h.do("PUT", "/api/consignment", strings.Replace(body, `"60,000.10"`, `"60.001"`, 1), 400)
}

// At phone width the board tables must stack: a scrolled-off column hid the
// time left, the rate warnings and the e-way bill number box (BRIEF trap 19).
func TestPhoneLayoutStacksBoards(t *testing.T) {
	css, err := os.ReadFile("web/assets/app.css")
	if err != nil {
		t.Fatal(err)
	}
	js, err := os.ReadFile("web/assets/app.js")
	if err != nil {
		t.Fatal(err)
	}
	at := strings.Index(string(css), "@media screen and (max-width: 620px)")
	if at < 0 {
		t.Fatal("no phone media rule in app.css")
	}
	phone := string(css)[at:]
	for _, want := range []string{"table.board { min-width: 0; }", ".board thead { display: none; }", "content: attr(data-label)", ".inline-record { grid-template-columns: 1fr; }"} {
		if !strings.Contains(phone, want) {
			t.Errorf("phone rule %q missing", want)
		}
	}
	for _, want := range []string{`labelCells(byId("guard-table"))`, `labelCells(byId("draft-table"))`, `labelCells(byId("lane-table"))`, "labelCells(table)"} {
		if !strings.Contains(string(js), want) {
			t.Errorf("%s missing: a stacked row would lose its column names", want)
		}
	}
}
