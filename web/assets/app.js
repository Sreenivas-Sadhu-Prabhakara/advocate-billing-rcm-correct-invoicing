/* Advocate billing with RCM-correct invoicing and TDS — the local interface.
 *
 * Every rule lives in the Go package behind /api. This file converts what the
 * advocate types into paise, sends it, and draws the answers; it computes no
 * tax itself. Everything goes into the page with textContent, never
 * innerHTML. */
(function () {
  "use strict";

  function el(tag, className, text) {
    var node = document.createElement(tag);
    if (className) node.className = className;
    if (text !== undefined && text !== null) node.textContent = String(text);
    return node;
  }
  function clear(node) { while (node.firstChild) node.removeChild(node.firstChild); }
  function byId(id) { return document.getElementById(id); }

  function flash(message, level) {
    var box = byId("flash");
    box.textContent = message || "";
    if (level) box.setAttribute("data-level", level); else box.removeAttribute("data-level");
    box.hidden = !message;
  }
  function fail(err) {
    flash(err && err.message ? err.message : String(err), "bad");
    // The message sits above the form that failed, off the screen on a phone.
    byId("flash").scrollIntoView({ block: "center" });
  }

  function api(method, path, body, raw) {
    var options = { method: method, headers: {} };
    if (raw !== undefined) {
      options.headers["Content-Type"] = "text/csv";
      options.body = raw;
    } else if (body !== undefined) {
      options.headers["Content-Type"] = "application/json";
      options.body = JSON.stringify(body);
    }
    return fetch(path, options).then(function (response) {
      return response.json().then(function (payload) {
        if (!response.ok) throw new Error((payload && payload.error) || ("the tool returned " + response.status));
        return payload;
      });
    });
  }

  /* ---------- money without floats ---------- */

  // "1,23,456.5" → 12345650 paise. Throws on anything that is not an amount.
  function toPaise(raw, label) {
    var s = String(raw || "").replace(/[₹,\s]/g, "").replace(/^Rs\.?/i, "");
    if (s === "") return 0;
    var m = /^(\d{0,12})(?:\.(\d{1,2}))?$/.exec(s);
    if (!m || (m[1] === "" && m[2] === undefined)) throw new Error((label || "An amount") + ": \"" + raw + "\" is not an amount in rupees");
    var frac = (m[2] || "").padEnd(2, "0");
    return parseInt(m[1] || "0", 10) * 100 + parseInt(frac, 10);
  }
  function group(n) {
    var s = String(n);
    if (s.length <= 3) return s;
    var head = s.slice(0, -3), tail = s.slice(-3), parts = [];
    while (head.length > 2) { parts.unshift(head.slice(-2)); head = head.slice(0, -2); }
    if (head) parts.unshift(head);
    return parts.join(",") + "," + tail;
  }
  function plainRupees(p) {
    var neg = p < 0; p = Math.abs(p);
    return (neg ? "-" : "") + group(Math.floor(p / 100)) + "." + String(p % 100).padStart(2, "0");
  }
  function money(p) { return (p < 0 ? "-₹" : "₹") + plainRupees(Math.abs(p)); }
  function fieldRupees(p) { return p ? plainRupees(p) : ""; }

  // "2.5" → 250 basis points.
  function toBps(raw, label) {
    var s = String(raw || "").trim();
    if (s === "") return 0;
    var m = /^(\d{1,2})(?:\.(\d{1,2}))?$/.exec(s);
    if (!m) throw new Error(label + ": \"" + raw + "\" is not a percentage");
    return parseInt(m[1], 10) * 100 + parseInt((m[2] || "").padEnd(2, "0"), 10);
  }
  function pct(bps) {
    var whole = Math.floor(bps / 100), frac = bps % 100;
    return (frac ? (whole + "." + String(frac).padStart(2, "0")).replace(/0$/, "") : String(whole)) + "%";
  }
  function fieldPct(bps) { return bps ? pct(bps).replace("%", "") : ""; }

  /* ---------- state ---------- */

  var state = null;
  var billLines = [];
  var selectedClientID = "";
  var nudged = false;

  function clientByID(id) {
    if (!state) return null;
    for (var i = 0; i < state.clients.length; i++) if (state.clients[i].id === id) return state.clients[i];
    return null;
  }

  // On a phone each row is stacked, so every cell carries its column's name.
  function labelCells(table) {
    var names = Array.prototype.map.call(table.querySelectorAll("thead th"), function (th) { return th.textContent; });
    Array.prototype.forEach.call(table.querySelectorAll("tbody tr"), function (row) {
      if (row.cells.length !== names.length) return;
      names.forEach(function (name, i) { row.cells[i].setAttribute("data-label", name); });
    });
  }

  function options(select, items, keep) {
    var was = keep === undefined ? select.value : keep;
    clear(select);
    items.forEach(function (item) {
      var option = el("option", null, item.label);
      option.value = item.code;
      select.appendChild(option);
    });
    if (was) select.value = was;
  }

  /* ---------- tabs ---------- */

  var tabs = Array.prototype.slice.call(document.querySelectorAll("[data-tab]"));
  tabs.forEach(function (button) {
    button.addEventListener("click", function () {
      tabs.forEach(function (other) {
        var on = other === button;
        other.setAttribute("aria-pressed", on ? "true" : "false");
        byId("panel-" + other.getAttribute("data-tab")).hidden = !on;
      });
      flash("");
    });
  });

  /* ---------- rules and basis ---------- */

  function basisList(basis) {
    var list = el("ul", "basis");
    (basis || []).forEach(function (b) {
      var item = el("li");
      if (b.rule) item.appendChild(el("span", "rule", b.rule));
      item.appendChild(document.createTextNode(b.text));
      list.appendChild(item);
    });
    return list;
  }

  function findingList(findings) {
    var box = el("div");
    (findings || []).forEach(function (f) {
      var row = el("div", f.level === "ok" ? "warn" : "warn");
      if (f.level === "bad") row.style.borderLeftColor = "var(--bad)";
      if (f.level === "ok") row.style.borderLeftColor = "var(--ok)";
      row.appendChild(el("span", "mark " + (f.level === "ok" ? "pass" : f.level === "bad" ? "fail" : "advice"),
        f.level === "ok" ? "✓ " : f.level === "bad" ? "✗ " : "! "));
      row.appendChild(document.createTextNode(f.text));
      if (f.rule) { row.appendChild(document.createElement("br")); row.appendChild(el("span", "rule", f.rule)); }
      box.appendChild(row);
    });
    return box;
  }

  function chargeBadge(treatment) {
    var badge = el("span", "charge " + treatment.charge, chargeText(treatment));
    return badge;
  }
  function chargeText(treatment) {
    if (treatment.charge === "rcm") return "client pays (RCM)";
    if (treatment.charge === "exempt") return "exempt";
    if (treatment.charge === "forward") return "you charge GST";
    return "unsettled";
  }

  function treatmentCard(treatment, extra) {
    var box = el("div");
    box.appendChild(el("p", "bigline " + treatment.charge, treatment.headline));
    var who = el("p", "hint");
    who.appendChild(el("strong", null, "Who pays: "));
    who.appendChild(document.createTextNode(treatment.whoPays));
    box.appendChild(who);
    var doc = el("p", "hint");
    doc.appendChild(el("strong", null, "Document: "));
    doc.appendChild(document.createTextNode(treatment.document));
    box.appendChild(doc);
    if (treatment.invoiceDeclaration) {
      var declare = el("div", "declare");
      declare.appendChild(el("strong", null, "Put these words on the bill"));
      declare.appendChild(document.createTextNode(treatment.invoiceDeclaration));
      box.appendChild(declare);
    }
    if (extra) box.appendChild(extra);
    (treatment.warnings || []).forEach(function (text) { box.appendChild(el("div", "warn", text)); });
    if (!treatment.settled) {
      box.appendChild(el("div", "warn", "This answer follows a setting you chose under Rates & rules, not a rule the tool treats as settled. Check current rules."));
    }
    box.appendChild(basisList(treatment.basis));
    return box;
  }

  /* ---------- practice ---------- */

  function renderPractice() {
    var p = state.practice;
    options(byId("pr-standing"), state.defaults.standings, p.standing);
    byId("pr-name").value = p.name || "";
    byId("pr-pan").value = p.pan || "";
    byId("pr-gstin").value = p.gstin || "";
    byId("pr-enrol").value = p.enrolment || "";
    byId("pr-state").value = p.state || "";
    byId("pr-address").value = p.address || "";
    byId("pr-prefix").value = p.invoicePrefix || "";
    byId("pr-forward").value = fieldRupees(p.forwardChargeTurnover);

    var out = byId("registration-out");
    clear(out);
    var r = state.registration;
    out.appendChild(el("p", "bigline", r.headline));
    if (r.holds) out.appendChild(el("p", "hint", "A GSTIN is recorded for your practice."));
    (r.watchouts || []).forEach(function (text) { out.appendChild(el("div", "warn", text)); });
    out.appendChild(basisList(r.basis));
  }

  byId("practice-form").addEventListener("submit", function (event) {
    event.preventDefault();
    try {
      var practice = {
        name: byId("pr-name").value,
        standing: byId("pr-standing").value,
        pan: byId("pr-pan").value,
        gstin: byId("pr-gstin").value,
        enrolment: byId("pr-enrol").value,
        state: byId("pr-state").value,
        address: byId("pr-address").value,
        invoicePrefix: byId("pr-prefix").value,
        forwardChargeTurnover: toPaise(byId("pr-forward").value, "Forward-charge receipts")
      };
      api("PUT", "api/settings", { practice: practice }).then(function (fresh) {
        state = fresh;
        renderAll();
        flash("Practice saved.", "ok");
      }).catch(fail);
    } catch (err) { fail(err); }
  });

  /* ---------- clients ---------- */

  function renderClientForm() {
    options(byId("cl-kind"), state.defaults.clientKinds);
    options(byId("cl-payer"), state.defaults.payers);
    var years = state.years.indexOf(state.currentFy) < 0 ? [state.currentFy].concat(state.years) : state.years;
    options(byId("cl-since"), [{ code: "", label: "choose, if an answer changed" }].concat(years.map(function (fy) {
      return { code: fy, label: "from " + fy + "; earlier bills keep the old answers" };
    }), [{ code: "all", label: "every year; I am correcting a mistake" }]));
    toggleBusinessOnly();
  }
  function toggleBusinessOnly() {
    var kind = byId("cl-kind").value;
    Array.prototype.forEach.call(document.querySelectorAll(".business-only"), function (node) { node.hidden = kind !== "business"; });
    Array.prototype.forEach.call(document.querySelectorAll(".payer-only"), function (node) { node.hidden = !asksPayer(kind); });
  }
  function asksPayer(kind) { return kind === "business" || kind === "advocate"; }
  // Changing what the client is resets the tick to the default for the new
  // answer, in view of the advocate, who can still change it.
  function defaultDeducts() {
    var kind = byId("cl-kind").value, payer = byId("cl-payer").value;
    byId("cl-deducts").checked = asksPayer(kind) ?
      state.defaults.payers.some(function (p) { return p.code === payer && p.code !== "" && p.deducts; }) :
      kind === "government";
  }
  byId("cl-payer").addEventListener("change", defaultDeducts);
  byId("cl-kind").addEventListener("change", function () {
    toggleBusinessOnly();
    defaultDeducts();
    previewFromForm();
  });

  function clientFromForm() {
    var client = {
      id: byId("cl-id").value || "",
      name: byId("cl-name").value,
      kind: byId("cl-kind").value,
      prevFyTurnover: toPaise(byId("cl-turnover").value, "Turnover"),
      aboveThreshold: byId("cl-above").checked,
      pan: byId("cl-pan").value,
      tan: byId("cl-tan").value,
      gstin: byId("cl-gstin").value,
      payer: asksPayer(byId("cl-kind").value) ? byId("cl-payer").value : "",
      deductsTds: byId("cl-deducts").checked,
      tdsRateBps: toBps(byId("cl-rate").value, "Deduction rate"),
      note: byId("cl-note").value,
      since: byId("cl-id").value ? byId("cl-since").value : ""
    };
    return client;
  }

  function fillClientForm(client) {
    byId("cl-id").value = client ? client.id : "";
    byId("cl-name").value = client ? client.name : "";
    byId("cl-kind").value = client ? client.kind : "private";
    byId("cl-turnover").value = client ? fieldRupees(client.prevFyTurnover) : "";
    byId("cl-above").checked = client ? !!client.aboveThreshold : false;
    byId("cl-pan").value = client ? client.pan : "";
    byId("cl-tan").value = client ? client.tan : "";
    byId("cl-gstin").value = client ? client.gstin : "";
    byId("cl-payer").value = client ? (client.payer || "") : "";
    byId("cl-deducts").checked = client ? !!client.deductsTds : false;
    byId("cl-rate").value = client ? fieldPct(client.tdsRateBps) : "";
    byId("cl-note").value = client ? client.note : "";
    byId("client-form-title").textContent = client ? "Edit " + client.name : "Add a client";
    byId("cl-save").textContent = client ? "Save changes" : "Add client";
    byId("cl-cancel").hidden = !client;
    byId("cl-since").value = "";
    byId("cl-since-field").hidden = !client;
    byId("cl-earlier").textContent = (client && client.earlier || []).map(function (e) {
      return "Bills before " + e.until + " use: " + (e.deductsTds ? "deducts" + (e.tdsRateBps ? " at " + pct(e.tdsRateBps) : "") : "does not deduct") +
        (e.payer ? ", " + labelFor(state.defaults.payers, e.payer) : "") +
        (e.prevFyTurnover ? ", turnover " + money(e.prevFyTurnover) : e.aboveThreshold ? ", turnover above the GST threshold" : "") + ".";
    }).join(" ");
    toggleBusinessOnly();
  }

  byId("cl-cancel").addEventListener("click", function () { fillClientForm(null); flash(""); });

  byId("client-form").addEventListener("submit", function (event) {
    event.preventDefault();
    try {
      var client = clientFromForm();
      api("PUT", "api/client", client).then(function (saved) {
        selectedClientID = saved.id;
        fillClientForm(null);
        return reload().then(function () {
          showTreatment(saved.id);
          flash("Client saved.", "ok");
        });
      }).catch(fail);
    } catch (err) { fail(err); }
  });

  function renderClients() {
    var body = byId("clients-table").querySelector("tbody");
    clear(body);
    byId("clients-empty").hidden = state.clients.length > 0;
    byId("clients-table").hidden = state.clients.length === 0;

    state.clients.forEach(function (client) {
      var row = el("tr");
      row.appendChild(el("td", null, client.name));
      row.appendChild(el("td", null, labelFor(state.defaults.clientKinds, client.kind)));
      var turnover = el("td", "num", client.aboveThreshold ? "above the threshold" :
        (client.prevFyTurnover ? money(client.prevFyTurnover) : "—"));
      row.appendChild(turnover);
      var gst = el("td");
      gst.appendChild(el("span", "charge", "…"));
      row.appendChild(gst);
      row.appendChild(el("td", null, client.deductsTds ? (client.tdsRateBps ? pct(client.tdsRateBps) : "yes") : "no"));
      row.appendChild(el("td", null, client.tan || "—"));

      var actions = el("td");
      var show = el("button", null, "Treatment");
      show.type = "button";
      show.addEventListener("click", function () { showTreatment(client.id); });
      var edit = el("button", null, "Edit");
      edit.type = "button";
      edit.addEventListener("click", function () { fillClientForm(client); showTreatment(client.id); });
      var remove = el("button", null, "Delete");
      remove.type = "button";
      remove.addEventListener("click", function () {
        api("DELETE", "api/client?id=" + encodeURIComponent(client.id)).then(function () {
          flash("Client deleted.", "ok");
          return reload();
        }).catch(fail);
      });
      actions.appendChild(show); actions.appendChild(edit); actions.appendChild(remove);
      row.appendChild(actions);
      body.appendChild(row);

      // Each client's treatment is the answer the tool exists to give, so it
      // is fetched for the list rather than left to a click.
      api("GET", "api/treatment?clientId=" + encodeURIComponent(client.id)).then(function (payload) {
        clear(gst);
        gst.appendChild(chargeBadge(payload.treatment));
      }).catch(function () { clear(gst); gst.appendChild(el("span", "charge", "—")); });
    });
    labelCells(byId("clients-table"));
  }

  function labelFor(list, code) {
    for (var i = 0; i < list.length; i++) if (list[i].code === code) return list[i].label;
    return code;
  }

  function showTreatment(id) {
    selectedClientID = id;
    api("GET", "api/treatment?clientId=" + encodeURIComponent(id)).then(function (payload) {
      var out = byId("treatment-out");
      clear(out);
      var client = clientByID(id);
      out.appendChild(el("p", "hint", client ? client.name : ""));
      var extra = el("div");
      // A hint that contradicts the client type changes who pays the GST, so
      // it is a warning; a plain reading of the PAN is only a note.
      if (payload.panHint) {
        extra.appendChild(el(/wrong/.test(payload.panHint) ? "div" : "p",
          /wrong/.test(payload.panHint) ? "warn" : "hint", payload.panHint));
      }
      if (payload.priorFees) {
        extra.appendChild(el("p", "hint", "Fees to this client so far this financial year: " + money(payload.priorFees) + "."));
      }
      out.appendChild(treatmentCard(payload.treatment, extra));
    }).catch(fail);
  }

  function previewFromForm() {
    if (byId("cl-id").value) showTreatment(byId("cl-id").value);
  }

  /* ---------- bills ---------- */

  function renderBillPickers() {
    var clients = state.clients.map(function (c) { return { code: c.id, label: c.name }; });
    options(byId("bl-client"), clients);
    options(byId("ch-client"), clients);
    var years = state.years.map(function (fy) { return { code: fy, label: fy }; });
    options(byId("bl-fy"), years, byId("bl-fy").value || state.currentFy);
    options(byId("rec-fy"), years, byId("rec-fy").value || state.currentFy);
    if (!byId("bl-date").value) byId("bl-date").value = state.today;
    if (!byId("rc-date").value) byId("rc-date").value = state.today;
    if (!byId("ch-date").value) byId("ch-date").value = state.today;
    if (!byId("st-fy").value) byId("st-fy").value = state.currentFy;
  }

  function renderLineRows() {
    var box = byId("bill-lines");
    clear(box);
    box.className = "lines";
    if (billLines.length === 0) billLines.push({ kind: "fee", description: "", amount: "" });
    billLines.forEach(function (line, index) {
      var row = el("div", "lrow");

      var kindField = el("div", "field");
      kindField.appendChild(el("label", null, "Line type"));
      var kind = el("select");
      kind.setAttribute("aria-label", "Line type, line " + (index + 1));
      options(kind, state.defaults.lineKinds, line.kind);
      kind.addEventListener("change", function () { billLines[index].kind = kind.value; });
      kindField.appendChild(kind);
      row.appendChild(kindField);

      var descField = el("div", "field");
      descField.appendChild(el("label", null, "Description"));
      var desc = el("input");
      desc.setAttribute("aria-label", "Description, line " + (index + 1));
      desc.type = "text";
      desc.value = line.description || "";
      desc.addEventListener("input", function () { billLines[index].description = desc.value; });
      descField.appendChild(desc);
      row.appendChild(descField);

      var amountField = el("div", "field");
      amountField.appendChild(el("label", null, "Amount"));
      var wrap = el("div", "inp has-pre");
      wrap.appendChild(el("span", "pre", "₹"));
      var amount = el("input");
      amount.setAttribute("aria-label", "Amount, line " + (index + 1));
      amount.type = "text";
      amount.inputMode = "decimal";
      amount.value = line.amount || "";
      amount.addEventListener("input", function () { billLines[index].amount = amount.value; });
      wrap.appendChild(amount);
      amountField.appendChild(wrap);
      row.appendChild(amountField);

      var drop = el("button", null, "Remove");
      drop.type = "button";
      drop.addEventListener("click", function () {
        billLines.splice(index, 1);
        renderLineRows();
      });
      row.appendChild(drop);

      box.appendChild(row);
    });
  }

  byId("bl-add-line").addEventListener("click", function () {
    billLines.push({ kind: "fee", description: "", amount: "" });
    renderLineRows();
  });

  function fillBillForm(bill) {
    // The note and the GST choice as saved: the priced bill carries neither.
    var saved = bill ? state.invoices.filter(function (inv) { return inv.id === bill.invoiceId; })[0] || {} : {};
    byId("bl-id").value = bill ? bill.invoiceId : "";
    byId("bl-client").value = bill ? bill.clientId : (state.clients[0] ? state.clients[0].id : "");
    byId("bl-date").value = bill ? bill.date : state.today;
    byId("bl-number").value = bill ? bill.number : "";
    byId("bl-matter").value = bill ? bill.matter : "";
    byId("bl-note").value = saved.note || "";
    byId("bl-override").value = saved.chargeOverride || "";
    billLines = bill ? bill.lines.map(function (line) {
      return { kind: line.kind, description: line.description, amount: plainRupees(line.amount) };
    }) : [];
    renderLineRows();
    byId("bill-form-title").textContent = bill ? "Edit bill " + bill.number : "Raise a bill";
    byId("bl-save").textContent = bill ? "Save changes" : "Save bill";
    byId("bl-cancel").hidden = !bill;
  }

  byId("bl-cancel").addEventListener("click", function () { fillBillForm(null); flash(""); });

  byId("bill-form").addEventListener("submit", function (event) {
    event.preventDefault();
    try {
      var lines = [];
      billLines.forEach(function (line) {
        var amount = toPaise(line.amount, "Line amount");
        if (amount === 0 && !line.description) return;
        lines.push({ kind: line.kind, description: line.description || "", amount: amount });
      });
      var bill = {
        id: byId("bl-id").value || "",
        number: byId("bl-number").value,
        date: byId("bl-date").value,
        clientId: byId("bl-client").value,
        matter: byId("bl-matter").value,
        lines: lines,
        chargeOverride: byId("bl-override").value,
        note: byId("bl-note").value
      };
      api("PUT", "api/invoice", bill).then(function (saved) {
        fillBillForm(null);
        return reload().then(function () {
          renderBillPreview(saved);
          flash("Bill " + saved.number + " saved.", "ok");
        });
      }).catch(fail);
    } catch (err) { fail(err); }
  });

  function figureRow(table, label, value, className) {
    var row = el("tr", className);
    row.appendChild(el("td", null, label));
    row.appendChild(el("td", "num", value));
    table.appendChild(row);
    return row;
  }

  function renderBillPreview(bill) {
    var out = byId("bill-preview");
    clear(out);
    if (!bill || !bill.invoiceId) {
      out.appendChild(el("p", "empty", "Save a bill to see the document, the GST position and the expected deduction."));
      return;
    }
    var head = el("p", "bigline", bill.number + " · " + bill.clientName + (bill.matter ? " · " + bill.matter : ""));
    out.appendChild(head);
    out.appendChild(treatmentCard(bill.treatment));

    var table = el("table", "figs");
    figureRow(table, "Professional fees", money(bill.fees));
    if (bill.otherSupplies) figureRow(table, "Other supplies", money(bill.otherSupplies));
    figureRow(table, "Value of the supply", money(bill.taxable));
    if (bill.disbursements) figureRow(table, "Disbursements recovered at cost (outside the supply)", money(bill.disbursements), "muted");
    figureRow(table, "GST charged by you", money(bill.gstCharged));
    if (bill.gstCharged) {
      figureRow(table, "— CGST", money(bill.cgstCharged), "muted");
      figureRow(table, "— SGST", money(bill.sgstCharged), "muted");
    }
    figureRow(table, "Total on the bill", money(bill.invoiceTotal), "total");
    if (bill.gstClientPays) {
      figureRow(table, "GST your client pays the government itself", money(bill.gstClientPays), "muted");
    }
    figureRow(table, bill.tds.applies ? "Less tax deductible at source (s. " + bill.tds.section + " at " + pct(bill.tds.rateBps) + ")" :
      "Tax deductible at source: none", money(bill.tds.amount));
    figureRow(table, "You should receive", money(bill.netReceivable), "total");
    out.appendChild(table);

    if (bill.tds.reason) out.appendChild(el("p", "hint", bill.tds.reason));
    if (bill.tds.basis && bill.tds.basis.length) out.appendChild(basisList(bill.tds.basis));
    (bill.warnings || []).forEach(function (text) { out.appendChild(el("div", "warn", text)); });
    if (bill.diagnosis && bill.diagnosis.length) out.appendChild(findingList(bill.diagnosis));
  }

  function renderBills() {
    var fy = byId("bl-fy").value || state.currentFy;
    byId("bl-csv").href = "api/bills.csv?fy=" + encodeURIComponent(fy);
    api("GET", "api/bills?fy=" + encodeURIComponent(fy)).then(function (payload) {
      var body = byId("bills-table").querySelector("tbody");
      clear(body);
      byId("bills-empty").hidden = payload.bills.length > 0;
      byId("bills-table").hidden = payload.bills.length === 0;

      payload.bills.forEach(function (bill) {
        var row = el("tr");
        row.appendChild(el("td", null, bill.number));
        row.appendChild(el("td", null, bill.date));
        row.appendChild(el("td", null, bill.clientName));
        var gst = el("td");
        gst.appendChild(chargeBadge(bill.treatment));
        row.appendChild(gst);
        row.appendChild(el("td", "num", money(bill.fees + bill.otherSupplies)));
        row.appendChild(el("td", "num", money(bill.gstCharged)));
        row.appendChild(el("td", "num", bill.gstClientPays ? money(bill.gstClientPays) : "—"));
        row.appendChild(el("td", "num", money(bill.tds.amount)));
        row.appendChild(el("td", "num", money(bill.netReceivable)));
        row.appendChild(el("td", "num", money(bill.received)));
        var balance = el("td", "num");
        balance.appendChild(el("span", bill.balance > 0 ? "gap" : "ok-num", money(bill.balance)));
        row.appendChild(balance);

        var actions = el("td");
        var open = el("button", null, "Open");
        open.type = "button";
        open.addEventListener("click", function () { renderBillPreview(bill); });
        var edit = el("button", null, "Edit");
        edit.type = "button";
        edit.addEventListener("click", function () { fillBillForm(bill); renderBillPreview(bill); });
        var remove = el("button", null, "Delete");
        remove.type = "button";
        remove.addEventListener("click", function () {
          api("DELETE", "api/invoice?id=" + encodeURIComponent(bill.invoiceId)).then(function () {
            flash("Bill deleted.", "ok");
            return reload();
          }).catch(fail);
        });
        actions.appendChild(open); actions.appendChild(edit); actions.appendChild(remove);
        row.appendChild(actions);
        body.appendChild(row);
      });
      labelCells(byId("bills-table"));

      var totals = byId("bills-totals");
      clear(totals);
      var t = payload.totals;
      var table = el("table", "figs");
      figureRow(table, t.bills + " bill(s) in " + fy, "");
      figureRow(table, "Fees billed", money(t.fees));
      figureRow(table, "GST you charged", money(t.gstCharged));
      figureRow(table, "GST your clients pay the government under reverse charge", money(t.gstClientPays), "muted");
      figureRow(table, "Tax deductible at source", money(t.tds));
      figureRow(table, "Should have been received", money(t.netReceivable));
      figureRow(table, "Received", money(t.received));
      figureRow(table, "Outstanding", money(t.outstanding), "total");
      totals.appendChild(table);
    }).catch(fail);
  }

  byId("bl-fy").addEventListener("change", renderBills);
  byId("bl-date").addEventListener("change", function () {
    if (byId("bl-id").value || byId("bl-number").value) return;
    api("GET", "api/next-number?date=" + encodeURIComponent(byId("bl-date").value)).then(function (payload) {
      byId("bl-number").placeholder = payload.number;
    }).catch(function () { });
  });

  /* ---------- receipts ---------- */

  // A payment on account names its client in the same list as the bills.
  var onAccount = "client:";

  function renderReceiptPickers() {
    var items = [{ code: "", label: "— choose a bill —" }];
    state.invoices.forEach(function (inv) {
      var client = clientByID(inv.clientId);
      items.push({ code: inv.id, label: inv.number + " · " + (client ? client.name : "?") + " · " + inv.date });
    });
    state.clients.forEach(function (c) { items.push({ code: onAccount + c.id, label: "On account, no particular bill · " + c.name }); });
    options(byId("rc-bill"), items);
  }

  function fillReceiptForm(receipt) {
    byId("rc-id").value = receipt ? receipt.id : "";
    byId("rc-bill").value = receipt ? (receipt.invoiceId || onAccount + receipt.clientId) : "";
    byId("rc-date").value = receipt ? receipt.date : state.today;
    byId("rc-amount").value = receipt ? fieldRupees(receipt.amount) : "";
    byId("rc-tds").value = receipt ? fieldRupees(receipt.tdsWithheld) : "";
    byId("rc-mode").value = receipt ? receipt.mode : "";
    byId("rc-note").value = receipt ? receipt.note : "";
    byId("rc-save").textContent = receipt ? "Save changes" : "Save receipt";
    byId("rc-cancel").hidden = !receipt;
  }

  byId("rc-cancel").addEventListener("click", function () { fillReceiptForm(null); flash(""); });

  byId("receipt-form").addEventListener("submit", function (event) {
    event.preventDefault();
    try {
      var invoiceId = byId("rc-bill").value;
      var clientId = "";
      if (!invoiceId) throw new Error("Choose the bill this money is for, or the client it came from on account");
      if (invoiceId.indexOf(onAccount) === 0) {
        clientId = invoiceId.slice(onAccount.length);
        invoiceId = "";
      }
      var receipt = {
        id: byId("rc-id").value || "",
        invoiceId: invoiceId,
        clientId: clientId,
        date: byId("rc-date").value,
        amount: toPaise(byId("rc-amount").value, "Amount credited"),
        tdsWithheld: toPaise(byId("rc-tds").value, "Tax deducted"),
        mode: byId("rc-mode").value,
        note: byId("rc-note").value
      };
      api("PUT", "api/receipt", receipt).then(function () {
        fillReceiptForm(null);
        flash("Receipt saved.", "ok");
        return reload();
      }).catch(fail);
    } catch (err) { fail(err); }
  });

  function renderReceipts() {
    var body = byId("receipts-table").querySelector("tbody");
    clear(body);
    byId("receipts-empty").hidden = state.receipts.length > 0;
    byId("receipts-table").hidden = state.receipts.length === 0;

    state.receipts.forEach(function (receipt) {
      var client = clientByID(receipt.clientId);
      var bill = null;
      state.invoices.forEach(function (inv) { if (inv.id === receipt.invoiceId) bill = inv; });
      var row = el("tr");
      row.appendChild(el("td", null, receipt.date));
      row.appendChild(el("td", null, client ? client.name : "—"));
      row.appendChild(el("td", null, bill ? bill.number : "on account"));
      row.appendChild(el("td", "num", money(receipt.amount)));
      row.appendChild(el("td", "num", money(receipt.tdsWithheld)));
      row.appendChild(el("td", null, receipt.mode || "—"));
      var actions = el("td");
      var edit = el("button", null, "Edit");
      edit.type = "button";
      edit.addEventListener("click", function () { fillReceiptForm(receipt); });
      var remove = el("button", null, "Delete");
      remove.type = "button";
      remove.addEventListener("click", function () {
        api("DELETE", "api/receipt?id=" + encodeURIComponent(receipt.id)).then(function () {
          flash("Receipt deleted.", "ok");
          return reload();
        }).catch(fail);
      });
      actions.appendChild(edit); actions.appendChild(remove);
      row.appendChild(actions);
      body.appendChild(row);
    });
    labelCells(byId("receipts-table"));
  }

  /* ---------- TDS reconciliation ---------- */

  function fillStatementForm(line) {
    byId("st-id").value = line ? line.id : "";
    byId("st-fy").value = line ? line.fy : state.currentFy;
    byId("st-quarter").value = line ? line.quarter : "";
    byId("st-source").value = line ? line.source : "26AS";
    byId("st-tan").value = line ? line.deductorTan : "";
    byId("st-name").value = line ? line.deductorName : "";
    byId("st-section").value = line ? line.section : "";
    byId("st-paid").value = line ? fieldRupees(line.amountPaid) : "";
    byId("st-tax").value = line ? fieldRupees(line.taxDeducted) : "";
    byId("st-note").value = line ? line.note : "";
    byId("st-save").textContent = line ? "Save changes" : "Save line";
    byId("st-cancel").hidden = !line;
  }

  byId("st-cancel").addEventListener("click", function () { fillStatementForm(null); flash(""); });

  byId("statement-form").addEventListener("submit", function (event) {
    event.preventDefault();
    try {
      var line = {
        id: byId("st-id").value || "",
        source: byId("st-source").value,
        fy: byId("st-fy").value,
        quarter: byId("st-quarter").value,
        deductorTan: byId("st-tan").value,
        deductorName: byId("st-name").value,
        section: byId("st-section").value,
        amountPaid: toPaise(byId("st-paid").value, "Amount paid"),
        taxDeducted: toPaise(byId("st-tax").value, "Tax deducted"),
        note: byId("st-note").value
      };
      api("PUT", "api/statement-row", line).then(function () {
        fillStatementForm(null);
        flash("Statement line saved.", "ok");
        return reload();
      }).catch(fail);
    } catch (err) { fail(err); }
  });

  function renderStatement() {
    byId("import-cols").textContent = "Columns, in any order: " + state.defaults.statementColumns.join(", ") +
      ". Only the financial year and the tax deducted are required. A line the tool cannot read is skipped and named, not refused.";
    var body = byId("statement-table").querySelector("tbody");
    clear(body);
    byId("statement-empty").hidden = state.statement.length > 0;
    byId("statement-table").hidden = state.statement.length === 0;

    state.statement.forEach(function (line) {
      var row = el("tr");
      row.appendChild(el("td", null, line.fy));
      row.appendChild(el("td", null, line.quarter || "—"));
      row.appendChild(el("td", null, line.deductorName || "—"));
      row.appendChild(el("td", null, line.deductorTan || "—"));
      row.appendChild(el("td", null, line.section || "—"));
      row.appendChild(el("td", "num", money(line.amountPaid)));
      row.appendChild(el("td", "num", money(line.taxDeducted)));
      var actions = el("td");
      var edit = el("button", null, "Edit");
      edit.type = "button";
      edit.addEventListener("click", function () { fillStatementForm(line); });
      var remove = el("button", null, "Delete");
      remove.type = "button";
      remove.addEventListener("click", function () {
        api("DELETE", "api/statement-row?id=" + encodeURIComponent(line.id)).then(function () {
          flash("Statement line deleted.", "ok");
          return reload();
        }).catch(fail);
      });
      actions.appendChild(edit); actions.appendChild(remove);
      row.appendChild(actions);
      body.appendChild(row);
    });
    labelCells(byId("statement-table"));
  }

  byId("import-run").addEventListener("click", function () {
    var picker = byId("import-file");
    if (!picker.files || picker.files.length === 0) { flash("Choose a CSV file first.", "bad"); return; }
    var mode = byId("import-mode").value;
    picker.files[0].text().then(function (text) {
      return api("POST", "api/statement.csv?mode=" + encodeURIComponent(mode), undefined, text);
    }).then(function (report) {
      var out = byId("import-report");
      clear(out);
      out.appendChild(el("p", "bigline", report.lines + " statement line(s) now on the book, " +
        money(report.total) + " of tax deducted in all."));
      report.warnings.forEach(function (text) { out.appendChild(el("div", "warn", text)); });
      picker.value = "";
      flash("Imported.", "ok");
      return reload();
    }).catch(fail);
  });

  function renderRecon() {
    var fy = byId("rec-fy").value || state.currentFy;
    byId("rec-csv").href = "api/reconcile.csv?fy=" + encodeURIComponent(fy);
    api("GET", "api/reconcile?fy=" + encodeURIComponent(fy)).then(function (recon) {
      var out = byId("recon-out");
      clear(out);

      if (recon.notes && recon.notes.length) out.appendChild(findingList(recon.notes));

      var t = recon.totals;
      var table = el("table", "figs");
      figureRow(table, "Billed in " + fy, money(t.billed));
      figureRow(table, "Of which fees for professional services", money(t.fees));
      figureRow(table, "GST your clients pay the government under reverse charge", money(t.gstClientPays), "muted");
      figureRow(table, "Received", money(t.received));
      figureRow(table, "Outstanding", money(t.outstanding));
      figureRow(table, "Tax that should have been deducted", money(t.expectedTds));
      figureRow(table, "Tax your clients say they deducted", money(t.withheldTds));
      figureRow(table, "Tax credited in your " + recon.statementForm + " or AIS", money(t.statementTds));
      figureRow(table, "Missing credit", money(t.missingCredit), "total");
      out.appendChild(table);

      if (recon.clients.length === 0) {
        out.appendChild(el("p", "empty", "Nothing billed, received or reported in " + fy + " yet."));
      }

      var wrap = el("div", "tablewrap");
      wrap.tabIndex = 0;
      var grid = el("table", "breakdown");
      var head = el("thead");
      var headRow = el("tr");
      ["Client", "Bills", "Fees", "Received", "TDS due", "TDS withheld", "In " + recon.statementForm, "Missing"].forEach(function (name, i) {
        headRow.appendChild(el("th", i === 0 || i === 1 ? null : "num", name));
      });
      head.appendChild(headRow);
      grid.appendChild(head);
      var body = el("tbody");
      recon.clients.forEach(function (row) {
        var tr = el("tr");
        tr.appendChild(el("td", null, row.clientName));
        tr.appendChild(el("td", "num", String(row.bills)));
        tr.appendChild(el("td", "num", money(row.fees)));
        tr.appendChild(el("td", "num", money(row.received)));
        tr.appendChild(el("td", "num", money(row.expectedTds)));
        tr.appendChild(el("td", "num", money(row.withheldTds)));
        tr.appendChild(el("td", "num", money(row.statementTds)));
        var gap = el("td", "num");
        gap.appendChild(el("span", row.missingCredit > 0 ? "gap" : "ok-num", money(row.missingCredit)));
        tr.appendChild(gap);
        body.appendChild(tr);

        var detail = el("tr");
        var cell = el("td");
        cell.colSpan = 8;
        cell.appendChild(findingList(row.findings));
        detail.appendChild(cell);
        body.appendChild(detail);
      });
      grid.appendChild(body);
      labelCells(grid);
      wrap.appendChild(grid);
      if (recon.clients.length) out.appendChild(wrap);

      if (recon.unmatched && recon.unmatched.length) {
        out.appendChild(el("h3", "sub", "Statement lines that match no client"));
        out.appendChild(el("p", "hint", "Either a client's TAN is not recorded, or somebody has reported paying you money you have not billed."));
        var unmatchedWrap = el("div", "tablewrap");
        unmatchedWrap.tabIndex = 0;
        var unmatched = el("table", "breakdown");
        var uhead = el("thead");
        var uheadRow = el("tr");
        ["Deductor", "TAN", "Quarter", "Paid", "Deducted"].forEach(function (name, i) {
          uheadRow.appendChild(el("th", i > 2 ? "num" : null, name));
        });
        uhead.appendChild(uheadRow);
        unmatched.appendChild(uhead);
        var ubody = el("tbody");
        recon.unmatched.forEach(function (line) {
          var tr = el("tr");
          tr.appendChild(el("td", null, line.deductorName || "—"));
          tr.appendChild(el("td", null, line.deductorTan || "—"));
          tr.appendChild(el("td", null, line.quarter || "—"));
          tr.appendChild(el("td", "num", money(line.amountPaid)));
          tr.appendChild(el("td", "num", money(line.taxDeducted)));
          ubody.appendChild(tr);
        });
        unmatched.appendChild(ubody);
        labelCells(unmatched);
        unmatchedWrap.appendChild(unmatched);
        out.appendChild(unmatchedWrap);
      }
    }).catch(fail);
  }

  byId("rec-fy").addEventListener("change", renderRecon);

  /* ---------- check a bill ---------- */

  byId("check-form").addEventListener("submit", function (event) {
    event.preventDefault();
    try {
      var input = {
        clientId: byId("ch-client").value,
        date: byId("ch-date").value,
        fees: toPaise(byId("ch-fees").value, "Fees"),
        disbursements: toPaise(byId("ch-disb").value, "Disbursements"),
        gstShown: toPaise(byId("ch-gst").value, "GST shown"),
        tdsShown: toPaise(byId("ch-tds").value, "Tax deducted"),
        received: toPaise(byId("ch-received").value, "Amount received"),
        priorFees: 0
      };
      api("POST", "api/check", input).then(function (verdict) {
        var out = byId("check-out");
        clear(out);
        out.appendChild(el("p", "bigline " + (verdict.ok ? "exempt" : "unsettled"),
          verdict.ok ? "Nothing wrong found with this bill." : "This bill was drawn wrongly."));
        var table = el("table", "figs");
        figureRow(table, "GST that should have been on the bill", money(verdict.expectedGst));
        figureRow(table, "Tax that should have been deducted", money(verdict.expectedTds));
        figureRow(table, "You should have received", money(verdict.expectedNet), "total");
        out.appendChild(table);
        out.appendChild(findingList(verdict.findings));
        out.appendChild(el("h3", "sub", "The treatment the tool applied"));
        out.appendChild(treatmentCard(verdict.treatment));
      }).catch(fail);
    } catch (err) { fail(err); }
  });

  /* ---------- rates and rules ---------- */

  function renderParams(params) {
    options(byId("pa-gov"), state.defaults.options, params.governmentClient);
    options(byId("pa-senior"), state.defaults.options, params.seniorToAdvocate);
    options(byId("pa-foreign"), state.defaults.options, params.foreignClient);
    byId("pa-gst").value = fieldPct(params.gstRateBps);
    byId("pa-small").value = fieldRupees(params.smallBusinessThreshold);
    byId("pa-tds").value = fieldPct(params.tdsRateBps);
    byId("pa-nopan").value = fieldPct(params.tdsNoPanRateBps);
    byId("pa-threshold").value = fieldRupees(params.tds194jThreshold);
    byId("pa-section").value = params.tdsSection || "";
    byId("pa-round").checked = !!params.roundTdsToRupee;
    byId("pa-disb").checked = !!params.tdsOnDisbursements;
  }

  byId("params-form").addEventListener("submit", function (event) {
    event.preventDefault();
    try {
      var params = {
        gstRateBps: toBps(byId("pa-gst").value, "GST rate"),
        smallBusinessThreshold: toPaise(byId("pa-small").value, "Small-business threshold"),
        tdsRateBps: toBps(byId("pa-tds").value, "TDS rate"),
        tdsNoPanRateBps: toBps(byId("pa-nopan").value, "No-PAN rate"),
        tds194jThreshold: toPaise(byId("pa-threshold").value, "TDS limit"),
        tdsSection: byId("pa-section").value,
        tdsOnDisbursements: byId("pa-disb").checked,
        governmentClient: byId("pa-gov").value,
        seniorToAdvocate: byId("pa-senior").value,
        foreignClient: byId("pa-foreign").value,
        roundTdsToRupee: byId("pa-round").checked
      };
      api("PUT", "api/settings", { params: params }).then(function (fresh) {
        state = fresh;
        renderAll();
        flash("Figures saved.", "ok");
      }).catch(fail);
    } catch (err) { fail(err); }
  });

  byId("pa-reset").addEventListener("click", function () {
    renderParams(state.defaults.params);
    flash("The shipped defaults are in the form. Save them to use them.", "ok");
  });

  /* ---------- what the law changed under saved figures ---------- */

  function renderLaw() {
    var table = byId("law-table");
    clear(table);
    var list = el("ul", "basis");
    state.defaults.tdsLaws.forEach(function (law, i, all) {
      var item = el("li");
      item.appendChild(el("span", "rule", law.from ? "Bills from " + law.from : "Bills before " + all[i + 1].from));
      item.appendChild(document.createTextNode(law.act + ", s. " + law.section + (law.code ? ", payment code " + law.code : "") +
        ". Limit " + money(law.threshold) + " a year. No PAN: s. " + law.noPanSection + ". Certificate: " + law.certificate +
        ". Annual statement: " + law.statement + ". Source: " + law.source));
      list.appendChild(item);
    });
    table.appendChild(list);

    var out = byId("law-notice-out");
    clear(out);
    var old = state.outdated;
    if (old.figures.length) {
      old.figures.forEach(function (text) { out.appendChild(el("div", "warn", text)); });
      out.appendChild(el("p", "hint", old.changes.length ?
        "Until you change them, these saved figures stay in use. Following the bill date instead changes " + old.changes.length + " saved bill(s):" :
        "Until you change them, these saved figures stay in use. Following the bill date instead changes no amount on your saved bills."));
      if (old.changes.length) {
        var changes = el("ul", "basis");
        old.changes.forEach(function (text) { changes.appendChild(el("li", null, text)); });
        out.appendChild(changes);
      }
      var take = el("button", "btn primary", "Use the limit and section of each bill's date");
      take.type = "button";
      take.id = "law-take";
      take.addEventListener("click", function () {
        api("PUT", "api/settings", { params: Object.assign({}, state.params, { tds194jThreshold: 0, tdsSection: "" }) }).then(function (fresh) {
          state = fresh;
          renderAll();
          flash("The TDS limit and section now follow each bill's date.", "ok");
        }).catch(fail);
      });
      out.appendChild(take);
    }
    var unasked = state.clients.filter(function (c) { return asksPayer(c.kind) && !c.payer; });
    if (unasked.length) {
      out.appendChild(el("div", "warn", "The tool does not know whether these clients have to deduct tax: " + unasked.map(function (c) { return c.name; }).join(", ") +
        ". An individual, proprietor or HUF below a turnover limit does not have to. Edit each one under Clients and choose who pays. Until then its bills keep the deduction setting you saved."));
    }
    byId("law-notice").hidden = !old.figures.length && !unasked.length;
  }

  /* ---------- load ---------- */

  function renderAll() {
    byId("data-file").textContent = state.dataFile;
    byId("data-file-full").textContent = state.dataFile;
    renderPractice();
    renderClientForm();
    renderClients();
    renderBillPickers();
    renderReceiptPickers();
    renderLineRows();
    renderStatement();
    renderParams(state.params);
    renderLaw();
    renderReceipts();
    renderBills();
    renderRecon();
    // The nudge is shown once, on opening. Repeating it on every redraw would
    // wipe out the "saved" message for whatever the advocate just did.
    if (!state.settled && !nudged) {
      nudged = true;
      flash("Three GST questions are still unanswered under Rates & rules: a Government client, a senior advocate briefed by another advocate, and a client outside India. The tool will not guess at them.", "bad");
    }
    if (selectedClientID && clientByID(selectedClientID)) showTreatment(selectedClientID);
  }

  function reload() {
    return api("GET", "api/state").then(function (fresh) {
      state = fresh;
      renderAll();
    });
  }

  reload().catch(fail);
})();
