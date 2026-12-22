# E-Way Bill Bulk Generator & Expiry Guard

Part of **[Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/)** — free, open-source software for micro and small businesses in India and the Philippines.

Explainer: https://sreenivas-sadhu-prabhakara.github.io/e-way-bill-bulk-generator-expiry/

## What it does

A single Go binary with a local web interface that:

- **checks a whole sheet of invoices** for GST e-way bills before anything reaches the portal — GSTIN check character and State code, PIN codes, HSN, document number and date, CGST+SGST vs IGST, the Rule 138 value threshold, Part B requirements;
- **auto-fills PIN-to-PIN distance** from your own distance book, learnt from the bills you record, and stops a distance too far above the recorded lane;
- **writes the bulk file**: one NIC e-way bill API "generate" request body per ready consignment, amounts exact to the paisa;
- **guards every live bill**: countdown to 23:59:59 IST on its last day, the extension window flagged while it is open, bills with no vehicle (Part B) flagged as not movable;
- **checks and writes Part B vehicle updates and validity extensions**, then records them so the guard stays in step;
- **plans consolidated e-way bills (FORM GST EWB-02)** for one truck carrying several consignments, showing the truck's real deadline — the earliest constituent bill.

## Who it's for

Traders, GTA transporters and small manufacturers in India who move consignments above ₹50,000 and today make bills one at a time on the portal.

## The rules it implements

| Rule | Implementation | Default (editable — check current rules) |
|---|---|---|
| CGST Rules 2017, Rule 138(1) — threshold | Consignment value (taxable + GST + cess) must *exceed* the threshold; "generate anyway" for movements that need a bill at any value | ₹50,000 |
| Rule 138(10) — validity | One day per 200 km or part (ordinary cargo); per 20 km for over-dimensional cargo / multimodal with ship | 200 km / 20 km |
| Explanation to Rule 138(10) | A day ends at midnight of the day after validity starts; validity starts at the first Part B entry | fixed |
| Rule 138(3) proviso — Part B blank | Intra-State movement up to the limit to/from a transporter's place may go without a vehicle (shown as a warning to confirm) | 50 km |
| Validity extension (portal) | Only within the window around expiry; new validity from remaining distance; capped by a total life limit | 8 h before / 8 h after; 360 days |
| Part B vehicle update | Reason codes (break down, transhipment, others + remarks); refused on an expired or closed bill; validity unchanged | NIC codes |
| Consolidated e-way bill, FORM GST EWB-02 | ≥2 bills, same conveyance; each checked against trip start and estimated last drop | — |
| Portal distance limits | ≤10% above the PIN-to-PIN figure; ≤100 km for the same PIN; ≤4,000 km | 10% / 100 / 4,000 |
| Document age (portal) | Refuses documents older than the limit | 180 days |
| E-way bill number: 12 digits up to 31 December 2026, 14 proposed from 1 January 2027 ([GSTN advisory 687, 4 November 2026](https://www.caalley.com/gst26/gst_advisory1104.pdf)) | Both lengths accepted on any date, because older bills can still be running; any other length is questioned and recorded once confirmed (`EWBNoLengths` in `internal/ewb/gstin.go`) | 12 or 14 |
| GST rates of 12% and 28% ended for almost all goods on 22 September 2025, Notification 9/2025-Central Tax (Rate) ([summary](https://www.simpletaxindia.net/2026/12/next-gen-gst-20-december-2026-process.html)); 28% stayed on pan masala and tobacco up to 31 January 2026 ([28% list](https://www.aaptaxlaw.com/gst-online/28-percent-gst-items-goods-with-28-gst-rate-in-india-materials-28-slab.html)) | Warns, by document date, on a line that still carries one of them; never blocks (`endedGSTRates` in `internal/ewb/consignment.go`) | warning only |
| Steel utensils, HSN 7323: 5% since 22 September 2025, 12% before ([entries quoted](https://taxclue.in/hsn-code/7323)) | Used only in the made-up worked example; the tool does not look rates up by HSN | — |

Every editable figure lives in `internal/ewb/params.go`, is shown in **Settings & rules**, and can be changed there.

## Install and run

Go 1.25+, standard library only.

```sh
go build -o e-way-bill-bulk-generator-expiry .
./e-way-bill-bulk-generator-expiry                       # http://127.0.0.1:8080/
./e-way-bill-bulk-generator-expiry -addr 127.0.0.1:8147 -data ~/ewb.json
go test ./...
```

Set your GSTIN under **Settings & rules**, download the blank sheet under **Consignments & bulk file** (columns listed in `internal/ewb/csv.go`), fill it, import it, fix anything red, download the bulk file, submit it through your GSP or API client, then record the returned bill numbers. Data is one JSON file (`-data`), written atomically with owner-only permissions.

Layout: `main.go` (flags), `server.go` (JSON API + embedded `web/`), `store.go` (atomic JSON file), `internal/ewb/` (all rules, pure and tested), `docs/` (Pages explainer).

## Scope and accuracy

- **No credentials, no network.** The catalog idea was to wrap the taxpayer's own NIC EWB API credentials. Direct NIC API access needs GSP or direct-API registration, whitelisted IPs and an encrypted session; holding that password in a free local tool is a liability, and Open MSME tools make no outbound calls. So the tool prepares and validates the request bodies, and your GSP's client or your own registered client submits them. Bill numbers come back into the tool by typing them in (or the portal's "valid upto" if you want it to override the computed figure).
- **API field layout** follows the NIC e-way bill API documentation as published (generate, update Part B, extend validity, consolidated). Confirm against the current schema before wiring it into a client. The bulk file is a list of API request bodies, not the portal's offline-utility upload format.
- **The 14-digit number** is worded as "proposed" in the advisory. No notice that it has gone live, or been put off, was found up to 22 December 2026.
- **Distances** come only from your own book; the tool has no map and never estimates.
- **Not decided for you:** whether a below-threshold movement still needs a bill (job work, handicrafts, State rules), State-specific intra-State thresholds, e-invoice (IRN) based generation, multi-vehicle movement, rejection by the other party, or penalties.
- **Extension arithmetic** (new validity counted from the extension moment, by remaining distance) follows how the portal computes it in practice; the window and life limit are portal limits that have changed before — they are editable.
- Not legal advice. The notified rule wins over any default here.

## Licence

MIT — see [LICENSE](LICENSE).
