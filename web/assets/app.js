/* E-way bill bulk generator & expiry guard — the local interface.
 *
 * Every rule lives in the Go package behind /api; this file reads the answers
 * and draws them. Amounts are sent as the strings the owner typed and turned
 * into paise in Go, so no currency arithmetic happens here. Everything goes
 * into the page with textContent, never innerHTML: a consignee name is
 * whatever was in the sheet. */
(function () {
  "use strict";

  /* ---------- helpers ---------- */

  function byId(id) { return document.getElementById(id); }
  function el(tag, className, text) {
    var n = document.createElement(tag);
    if (className) n.className = className;
    if (text !== undefined && text !== null) n.textContent = String(text);
    return n;
  }
  function clear(n) { while (n.firstChild) n.removeChild(n.firstChild); }
  function flash(msg, level) {
    var box = byId("flash");
    box.textContent = msg || "";
    if (level) box.setAttribute("data-level", level); else box.removeAttribute("data-level");
    box.hidden = !msg;
  }
  function fail(err) { flash(err && err.message ? err.message : String(err), "bad"); }

  function api(method, path, body, raw) {
    var opts = { method: method, headers: {} };
    if (body !== undefined) {
      opts.headers["Content-Type"] = raw ? "text/csv" : "application/json";
      opts.body = raw ? body : JSON.stringify(body);
    }
    return fetch(path, opts).then(function (res) {
      return res.json().then(function (payload) {
        if (!res.ok) throw new Error((payload && payload.error) || ("the tool returned " + res.status));
        return payload;
      });
    });
  }

  function pad(n) { return (n < 10 ? "0" : "") + n; }
  var MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];
  // Times come from Go with their offset; show them in IST whatever the
  // browser's own zone, by shifting the instant and reading the UTC fields.
  function istParts(s) {
    if (!s || s.indexOf("0001-01-01") === 0) return null;
    var d = new Date(new Date(s).getTime() + 19800000);
    if (isNaN(d.getTime())) return null;
    return d;
  }
  function fmtShort(s) {
    var d = istParts(s);
    if (!d) return "—";
    return pad(d.getUTCDate()) + " " + MONTHS[d.getUTCMonth()] + " " + pad(d.getUTCHours()) + ":" + pad(d.getUTCMinutes());
  }
  function fmtTime(s) {
    var d = istParts(s);
    if (!d) return "—";
    return pad(d.getUTCDate()) + " " + MONTHS[d.getUTCMonth()] + " " + d.getUTCFullYear() + " " + pad(d.getUTCHours()) + ":" + pad(d.getUTCMinutes());
  }
  function localInput(s) {
    var d = istParts(s);
    if (!d) return "";
    return d.getUTCFullYear() + "-" + pad(d.getUTCMonth() + 1) + "-" + pad(d.getUTCDate()) + "T" + pad(d.getUTCHours()) + ":" + pad(d.getUTCMinutes());
  }
  function rupees(paise) {
    var neg = paise < 0, p = Math.abs(paise);
    var whole = String(Math.floor(p / 100)), frac = pad(p % 100);
    // Indian grouping: last three digits, then pairs.
    var head = whole.slice(0, -3), tail = whole.slice(-3);
    if (head) tail = head.replace(/\B(?=(\d{2})+(?!\d))/g, ",") + "," + tail;
    return (neg ? "-" : "") + tail + "." + frac;
  }
  function duration(minutes) {
    var m = Math.abs(minutes), d = Math.floor(m / 1440), h = Math.floor((m % 1440) / 60), mm = m % 60;
    var s = (d ? d + "d " : "") + h + "h " + pad(mm) + "m";
    return minutes < 0 ? "−" + s + " ago" : s;
  }
  function options(select, list, blankLabel) {
    var keep = select.value;
    clear(select);
    if (blankLabel !== undefined) {
      var o = el("option", null, blankLabel); o.value = ""; select.appendChild(o);
    }
    list.forEach(function (c) {
      var opt = el("option", null, c.code + " · " + c.label);
      opt.value = c.code;
      select.appendChild(opt);
    });
    if (keep) select.value = keep;
  }
  function val(id) { return byId(id).value.trim(); }
  function num(id) { var v = parseInt(byId(id).value, 10); return isNaN(v) ? 0 : v; }
  function showJSON(container, title, obj) {
    container.appendChild(el("h3", "sub", title));
    container.appendChild(el("pre", "payload", JSON.stringify(obj, null, 2)));
  }

  var STATUS = {
    "expired": ["red", "Expired"], "extend-now": ["red", "Extend now"], "no-part-b": ["amber", "No vehicle"],
    "expiring": ["amber", "Expiring"], "valid": ["green", "Valid"], "closed": ["", "Closed"]
  };

  /* ---------- state ---------- */

  var state = null;
  var firstLoad = true;

  function load() {
    return api("GET", "api/state").then(function (s) {
      state = s;
      byId("data-file").textContent = s.dataFile.split(/[\\/]/).pop();
      byId("data-file").title = "Your register: " + s.dataFile;
      byId("now").textContent = s.now;
      document.querySelectorAll(".p-km").forEach(function (n) { n.textContent = s.params.kmPerDay; });
      document.querySelectorAll(".p-before").forEach(function (n) { n.textContent = s.params.extendBeforeHours; });
      document.querySelectorAll(".p-after").forEach(function (n) { n.textContent = s.params.extendAfterHours; });
      document.querySelectorAll(".p-tol").forEach(function (n) { n.textContent = s.params.distanceTolerancePct; });
      if (firstLoad) { fillCodes(); fillSettings(); resetConsignmentForm(); firstLoad = false; }
      renderGuard(); renderDrafts(); renderLanes(); renderBillPickers();
    }).catch(fail);
  }

  function fillCodes() {
    var c = state.codes;
    document.querySelectorAll("select.states").forEach(function (s) {
      options(s, c.states, s.classList.contains("opt") ? "Same" : "Choose");
    });
    options(byId("c-sub"), c.subSupply);
    options(byId("c-doctype"), c.docTypes);
    options(byId("c-txn"), c.transaction);
    options(byId("c-mode"), [{ code: "0", label: "Not yet known" }].concat(c.modes));
    options(byId("v-mode"), c.modes);
    options(byId("t-mode"), c.modes);
    options(byId("v-reason"), c.partB);
    options(byId("x-reason"), c.extension);
  }

  /* ---------- tabs ---------- */

  document.querySelectorAll("[data-tab]").forEach(function (btn) {
    btn.addEventListener("click", function () { showTab(btn.getAttribute("data-tab")); });
  });
  function showTab(name) {
    document.querySelectorAll("[data-tab]").forEach(function (b) {
      b.setAttribute("aria-pressed", b.getAttribute("data-tab") === name ? "true" : "false");
    });
    document.querySelectorAll("section.panel").forEach(function (p) { p.hidden = p.id !== "panel-" + name; });
    if (name === "edit" && !val("c-id") && !val("c-from-gstin") && state && state.settings.ownGstin) {
      setParty("from", { gstin: state.settings.ownGstin, name: state.settings.ownName,
        state: parseInt(state.settings.ownGstin.slice(0, 2), 10) });
    }
    flash("");
  }

  /* ---------- guard ---------- */

  function count(box, n, label, tone) {
    var c = el("div", "c " + tone);
    c.appendChild(el("div", "n", n));
    c.appendChild(el("div", "l", label));
    box.appendChild(c);
  }

  function renderGuard() {
    var counts = byId("guard-counts"), body = byId("guard-table").querySelector("tbody");
    clear(counts); clear(body);
    var k = state.counts || {};
    count(counts, (k["expired"] || 0) + (k["extend-now"] || 0), "Expired / extend now", "red");
    count(counts, (k["no-part-b"] || 0) + (k["expiring"] || 0), "No vehicle / expiring", "amber");
    count(counts, k["valid"] || 0, "Valid", "green");
    count(counts, k["closed"] || 0, "Closed", "grey");
    byId("guard-empty").hidden = state.board.length > 0;
    state.board.forEach(function (r) {
      var tr = el("tr", r.status === "expired" ? "gone" : "");
      var st = STATUS[r.status] || ["", r.status];
      var td = el("td"); td.appendChild(el("span", "chip " + st[0], st[1])); tr.appendChild(td);
      td = el("td", "mono", r.ewbNo); td.appendChild(el("span", "sub2", r.docNo)); tr.appendChild(td);
      tr.appendChild(el("td", null, r.toName));
      td = el("td", "mono", r.vehicle || "—"); td.appendChild(el("span", "sub2", r.distanceKm + " km" + (r.extensions ? " · extended ×" + r.extensions : ""))); tr.appendChild(td);
      td = el("td", "when", fmtTime(r.validUntil));
      if (r.windowOpens) td.appendChild(el("span", "sub2", "extend " + fmtShort(r.windowOpens) + " – " + fmtShort(r.windowCloses)));
      tr.appendChild(td);
      tr.appendChild(el("td", "num countdown " + st[0], r.validUntil && r.status !== "closed" ? duration(r.minutesLeft) : "—"));
      tr.appendChild(el("td", null, r.advice));
      var acts = el("td", "acts");
      if (r.status !== "closed") {
        acts.appendChild(button("Vehicle / extend", function () { openVehicle(r.ewbNo); }));
        acts.appendChild(button("Delivered", function () { closeBill(r.ewbNo, "delivered"); }));
        acts.appendChild(button("Cancelled", function () { closeBill(r.ewbNo, "cancelled"); }, "danger"));
      } else {
        acts.appendChild(button("Reopen", function () { closeBill(r.ewbNo, "reopen"); }));
      }
      tr.appendChild(acts);
      body.appendChild(tr);
    });
    labelCells(byId("guard-table"));
  }

  // On a phone each row is stacked, so every cell carries its column's name.
  function labelCells(table) {
    var heads = table.tHead.rows[0].cells;
    Array.prototype.forEach.call(table.tBodies[0].rows, function (tr) {
      if (tr.cells.length !== heads.length) return; // the record-a-bill row spans the table
      Array.prototype.forEach.call(tr.cells, function (c, i) { if (heads[i].textContent) c.setAttribute("data-label", heads[i].textContent); });
    });
  }

  function button(label, fn, cls) {
    var b = el("button", cls || "", label);
    b.type = "button";
    b.addEventListener("click", fn);
    return b;
  }

  function closeBill(no, how) {
    api("POST", "api/close", { ewbNo: no, how: how }).then(function () {
      flash("Bill " + no + (how === "reopen" ? " reopened." : " marked " + how + "."), "ok");
      return load();
    }).catch(fail);
  }

  byId("guard-refresh").addEventListener("click", load);
  setInterval(load, 60000);

  /* ---------- drafts ---------- */

  function renderDrafts() {
    var counts = byId("draft-counts"), body = byId("draft-table").querySelector("tbody");
    clear(counts); clear(body);
    var checks = {};
    state.checks.forEach(function (c) { checks[c.id] = c; });
    var ready = 0, blocked = 0, billed = 0, below = 0;
    state.consignments.forEach(function (c) {
      var chk = checks[c.id];
      if (c.ewbNo) billed++; else if (chk.ready) ready++; else if (!chk.needsEwb) below++; else blocked++;
      var tr = el("tr");
      var td = el("td");
      var box = el("input"); box.type = "checkbox"; box.className = "pick"; box.value = c.id; box.disabled = !chk.ready;
      box.setAttribute("aria-label", "Include " + c.docNo);
      td.appendChild(box); tr.appendChild(td);
      td = el("td", "mono", c.docType + " " + c.docNo); td.appendChild(el("span", "sub2", c.docDate)); tr.appendChild(td);
      td = el("td", null, c.to.name || c.to.gstin); td.appendChild(el("span", "sub2", c.to.place + " " + c.to.pin)); tr.appendChild(td);
      td = el("td", "num", rupees(chk.totals.invoice)); td.appendChild(el("span", "sub2", chk.totals.interState ? "IGST" : "CGST+SGST")); tr.appendChild(td);
      td = el("td", "num", chk.distanceKm || "—"); td.appendChild(el("span", "sub2", chk.distanceSource)); tr.appendChild(td);
      tr.appendChild(el("td", "num", chk.distanceKm ? chk.validityDays : "—"));
      td = el("td");
      if (c.ewbNo) td.appendChild(el("span", "chip", "EWB " + c.ewbNo));
      else if (chk.ready) td.appendChild(el("span", "chip green", chk.partAOnly ? "Ready · Part A only" : "Ready"));
      else if (!chk.needsEwb) td.appendChild(el("span", "chip", "Below threshold"));
      else td.appendChild(el("span", "chip red", "Fix first"));
      if (chk.issues.length) {
        var ul = el("ul", "issues");
        chk.issues.forEach(function (is) { ul.appendChild(el("li", is.level, is.msg)); });
        td.appendChild(ul);
      }
      tr.appendChild(td);
      var acts = el("td", "acts");
      if (!c.ewbNo) {
        acts.appendChild(button("Edit", function () { editConsignment(c); }));
        acts.appendChild(button("Delete", function () {
          api("DELETE", "api/consignment?id=" + encodeURIComponent(c.id)).then(load).catch(fail);
        }, "danger"));
      }
      tr.appendChild(acts);
      body.appendChild(tr);
      if (chk.ready) {
        var rec = el("tr", "recordrow"), cell = el("td");
        cell.colSpan = 8;
        cell.appendChild(recordForm(c));
        rec.appendChild(cell);
        body.appendChild(rec);
      }
    });
    count(counts, ready, "Ready for a bill", "green");
    count(counts, blocked, "Need fixing", "red");
    count(counts, below, "Below threshold", "grey");
    count(counts, billed, "Billed", "grey");
    byId("draft-empty").hidden = state.consignments.length > 0;
    byId("draft-all").checked = false;
    labelCells(byId("draft-table"));
  }

  function recordForm(c) {
    var wrap = el("div", "inline-record");
    function field(label, input) {
      var f = el("div", "field"); var l = el("label", null, label); f.appendChild(l); f.appendChild(input); return f;
    }
    var no = el("input"); no.type = "text"; no.inputMode = "numeric"; no.placeholder = state.ewbNoLengths.join(" or ") + " digits";
    var at = el("input"); at.type = "datetime-local"; at.value = localInput(new Date().toISOString());
    var until = el("input"); until.type = "datetime-local";
    wrap.appendChild(el("span", "lead", "Generated? Record " + c.docNo + ":"));
    wrap.appendChild(field("E-way bill no.", no));
    wrap.appendChild(field("Generated at", at));
    wrap.appendChild(field("Valid until (optional)", until));
    var b = button("Record bill", function () {
      var n = no.value.trim();
      // Another length is only questioned, never refused: the format may change again.
      var odd = /^[0-9]+$/.test(n) && state.ewbNoLengths.indexOf(n.length) < 0;
      if (odd && !window.confirm(n + " has " + n.length + " digits. An e-way bill number has " + state.ewbNoLengths.join(" or ") +
        ". A recorded number cannot be changed. Record it as it is?")) return;
      api("POST", "api/bill", { consignmentId: c.id, ewbNo: n, generatedAt: at.value, validUntil: until.value, oddLength: odd })
        .then(function (bill) { flash("Bill " + bill.ewbNo + " is on the guard.", "ok"); return load(); })
        .catch(fail);
    });
    var f = el("div", "field"); f.appendChild(el("label", null, " ")); f.appendChild(b); wrap.appendChild(f);
    return wrap;
  }

  byId("draft-all").addEventListener("change", function (e) {
    document.querySelectorAll("#draft-table input.pick").forEach(function (b) { if (!b.disabled) b.checked = e.target.checked; });
  });

  byId("batch-download").addEventListener("click", function () {
    var ids = [];
    document.querySelectorAll("#draft-table input.pick:checked").forEach(function (b) { ids.push(b.value); });
    var path = "api/batch.json" + (ids.length ? "?ids=" + encodeURIComponent(ids.join(",")) : "");
    // Check first so an error shows here rather than as a downloaded error file.
    fetch(path).then(function (res) {
      if (!res.ok) return res.json().then(function (p) { throw new Error(p.error); });
      return res.blob().then(function (blob) {
        var a = el("a"); a.href = URL.createObjectURL(blob);
        var name = /filename="([^"]+)"/.exec(res.headers.get("Content-Disposition") || "");
        a.download = name ? name[1] : "ewb-batch.ewb.json";
        document.body.appendChild(a); a.click(); a.remove();
        setTimeout(function () { URL.revokeObjectURL(a.href); }, 1000);
        flash("Bulk file downloaded" + (ids.length ? " for " + ids.length + " consignment(s)." : " for every ready consignment."), "ok");
      });
    }).catch(fail);
  });

  byId("import-file").addEventListener("change", function (e) {
    var file = e.target.files[0];
    if (!file) return;
    file.text().then(function (text) { return api("POST", "api/consignments.csv", text, true); }).then(function (res) {
      flash("Imported " + res.imported + " consignment(s)." + (res.warnings.length ? " Skipped: " + res.warnings.join("; ") : ""), res.warnings.length ? "bad" : "ok");
      e.target.value = "";
      return load();
    }).catch(fail);
  });

  /* ---------- consignment form ---------- */

  function itemRow(it) {
    it = it || {};
    var row = el("div", "itemrow");
    [["product", "Product", "text"], ["hsn", "HSN", "text"], ["qty", "Qty", "text"], ["unit", "Unit", "text"],
      ["taxable", "Taxable ₹", "text"], ["gstRate", "GST %", "text"], ["cessRate", "Cess %", "text"]].forEach(function (f) {
      var wrap = el("div", "field");
      var lab = el("label", null, f[1]);
      var input = el("input"); input.type = f[2]; input.setAttribute("data-k", f[0]);
      input.value = it[f[0]] === undefined ? "" : it[f[0]];
      if (f[0] === "taxable" || f[0] === "gstRate" || f[0] === "cessRate") input.inputMode = "decimal";
      lab.appendChild(input); wrap.appendChild(lab); row.appendChild(wrap);
    });
    var del = button("Remove", function () { row.remove(); });
    del.className = "mini";
    row.appendChild(del);
    byId("c-items").appendChild(row);
  }
  byId("c-add-item").addEventListener("click", function () { itemRow(); });

  function rateText(r) {
    // r is thousandths of a per cent; build the decimal by string, not division.
    var s = String(r), whole = s.length > 3 ? s.slice(0, -3) : "0", frac = ("000" + s).slice(-3).replace(/0+$/, "");
    return frac ? whole + "." + frac : whole;
  }
  function paiseText(p) { return p ? rupees(p).replace(/,/g, "") : ""; }

  var PARTY = ["gstin", "name", "addr1", "place", "pin"];
  function setParty(prefix, p) {
    PARTY.forEach(function (k) { byId("c-" + prefix + "-" + k).value = p[k] || ""; });
    byId("c-" + prefix + "-state").value = p.state ? String(p.state) : "";
    byId("c-" + prefix + "-act").value = p.actualState ? String(p.actualState) : "";
  }
  function getParty(prefix) {
    var p = {};
    PARTY.forEach(function (k) { p[k] = val("c-" + prefix + "-" + k); });
    p.addr2 = "";
    p.state = num("c-" + prefix + "-state");
    p.actualState = num("c-" + prefix + "-act");
    return p;
  }

  function resetConsignmentForm() {
    byId("c-form").reset();
    byId("c-id").value = "";
    byId("c-docdate").value = state.now.slice(0, 10);
    setParty("from", { gstin: state.settings.ownGstin, name: state.settings.ownName,
      state: state.settings.ownGstin ? parseInt(state.settings.ownGstin.slice(0, 2), 10) : 0 });
    setParty("to", {});
    clear(byId("c-items")); itemRow();
    clear(byId("c-result"));
  }
  byId("c-new").addEventListener("click", resetConsignmentForm);

  function editConsignment(c) {
    resetConsignmentForm();
    byId("c-id").value = c.id;
    byId("c-supply").value = c.supplyType; byId("c-sub").value = String(c.subSupplyType);
    byId("c-doctype").value = c.docType; byId("c-txn").value = String(c.transactionType);
    byId("c-docno").value = c.docNo; byId("c-docdate").value = c.docDate; byId("c-subdesc").value = c.subSupplyDesc;
    setParty("from", c.from); setParty("to", c.to);
    clear(byId("c-items"));
    c.items.forEach(function (it) {
      itemRow({ product: it.product, hsn: it.hsn, qty: it.qty, unit: it.unit, taxable: paiseText(it.taxable),
        gstRate: rateText(it.gstRate), cessRate: it.cessRate ? rateText(it.cessRate) : "" });
    });
    if (!c.items.length) itemRow();
    byId("c-other").value = paiseText(c.otherValue);
    byId("c-mode").value = String(c.transMode); byId("c-vehicle").value = c.vehicleNo;
    byId("c-tdocno").value = c.transDocNo; byId("c-tdocdate").value = c.transDocDate;
    byId("c-trid").value = c.transporterId; byId("c-trname").value = c.transporterName;
    byId("c-km").value = c.distanceKm || ""; byId("c-odc").checked = c.odc; byId("c-force").checked = c.force;
    showTab("edit");
  }

  byId("c-form").addEventListener("submit", function (e) {
    e.preventDefault();
    var items = [];
    byId("c-items").querySelectorAll(".itemrow").forEach(function (row) {
      var it = { desc: "" };
      row.querySelectorAll("input[data-k]").forEach(function (i) { it[i.getAttribute("data-k")] = i.value.trim(); });
      items.push(it);
    });
    var body = {
      id: val("c-id"), supplyType: val("c-supply"), subSupplyType: num("c-sub"), subSupplyDesc: val("c-subdesc"),
      docType: val("c-doctype"), docNo: val("c-docno"), docDate: val("c-docdate"), transactionType: num("c-txn"),
      from: getParty("from"), to: getParty("to"), items: items, otherValue: val("c-other"),
      transMode: num("c-mode"), transporterId: val("c-trid"), transporterName: val("c-trname"),
      transDocNo: val("c-tdocno"), transDocDate: val("c-tdocdate"), vehicleNo: val("c-vehicle"),
      odc: byId("c-odc").checked, distanceKm: num("c-km"), force: byId("c-force").checked, ewbNo: ""
    };
    api("PUT", "api/consignment", body).then(function (res) {
      byId("c-id").value = res.consignment.id;
      var out = byId("c-result"); clear(out);
      var chk = res.check, t = chk.totals;
      var box = el("div", "result-primary");
      box.appendChild(el("div", "k", chk.ready ? "Ready for an e-way bill" : (chk.needsEwb ? "Saved — fix the red items first" : "Saved — below the threshold")));
      box.appendChild(el("div", "v", "₹ " + rupees(t.invoice)));
      box.appendChild(el("div", "sub", "Taxable ₹" + rupees(t.taxable) + (t.interState ? " · IGST ₹" + rupees(t.igst) : " · CGST ₹" + rupees(t.cgst) + " · SGST ₹" + rupees(t.sgst)) +
        (t.cess ? " · cess ₹" + rupees(t.cess) : "") + (chk.distanceKm ? " · " + chk.distanceKm + " km (" + chk.distanceSource + ") · valid " + chk.validityDays + " day(s)" : "")));
      out.appendChild(box);
      if (chk.issues.length) {
        var ul = el("ul", "issues");
        chk.issues.forEach(function (is) { ul.appendChild(el("li", is.level, is.msg)); });
        out.appendChild(ul);
      }
      flash("Saved " + res.consignment.docType + " " + res.consignment.docNo + ".", "ok");
      return load();
    }).catch(fail);
  });

  /* ---------- vehicle & extension ---------- */

  function renderBillPickers() {
    var pick = byId("v-bill"), keep = pick.value;
    clear(pick);
    var open = state.bills.filter(function (b) { return !b.closed; });
    open.forEach(function (b) {
      var o = el("option", null, b.ewbNo + " · " + b.docNo + " · " + (b.toName || "") + (b.partBs.length ? " · " + b.partBs[b.partBs.length - 1].vehicleNo : " · no vehicle"));
      o.value = b.ewbNo; pick.appendChild(o);
    });
    if (keep) pick.value = keep;
    summariseBill();
    var list = byId("t-bills"), ticked = {};
    list.querySelectorAll("input:checked").forEach(function (i) { ticked[i.value] = true; });
    clear(list);
    open.forEach(function (b) {
      var l = el("label", "check"), i = el("input");
      i.type = "checkbox"; i.value = b.ewbNo; i.checked = !!ticked[b.ewbNo];
      l.appendChild(i); l.appendChild(document.createTextNode(b.ewbNo + " · " + b.docNo + " · " + (b.toName || "")));
      list.appendChild(l);
    });
    if (!open.length) list.appendChild(el("p", "empty", "No open bills."));
  }

  function currentBill() {
    var no = byId("v-bill").value;
    return state.bills.filter(function (b) { return b.ewbNo === no; })[0];
  }

  function summariseBill() {
    var out = byId("v-summary"); clear(out);
    var b = currentBill();
    if (!b) { out.appendChild(el("p", "empty", "No open bills.")); return; }
    var row = state.board.filter(function (r) { return r.ewbNo === b.ewbNo; })[0];
    var st = STATUS[row.status] || ["", row.status];
    var p = el("p", "hint");
    p.appendChild(el("span", "chip " + st[0], st[1]));
    p.appendChild(document.createTextNode(" Valid until " + fmtTime(row.validUntil) + " · " + b.distanceKm + " km · " + row.advice));
    out.appendChild(p);
    var last = b.partBs[b.partBs.length - 1];
    byId("v-reason").value = b.partBs.length ? "1" : "4";
    byId("x-km").value = b.distanceKm;
    if (last) {
      byId("v-mode").value = String(last.transMode);
      byId("v-place").value = last.fromPlace; byId("v-state").value = String(last.fromState);
    } else {
      byId("v-mode").value = "1";
    }
  }
  byId("v-bill").addEventListener("change", summariseBill);

  function openVehicle(no) { byId("v-bill").value = no; summariseBill(); clear(byId("v-out")); showTab("vehicle"); }

  function partB(record) {
    var b = currentBill();
    if (!b) return fail(new Error("no bill chosen"));
    api("POST", "api/partb", { ewbNo: b.ewbNo, at: val("v-at"), vehicleNo: val("v-vehicle"), transMode: num("v-mode"),
      transDocNo: val("v-tdocno"), transDocDate: val("v-tdocdate"), fromPlace: val("v-place"), fromState: num("v-state"),
      reason: num("v-reason"), remarks: val("v-remarks"), record: record }).then(function (res) {
      var out = byId("v-out"); clear(out);
      showJSON(out, "Part B update request", res.payload);
      flash(record ? "Vehicle recorded on " + b.ewbNo + ". Valid until " + fmtTime(res.guard.validUntil) + "." : "Checked. Submit the request, then record it as done.", "ok");
      if (record) return load();
    }).catch(fail);
  }
  byId("v-form").addEventListener("submit", function (e) { e.preventDefault(); partB(false); });
  byId("v-record").addEventListener("click", function () { partB(true); });

  function extend(record) {
    var b = currentBill();
    if (!b) return fail(new Error("no bill chosen"));
    api("POST", "api/extend", { ewbNo: b.ewbNo, at: val("x-at"), remainingKm: num("x-km"), reason: num("x-reason"),
      remarks: val("x-remarks"), fromPlace: val("x-place"), fromPin: val("x-pin"), fromState: num("x-state"), record: record })
      .then(function (res) {
        var out = byId("v-out"); clear(out);
        out.appendChild(el("div", "result-primary")).appendChild(el("div", "v", "New validity: " + fmtTime(res.newValidUntil)));
        showJSON(out, "Extend validity request", res.payload);
        flash(record ? "Extension recorded on " + b.ewbNo + "." : "The window is open. Submit the request, then record it.", "ok");
        if (record) return load();
      }).catch(fail);
  }
  byId("x-form").addEventListener("submit", function (e) { e.preventDefault(); extend(false); });
  byId("x-record").addEventListener("click", function () { extend(true); });

  /* ---------- trip ---------- */

  function trip(record) {
    var ewbs = [];
    byId("t-bills").querySelectorAll("input:checked").forEach(function (i) { ewbs.push(i.value); });
    api("POST", "api/trip", { vehicleNo: val("t-vehicle"), transMode: num("t-mode"), transDocNo: val("t-tdocno"),
      transDocDate: val("t-tdocdate"), fromPlace: val("t-place"), fromState: num("t-state"), start: val("t-start"),
      hours: num("t-hours"), ewbs: ewbs, record: record }).then(function (res) {
      var out = byId("t-out"); clear(out);
      var chk = res.check;
      var box = el("div", "result-primary");
      box.appendChild(el("div", "k", chk.ready ? "Ready for a consolidated bill" : "Not ready"));
      box.appendChild(el("div", "v", chk.deadline ? "Truck deadline " + fmtTime(chk.deadline) : "—"));
      box.appendChild(el("div", "sub", "Estimated last drop " + fmtTime(chk.arrival)));
      out.appendChild(box);
      if (chk.issues.length) {
        var ul = el("ul", "issues");
        chk.issues.forEach(function (m) { ul.appendChild(el("li", "error", m)); });
        out.appendChild(ul);
      }
      var table = el("table", "breakdown board"), tb = el("tbody");
      var hr = el("tr"); ["", "E-way bill", "Consignee", "Valid until", "Note"].forEach(function (h) { hr.appendChild(el("th", null, h)); });
      var th = el("thead"); th.appendChild(hr); table.appendChild(th);
      chk.legs.forEach(function (l) {
        var tr = el("tr"), td = el("td");
        td.appendChild(el("span", "chip " + (l.ok ? (l.note === "valid for the trip" ? "green" : "amber") : "red"), l.ok ? "OK" : "Blocks"));
        tr.appendChild(td);
        td = el("td", "mono", l.ewbNo); td.appendChild(el("span", "sub2", l.docNo)); tr.appendChild(td);
        tr.appendChild(el("td", null, l.toName));
        tr.appendChild(el("td", null, fmtTime(l.validUntil)));
        tr.appendChild(el("td", null, l.note));
        tb.appendChild(tr);
      });
      table.appendChild(tb);
      labelCells(table);
      var wrap = el("div", "tablewrap"); wrap.appendChild(table); out.appendChild(wrap);
      if (chk.ready) showJSON(out, "Consolidated e-way bill request", res.payload);
      if (record) { flash("Trip recorded: every bill now carries " + val("t-vehicle").toUpperCase() + ".", "ok"); return load(); }
      flash("");
    }).catch(fail);
  }
  byId("t-form").addEventListener("submit", function (e) { e.preventDefault(); trip(false); });
  byId("t-record").addEventListener("click", function () { trip(true); });

  /* ---------- lanes ---------- */

  function renderLanes() {
    var body = byId("lane-table").querySelector("tbody");
    clear(body);
    byId("lane-empty").hidden = state.lanes.length > 0;
    state.lanes.forEach(function (l) {
      var tr = el("tr");
      tr.appendChild(el("td", "mono", l.from));
      tr.appendChild(el("td", "mono", l.to));
      tr.appendChild(el("td", "num", l.km));
      tr.appendChild(el("td", "num", Math.max(1, Math.ceil(l.km / state.params.kmPerDay))));
      var td = el("td", "acts");
      td.appendChild(button("Delete", function () {
        api("DELETE", "api/distance?from=" + l.from + "&to=" + l.to).then(load).catch(fail);
      }, "danger"));
      tr.appendChild(td);
      body.appendChild(tr);
    });
    labelCells(byId("lane-table"));
  }
  byId("l-form").addEventListener("submit", function (e) {
    e.preventDefault();
    api("PUT", "api/distance", { from: val("l-from"), to: val("l-to"), km: num("l-km") }).then(function () {
      flash("Lane saved.", "ok"); byId("l-form").reset(); return load();
    }).catch(fail);
  });
  byId("l-file").addEventListener("change", function (e) {
    var file = e.target.files[0];
    if (!file) return;
    file.text().then(function (t) { return api("POST", "api/distances.csv", t, true); }).then(function (res) {
      flash("Imported " + res.imported + " lane(s)." + (res.warnings.length ? " Skipped: " + res.warnings.join("; ") : ""), res.warnings.length ? "bad" : "ok");
      e.target.value = "";
      return load();
    }).catch(fail);
  });

  /* ---------- settings ---------- */

  var PARAMS = [
    ["thresholdPaise", "Value threshold (₹)", "Rule 138(1): ₹50,000; some States differ inside the State", true],
    ["kmPerDay", "Km per day of validity", "Rule 138(10): 200 km", false],
    ["odcKmPerDay", "Km per day, over-dimensional", "Rule 138(10): 20 km", false],
    ["extendBeforeHours", "Extension opens (hours before)", "portal: 8", false],
    ["extendAfterHours", "Extension closes (hours after)", "portal: 8", false],
    ["maxLifeDays", "Longest life with extensions (days, 0 = none)", "portal announced 360", false],
    ["maxDocAgeDays", "Oldest document accepted (days, 0 = none)", "portal announced 180", false],
    ["distanceTolerancePct", "Distance over the PIN figure (%)", "portal: 10%", false],
    ["samePinMaxKm", "Most km when both PINs are the same", "portal: 100 km", false],
    ["maxDistanceKm", "Longest distance on one bill (km)", "portal: 4,000 km", false],
    ["partBExemptKm", "Part B may be blank up to (km, same State)", "Rule 138(3) proviso: 50 km", false],
    ["warnHours", "Turn amber this many hours before expiry", "this tool's convention", false]
  ];

  function fillSettings() {
    byId("s-gstin").value = state.settings.ownGstin || "";
    byId("s-name").value = state.settings.ownName || "";
    var box = byId("p-fields"); clear(box);
    PARAMS.forEach(function (p) {
      var f = el("div", "field"), l = el("label", null, p[1]);
      l.setAttribute("for", "p-" + p[0]);
      l.appendChild(el("span", "basis", p[2] + " — check current rules"));
      var i = el("input"); i.type = p[3] ? "text" : "number"; i.id = "p-" + p[0];
      i.value = p[3] ? paiseText(state.params[p[0]]) : state.params[p[0]];
      if (p[3]) i.inputMode = "decimal";
      f.appendChild(l); f.appendChild(i); box.appendChild(f);
    });
  }

  byId("s-form").addEventListener("submit", function (e) {
    e.preventDefault();
    api("PUT", "api/settings", { settings: { ownGstin: val("s-gstin"), ownName: val("s-name") } }).then(function () {
      flash("Your details are saved.", "ok"); return load().then(fillSettings);
    }).catch(fail);
  });

  function threshold(text) {
    // Rupees to paise by string, as Go does: never through a float.
    var m = /^\s*([0-9,]*)(?:\.([0-9]{1,2}))?\s*$/.exec(text);
    if (!m) throw new Error("the threshold must be an amount in rupees");
    return parseInt((m[1].replace(/,/g, "") || "0") + ((m[2] || "") + "00").slice(0, 2), 10);
  }

  byId("p-form").addEventListener("submit", function (e) {
    e.preventDefault();
    var params = {};
    try {
      PARAMS.forEach(function (p) { params[p[0]] = p[3] ? threshold(val("p-" + p[0])) : num("p-" + p[0]); });
    } catch (err) { return fail(err); }
    api("PUT", "api/settings", { params: params }).then(function () {
      flash("Rules saved.", "ok"); return load().then(fillSettings);
    }).catch(fail);
  });
  byId("p-reset").addEventListener("click", function () {
    api("PUT", "api/settings", { params: state.defaults }).then(function () {
      flash("Rules set back to the defaults.", "ok"); return load().then(fillSettings);
    }).catch(fail);
  });

  load();
})();
