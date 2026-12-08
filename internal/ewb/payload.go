package ewb

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"
)

// The request bodies below follow the field names of the NIC e-way bill API
// (generate, update Part B, extend validity, generate consolidated). The tool
// never sends them: an API client — your GSP's, or your own registered one —
// signs, encrypts and submits them with your credentials. Check them against
// the current NIC schema before wiring them into a client.

// GenItem is one line of itemList in a generate request.
type GenItem struct {
	ProductName   string      `json:"productName"`
	ProductDesc   string      `json:"productDesc"`
	HsnCode       json.Number `json:"hsnCode"`
	Quantity      json.Number `json:"quantity"`
	QtyUnit       string      `json:"qtyUnit"`
	CgstRate      json.Number `json:"cgstRate"`
	SgstRate      json.Number `json:"sgstRate"`
	IgstRate      json.Number `json:"igstRate"`
	CessRate      json.Number `json:"cessRate"`
	TaxableAmount json.Number `json:"taxableAmount"`
}

// GenRequest is the body of a generate e-way bill request.
type GenRequest struct {
	SupplyType       string      `json:"supplyType"`
	SubSupplyType    string      `json:"subSupplyType"`
	SubSupplyDesc    string      `json:"subSupplyDesc"`
	DocType          string      `json:"docType"`
	DocNo            string      `json:"docNo"`
	DocDate          string      `json:"docDate"`
	FromGstin        string      `json:"fromGstin"`
	FromTrdName      string      `json:"fromTrdName"`
	FromAddr1        string      `json:"fromAddr1"`
	FromAddr2        string      `json:"fromAddr2"`
	FromPlace        string      `json:"fromPlace"`
	FromPincode      json.Number `json:"fromPincode"`
	ActFromStateCode int         `json:"actFromStateCode"`
	FromStateCode    int         `json:"fromStateCode"`
	ToGstin          string      `json:"toGstin"`
	ToTrdName        string      `json:"toTrdName"`
	ToAddr1          string      `json:"toAddr1"`
	ToAddr2          string      `json:"toAddr2"`
	ToPlace          string      `json:"toPlace"`
	ToPincode        json.Number `json:"toPincode"`
	ActToStateCode   int         `json:"actToStateCode"`
	ToStateCode      int         `json:"toStateCode"`
	TransactionType  int         `json:"transactionType"`
	OtherValue       json.Number `json:"otherValue"`
	TotalValue       json.Number `json:"totalValue"`
	CgstValue        json.Number `json:"cgstValue"`
	SgstValue        json.Number `json:"sgstValue"`
	IgstValue        json.Number `json:"igstValue"`
	CessValue        json.Number `json:"cessValue"`
	TotInvValue      json.Number `json:"totInvValue"`
	TransporterID    string      `json:"transporterId"`
	TransporterName  string      `json:"transporterName"`
	TransDocNo       string      `json:"transDocNo"`
	TransMode        string      `json:"transMode"`
	TransDistance    string      `json:"transDistance"`
	TransDocDate     string      `json:"transDocDate"`
	VehicleNo        string      `json:"vehicleNo"`
	VehicleType      string      `json:"vehicleType"`
	ItemList         []GenItem   `json:"itemList"`
}

// PortalDate turns YYYY-MM-DD into the DD/MM/YYYY the NIC system uses, and
// leaves an empty date empty.
func PortalDate(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	t, err := ParseDay(raw)
	if err != nil {
		return raw
	}
	return t.Format("02/01/2006")
}

func numOr(s, fallback string) json.Number {
	s = strings.TrimSpace(s)
	if _, err := strconv.ParseFloat(s, 64); err != nil || s == "" {
		return json.Number(fallback)
	}
	return json.Number(s)
}

// BuildGenRequest shapes a checked consignment into a generate request.
// distanceKm is the resolved distance from CheckConsignment.
func BuildGenRequest(c Consignment, distanceKm int) GenRequest {
	t := c.Totals()
	mode, vehicleType := "", ""
	vehicle := NormaliseID(c.VehicleNo)
	if c.TransMode != 0 {
		mode = strconv.Itoa(c.TransMode)
	}
	if c.TransMode == 1 && vehicle != "" {
		vehicleType = "R"
		if c.ODC {
			vehicleType = "O"
		}
	}
	r := GenRequest{
		SupplyType: c.SupplyType, SubSupplyType: strconv.Itoa(c.SubSupplyType), SubSupplyDesc: c.SubSupplyDesc,
		DocType: c.DocType, DocNo: c.DocNo, DocDate: PortalDate(c.DocDate),
		FromGstin: NormaliseID(c.From.GSTIN), FromTrdName: c.From.Name, FromAddr1: c.From.Addr1, FromAddr2: c.From.Addr2,
		FromPlace: c.From.Place, FromPincode: numOr(c.From.PIN, "0"), ActFromStateCode: c.From.actual(), FromStateCode: c.From.State,
		ToGstin: NormaliseID(c.To.GSTIN), ToTrdName: c.To.Name, ToAddr1: c.To.Addr1, ToAddr2: c.To.Addr2,
		ToPlace: c.To.Place, ToPincode: numOr(c.To.PIN, "0"), ActToStateCode: c.To.actual(), ToStateCode: c.To.State,
		TransactionType: c.TransactionType,
		OtherValue:      t.Other.Number(), TotalValue: t.Taxable.Number(),
		CgstValue: t.CGST.Number(), SgstValue: t.SGST.Number(), IgstValue: t.IGST.Number(), CessValue: t.Cess.Number(),
		TotInvValue:   t.Invoice.Number(),
		TransporterID: NormaliseID(c.TransporterID), TransporterName: c.TransporterName,
		TransDocNo: c.TransDocNo, TransMode: mode, TransDistance: strconv.Itoa(distanceKm),
		TransDocDate: PortalDate(c.TransDocDate), VehicleNo: vehicle, VehicleType: vehicleType,
		ItemList: []GenItem{},
	}
	for _, it := range c.Items {
		g := GenItem{ProductName: it.Product, ProductDesc: it.Desc, HsnCode: numOr(it.HSN, "0"),
			Quantity: numOr(it.Qty, "0"), QtyUnit: strings.ToUpper(strings.TrimSpace(it.Unit)),
			CgstRate: json.Number("0"), SgstRate: json.Number("0"), IgstRate: json.Number("0"),
			CessRate: it.CessRate.Number(), TaxableAmount: it.Taxable.Number()}
		if c.Intra() {
			half := it.GSTRate / 2
			g.CgstRate, g.SgstRate = half.Number(), (it.GSTRate - half).Number()
		} else {
			g.IgstRate = it.GSTRate.Number()
		}
		r.ItemList = append(r.ItemList, g)
	}
	return r
}

// Batch is the bulk file: every ready consignment's request, in one array,
// with the document numbers alongside so the returned bill numbers can be
// matched back.
type Batch struct {
	GeneratedBy string       `json:"generatedBy"`
	UserGstin   string       `json:"userGstin"`
	PreparedAt  string       `json:"preparedAt"`
	Count       int          `json:"count"`
	BillLists   []GenRequest `json:"billLists"`
}

// VehicleUpdateRequest is the body of an update Part B request.
type VehicleUpdateRequest struct {
	EwbNo        json.Number `json:"ewbNo"`
	VehicleNo    string      `json:"vehicleNo"`
	FromPlace    string      `json:"fromPlace"`
	FromState    int         `json:"fromState"`
	ReasonCode   string      `json:"reasonCode"`
	ReasonRem    string      `json:"reasonRem"`
	TransDocNo   string      `json:"transDocNo"`
	TransDocDate string      `json:"transDocDate"`
	TransMode    string      `json:"transMode"`
}

// BuildVehicleUpdate shapes a Part B entry into an update request.
func BuildVehicleUpdate(ewbNo string, u PartB) VehicleUpdateRequest {
	return VehicleUpdateRequest{EwbNo: json.Number(ewbNo), VehicleNo: NormaliseID(u.VehicleNo),
		FromPlace: u.FromPlace, FromState: u.FromState, ReasonCode: strconv.Itoa(u.Reason),
		ReasonRem: u.Remarks, TransDocNo: u.TransDocNo, TransDocDate: PortalDate(u.TransDocDt),
		TransMode: strconv.Itoa(u.TransMode)}
}

// ExtendRequest is the body of an extend validity request.
type ExtendRequest struct {
	EwbNo             json.Number `json:"ewbNo"`
	VehicleNo         string      `json:"vehicleNo"`
	FromPlace         string      `json:"fromPlace"`
	FromState         int         `json:"fromState"`
	FromPincode       json.Number `json:"fromPincode"`
	RemainingDistance int         `json:"remainingDistance"`
	TransMode         string      `json:"transMode"`
	ExtnRsnCode       int         `json:"extnRsnCode"`
	ExtnRemarks       string      `json:"extnRemarks"`
	ConsignmentStatus string      `json:"consignmentStatus"`
}

// BuildExtend shapes an extension of bill b into a request. The goods are
// reported as in movement on the vehicle currently on the bill.
func BuildExtend(b Bill, e Extension) ExtendRequest {
	mode := "1"
	if n := len(b.PartBs); n > 0 {
		mode = strconv.Itoa(b.PartBs[n-1].TransMode)
	}
	return ExtendRequest{EwbNo: json.Number(b.EWBNo), VehicleNo: b.Vehicle(), FromPlace: e.FromPlace,
		FromState: e.FromState, FromPincode: numOr(e.FromPIN, "0"), RemainingDistance: e.RemainingKm,
		TransMode: mode, ExtnRsnCode: e.Reason, ExtnRemarks: e.Remarks, ConsignmentStatus: "M"}
}

// ConsolidatedRequest is the body of a generate consolidated e-way bill
// request (FORM GST EWB-02).
type ConsolidatedRequest struct {
	FromPlace         string       `json:"fromPlace"`
	FromState         int          `json:"fromState"`
	VehicleNo         string       `json:"vehicleNo"`
	TransMode         string       `json:"transMode"`
	TransDocNo        string       `json:"transDocNo"`
	TransDocDate      string       `json:"transDocDate"`
	TripSheetEwbBills []TripSheetN `json:"tripSheetEwbBills"`
}

// TripSheetN is one constituent bill number.
type TripSheetN struct {
	EwbNo json.Number `json:"ewbNo"`
}

// BuildConsolidated shapes a trip plan into a consolidated request.
func BuildConsolidated(t TripPlan) ConsolidatedRequest {
	r := ConsolidatedRequest{FromPlace: t.FromPlace, FromState: t.FromState, VehicleNo: NormaliseID(t.VehicleNo),
		TransMode: strconv.Itoa(t.TransMode), TransDocNo: t.TransDocNo, TransDocDate: PortalDate(t.TransDocDt),
		TripSheetEwbBills: []TripSheetN{}}
	for _, no := range t.EWBs {
		r.TripSheetEwbBills = append(r.TripSheetEwbBills, TripSheetN{EwbNo: json.Number(strings.TrimSpace(no))})
	}
	return r
}

// FormatIST is how times appear in files the tool writes.
func FormatIST(t time.Time) string { return t.In(IST).Format("2006-01-02 15:04") }
