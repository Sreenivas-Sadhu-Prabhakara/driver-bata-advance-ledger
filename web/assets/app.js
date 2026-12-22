/* Driver Bata & Advance Ledger — the local interface.
 *
 * Every rule lives in the Go package behind /api: the bata and halt sums, the
 * advance recovery, the deduction cap, TDS and the payslip text. This file
 * reads the answers and draws them; it works nothing out for itself.
 *
 * Everything is built with createElement and textContent: a driver's name or
 * a note is whatever the owner typed, and it goes into the page as text. */
(function () {
  "use strict";

  var M = window.Money;

  function byId(id) { return document.getElementById(id); }
  function el(tag, className, text) {
    var node = document.createElement(tag);
    if (className) node.className = className;
    if (text !== undefined && text !== null) node.textContent = String(text);
    return node;
  }
  function clear(node) { while (node.firstChild) node.removeChild(node.firstChild); }
  function td(text, className) { return el("td", className, text); }
  function money(p) { return td(M.rupees(p), "num"); }

  function flash(message, level) {
    var box = byId("flash");
    box.textContent = message || "";
    if (level) box.setAttribute("data-level", level); else box.removeAttribute("data-level");
    box.hidden = !message;
  }
  function fail(err) { flash(err && err.message ? err.message : String(err), "bad"); }

  function api(method, path, body) {
    var options = { method: method, headers: {} };
    if (body !== undefined) {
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

  // Reads an amount input; throws with the field's label when it is not one.
  function amount(id, label) {
    var v = M.toPaise(byId(id).value);
    if (v === null) throw new Error(label + ": \"" + byId(id).value + "\" is not an amount in rupees");
    return v;
  }

  var state = null;
  var tab = "payday";
  var editingEntry = "";
  var editingDriver = "";

  function driverId() { return byId("g-driver").value; }
  function month() { return byId("g-month").value || (state && state.month) || ""; }
  function driver(id) {
    for (var i = 0; state && i < state.drivers.length; i++) if (state.drivers[i].id === id) return state.drivers[i];
    return null;
  }
  function q(params) {
    return "?" + Object.keys(params).map(function (k) {
      return encodeURIComponent(k) + "=" + encodeURIComponent(params[k]);
    }).join("&");
  }

  /* ---------- tabs ---------- */

  var tabs = Array.prototype.slice.call(document.querySelectorAll("[data-tab]"));
  function show(name) {
    tab = name;
    tabs.forEach(function (button) {
      var on = button.getAttribute("data-tab") === name;
      button.setAttribute("aria-pressed", on ? "true" : "false");
      byId("panel-" + button.getAttribute("data-tab")).hidden = !on;
    });
    flash("");
    render();
  }
  tabs.forEach(function (button) {
    button.addEventListener("click", function () { show(button.getAttribute("data-tab")); });
  });

  /* ---------- state ---------- */

  function load() {
    return api("GET", "api/state").then(function (s) {
      state = s;
      byId("data-file").textContent = s.dataFile;
      byId("data-file-full").textContent = s.dataFile;
      if (!byId("g-month").value) byId("g-month").value = s.month;
      if (!byId("d-start").value) byId("d-start").value = s.month;
      fillDrivers();
      fillSettings(s.settings);
      renderLawNote();
      render();
    }).catch(fail);
  }

  /* ---------- what changed in the law, for records already saved ---------- */

  function renderLawNote() {
    var box = byId("lawnote");
    clear(box);
    function note(text, label, action) {
      box.appendChild(el("p", null, text));
      var row = el("div", "btnrow"), button = el("button", "btn ghost", label);
      button.type = "button";
      button.addEventListener("click", action);
      row.appendChild(button);
      box.appendChild(row);
    }
    if (state.overCap.length) {
      note("Since 21 November 2025 all deductions together may not take more than half of an employee's pay. An earlier version of this tool limited only the advance recovery. These payslips took more: " +
        state.overCap.map(function (o) { return o.driver + ", " + o.month + ", " + M.rupees(o.excess) + " over the limit"; }).join("; ") +
        ". They still show what was paid. Working them out again moves the excess to the advance balance, and later months change with it.",
        "Work them out again within the limit", function () {
          var s = copy(state.settings);
          s.fullCapFrom = state.fullCapMonth;
          saveSettings(s);
        });
    }
    if (!state.settings.payers.length && state.drivers.some(function (d) { return d.engagement === "contractor" && !d.smallTransporter; })) {
      note("Say who pays the contract drivers. An individual or HUF with turnover last year of ₹1 crore or less (₹50 lakh for a profession) deducts no TDS. Until you answer, TDS is worked out as if you must deduct.",
        "Answer in Settings", function () { show("settings"); byId("s-payer").focus(); });
    }
    box.hidden = !box.firstChild;
  }
  function copy(o) { return JSON.parse(JSON.stringify(o)); }

  function fillDrivers() {
    var select = byId("g-driver"), keep = select.value;
    clear(select);
    if (!state.drivers.length) {
      var none = el("option", null, "No drivers yet");
      none.value = "";
      select.appendChild(none);
    }
    state.drivers.forEach(function (d) {
      var o = el("option", null, d.name + (d.vehicle ? " · " + d.vehicle : ""));
      o.value = d.id;
      select.appendChild(o);
    });
    if (keep && driver(keep)) select.value = keep;
  }

  function render() {
    if (!state) return;
    if (tab === "payday") renderPayday();
    if (tab === "payslip") renderPayslip();
    if (tab === "entries") renderEntries();
    if (tab === "statement") renderStatement();
    if (tab === "drivers") renderDrivers();
  }

  byId("g-driver").addEventListener("change", render);
  byId("g-month").addEventListener("change", render);

  // Answers can come back out of order when the driver or month changes fast:
  // draw only the one asked for last.
  var asked = 0;
  function latest(path, draw, failed) {
    var mine = ++asked;
    api("GET", path).then(function (r) { if (mine === asked) draw(r); })
      .catch(function (err) { if (mine === asked) failed(err); });
  }

  // On a phone each row is stacked, so every cell carries its column's name.
  function labelCells(id) {
    var heads = byId(id).tHead.rows[0].cells;
    Array.prototype.forEach.call(byId(id).tBodies[0].rows, function (tr) {
      Array.prototype.forEach.call(tr.cells, function (c, i) { if (i && heads[i].textContent) c.setAttribute("data-label", heads[i].textContent); });
    });
  }

  /* ---------- payday sheet ---------- */

  function count(label, value, cls) {
    var c = el("div", "c" + (cls ? " " + cls : ""));
    c.appendChild(el("div", "n", value));
    c.appendChild(el("div", "l", label));
    return c;
  }

  function renderPayday() {
    var m = month();
    byId("payday-csv").href = "api/month.csv" + q({ month: m });
    byId("payday-csv").setAttribute("download", "driver-pay-" + m + ".csv");
    latest("api/month" + q({ month: m }), function (sum) {
      byId("payday-month").textContent = sum.monthLabel;
      var counts = byId("payday-counts");
      clear(counts);
      var t = sum.totals;
      counts.appendChild(count("Drivers", sum.payslips.length));
      counts.appendChild(count("Gross pay", M.rupees(t.gross)));
      counts.appendChild(count("Net to hand over", M.rupees(t.net), "green"));
      counts.appendChild(count("Advances recovered", M.rupees(t.recovered)));
      counts.appendChild(count("Advances still out", M.rupees(t.advanceOut), t.advanceOut ? "amber" : ""));

      var body = byId("payday-table").querySelector("tbody");
      clear(body);
      sum.payslips.forEach(function (p) {
        var tr = el("tr", p.warnings.length ? "warn" : "");
        var name = td(p.driver.name);
        if (p.warnings.length) name.appendChild(el("span", "sub2", p.warnings.length + (p.warnings.length === 1 ? " warning" : " warnings")));
        tr.appendChild(name);
        tr.appendChild(money(p.base));
        tr.appendChild(money(p.bata));
        tr.appendChild(money(p.halt));
        tr.appendChild(money(p.gross));
        var ded = money(p.otherDeductions);
        if (p.advance.shortfall) ded.appendChild(el("span", "sub2", M.rupees(p.advance.shortfall) + " not taken, carried forward"));
        tr.appendChild(ded);
        tr.appendChild(money(p.tds.amount));
        tr.appendChild(money(p.advance.recovered));
        var net = money(p.net);
        net.className = "num strong";
        tr.appendChild(net);
        tr.appendChild(money(p.advance.closing));
        var acts = td("", "acts");
        var open = el("button", null, "Payslip");
        open.type = "button";
        open.addEventListener("click", function () { byId("g-driver").value = p.driver.id; show("payslip"); });
        acts.appendChild(open);
        tr.appendChild(acts);
        body.appendChild(tr);
      });
      if (sum.payslips.length) {
        var tot = el("tr", "total");
        tot.appendChild(td("Total"));
        tot.appendChild(money(t.base));
        tot.appendChild(money(t.bata));
        tot.appendChild(money(t.halt));
        tot.appendChild(money(t.gross));
        var totDed = money(t.otherDeductions);
        if (t.shortfall) totDed.appendChild(el("span", "sub2", M.rupees(t.shortfall) + " carried forward"));
        tot.appendChild(totDed);
        tot.appendChild(money(t.tds));
        tot.appendChild(money(t.recovered));
        tot.appendChild(money(t.net));
        tot.appendChild(money(t.advanceOut));
        tot.appendChild(td(""));
        body.appendChild(tot);
      }
      labelCells("payday-table");
      byId("payday-empty").hidden = sum.payslips.length > 0;
    }, fail);
  }

  /* ---------- payslip ---------- */

  function table(rows, total) {
    var t = el("table", "breakdown");
    var body = el("tbody");
    rows.forEach(function (r) {
      var tr = el("tr");
      tr.appendChild(td(r[0]));
      tr.appendChild(money(r[1]));
      body.appendChild(tr);
    });
    if (total) {
      var tr = el("tr", "total");
      tr.appendChild(td(total[0]));
      tr.appendChild(money(total[1]));
      body.appendChild(tr);
    }
    t.appendChild(body);
    return t;
  }

  function renderPayslip() {
    var out = byId("slip-body");
    function empty() { clear(out); byId("slip-text").value = ""; byId("slip-wa").href = "#"; }
    empty();
    if (!driverId()) { out.appendChild(el("p", "empty", "Add a driver first.")); return; }
    latest("api/payslip" + q({ driver: driverId(), month: month() }), function (r) {
      empty();
      var p = r.payslip;
      var head = el("div", "result-primary");
      head.appendChild(el("div", "k", "Net pay · " + p.driver.name + " · " + p.monthLabel));
      head.appendChild(el("div", "v", M.rupees(p.net)));
      head.appendChild(el("div", "sub", "Gross " + M.rupees(p.gross) + " · advance carried forward " + M.rupees(p.advance.closing)));
      out.appendChild(head);

      p.warnings.forEach(function (w) { out.appendChild(el("p", "warnline", w)); });

      var cols = el("div", "slipcols");
      var left = el("div"), right = el("div");
      left.appendChild(el("h3", "sub", "Earnings"));
      var earn = [];
      if (p.base) earn.push(["Base pay", p.base]);
      if (p.trips.length) earn.push(["Trip bata (" + p.trips.length + (p.trips.length === 1 ? " trip, " : " trips, ") + p.tripDays + (p.tripDays === 1 ? " day)" : " days)"), p.bata]);
      if (p.halt) earn.push(["Halt allowance (" + p.haltNights + " nights)", p.halt]);
      p.additions.forEach(function (a) { earn.push([a.label, a.amount]); });
      left.appendChild(table(earn, ["Gross", p.gross]));

      right.appendChild(el("h3", "sub", "Deductions"));
      var ded = p.deductions.map(function (d) { return [d.label, d.amount]; });
      if (p.tds.amount) ded.push(["TDS", p.tds.amount]);
      ded.push(["Advance recovered", p.advance.recovered]);
      if (p.advance.shortfall) ded.push(["Not taken this month, carried forward", -p.advance.shortfall]);
      if (p.advance.refunded) ded.push(["Excess repayment returned (added)", -p.advance.refunded]);
      right.appendChild(table(ded, ["Net pay", p.net]));
      right.appendChild(el("p", "note", "Deduction cap this month: " + M.rupees(p.cap) + ". " + p.capNote));
      cols.appendChild(left);
      cols.appendChild(right);
      out.appendChild(cols);

      out.appendChild(el("h3", "sub", "Advance (udhaar)"));
      var a = p.advance;
      out.appendChild(table([["Opening balance", a.opening], ["Given this month", a.given], ["Repaid in cash", -a.repaid],
        ["Recovered from pay", -a.recovered], ["Unpaid deductions added", a.shortfall], ["Excess repayment handed back", a.refunded]],
        ["Carried forward", a.closing]));

      out.appendChild(el("h3", "sub", "TDS on contract payments"));
      var tds = el("p", "note", p.tds.reason + (p.tds.applies ? " " + p.tds.fy + ": paid before this month " + M.rupees(p.tds.paidBefore) +
        "; this month " + M.rupees(p.tds.payment) + (p.tds.amount ? "; TDS at " + (p.tds.rateBp / 100) + "% on " + M.rupees(p.tds.base) +
        (p.tds.catchUpBase ? " (including " + M.rupees(p.tds.catchUpBase) + " paid earlier without TDS)" : "") + " = " + M.rupees(p.tds.amount) : "") + ". " + p.tds.rule + "." : ""));
      out.appendChild(tds);

      byId("slip-text").value = r.text;
      byId("slip-wa").href = r.whatsapp;
    }, function (err) {
      empty();
      out.appendChild(el("p", "empty", err.message));
    });
  }

  byId("slip-copy").addEventListener("click", function () {
    var text = byId("slip-text");
    if (!text.value) return;
    var done = function () { flash("Payslip copied. Paste it into WhatsApp or SMS.", "ok"); };
    if (navigator.clipboard && navigator.clipboard.writeText) {
      navigator.clipboard.writeText(text.value).then(done, function () { text.select(); document.execCommand("copy"); done(); });
    } else {
      text.select();
      document.execCommand("copy");
      done();
    }
  });

  /* ---------- entries ---------- */

  var kindLabels = { trip: "Trip", advance: "Advance given", repayment: "Repaid in cash", fuel: "Fuel adjustment", allowance: "Addition", deduction: "Deduction" };

  function syncEntryForm() {
    var kind = byId("e-kind").value;
    byId("e-trip").hidden = kind !== "trip";
    byId("e-money").hidden = kind === "trip";
    byId("e-fuel-dir").hidden = kind !== "fuel";
    byId("e-amount-label").textContent = { advance: "Amount given", repayment: "Amount repaid", fuel: "Amount", allowance: "Amount added", deduction: "Amount taken off" }[kind] || "Amount";
  }
  byId("e-kind").addEventListener("change", syncEntryForm);

  function resetEntryForm() {
    editingEntry = "";
    byId("entry-form").reset();
    byId("e-cancel").hidden = true;
    byId("e-save").textContent = "Save the entry";
    defaultEntryDate();
    defaultRates();
    syncEntryForm();
  }

  function defaultEntryDate() {
    var m = month();
    byId("e-date").value = state && state.today.slice(0, 7) === m ? state.today : (m ? m + "-01" : "");
  }
  function defaultRates() {
    var d = driver(driverId());
    byId("e-bata").value = d ? M.plain(d.bataPerDay) : "0";
    byId("e-halt").value = d ? M.plain(d.haltPerNight) : "0";
  }

  function renderEntries() {
    var d = driver(driverId());
    if (!editingEntry) { defaultEntryDate(); defaultRates(); }
    byId("entries-who").textContent = d ? d.name + ", " + month() : "—";
    var body = byId("entries-table").querySelector("tbody");
    clear(body);
    var rows = state.entries.filter(function (e) { return e.driverId === driverId() && e.date.slice(0, 7) === month(); });
    rows.forEach(function (e) {
      var tr = el("tr");
      tr.appendChild(td(e.date, "mono"));
      tr.appendChild(td(kindLabels[e.kind] || e.kind));
      var detail;
      var amt;
      if (e.kind === "trip") {
        var bata = e.bataFixed ? e.bataFixed : (e.days || 0) * (e.bataPerDay || 0);
        var halt = (e.haltNights || 0) * (e.haltPerNight || 0);
        detail = (e.route || "Trip") + " · " + (e.days || 0) + " days" + (e.bataFixed ? " (flat bata)" : " × " + M.rupees(e.bataPerDay || 0)) +
          (e.haltNights ? " · " + e.haltNights + " nights × " + M.rupees(e.haltPerNight) : "");
        amt = bata + halt;
      } else {
        detail = e.note || "";
        amt = e.amount;
      }
      tr.appendChild(td(detail));
      tr.appendChild(money(amt));
      var acts = td("", "acts");
      var edit = el("button", null, "Edit");
      edit.type = "button";
      edit.addEventListener("click", function () { editEntry(e); });
      var del = el("button", "danger", "Delete");
      del.type = "button";
      del.addEventListener("click", function () {
        if (!window.confirm("Delete this " + (kindLabels[e.kind] || e.kind).toLowerCase() + " of " + e.date + "?")) return;
        api("DELETE", "api/entry" + q({ id: e.id })).then(function () { flash("Entry deleted.", "ok"); return load(); }).catch(fail);
      });
      acts.appendChild(edit);
      acts.appendChild(del);
      tr.appendChild(acts);
      body.appendChild(tr);
    });
    labelCells("entries-table");
    byId("entries-empty").hidden = rows.length > 0;
  }

  function editEntry(e) {
    editingEntry = e.id;
    byId("e-kind").value = e.kind;
    byId("e-date").value = e.date;
    byId("e-note").value = e.note || "";
    byId("e-route").value = e.route || "";
    byId("e-days").value = e.days || 0;
    byId("e-nights").value = e.haltNights || 0;
    byId("e-bata").value = M.plain(e.bataPerDay || 0);
    byId("e-halt").value = M.plain(e.haltPerNight || 0);
    byId("e-flat").value = e.bataFixed ? M.plain(e.bataFixed) : "";
    byId("e-amount").value = M.plain(Math.abs(e.amount || 0));
    byId("e-fuelsign").value = (e.amount || 0) < 0 ? "-1" : "1";
    byId("e-cancel").hidden = false;
    byId("e-save").textContent = "Save the changes";
    syncEntryForm();
    byId("entry-form").scrollIntoView({ behavior: "smooth", block: "start" });
  }
  byId("e-cancel").addEventListener("click", resetEntryForm);

  byId("entry-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    if (!driverId()) { fail("Add a driver first."); return; }
    var kind = byId("e-kind").value;
    var entry;
    try {
      entry = { id: editingEntry, driverId: driverId(), date: byId("e-date").value, kind: kind, note: byId("e-note").value };
      if (kind === "trip") {
        entry.route = byId("e-route").value;
        entry.days = parseInt(byId("e-days").value || "0", 10);
        entry.haltNights = parseInt(byId("e-nights").value || "0", 10);
        entry.bataPerDay = amount("e-bata", "Bata per day");
        entry.haltPerNight = amount("e-halt", "Halt per night");
        entry.bataFixed = amount("e-flat", "Flat bata");
      } else {
        entry.amount = amount("e-amount", "Amount");
        if (kind === "fuel") entry.amount = entry.amount * parseInt(byId("e-fuelsign").value, 10);
      }
    } catch (err) { fail(err); return; }
    api("PUT", "api/entry", entry).then(function (saved) {
      flash((editingEntry ? "Entry updated: " : "Entry saved: ") + (kindLabels[saved.kind] || saved.kind) + " on " + saved.date + ".", "ok");
      byId("g-month").value = saved.date.slice(0, 7);
      var kindNow = byId("e-kind").value;
      resetEntryForm();
      byId("e-kind").value = kindNow;
      syncEntryForm();
      return load();
    }).catch(fail);
  });

  /* ---------- statement ---------- */

  function renderStatement() {
    var body = byId("statement-table").querySelector("tbody");
    clear(body);
    var empty = byId("statement-empty");
    empty.hidden = true;
    if (!driverId()) { empty.textContent = "Add a driver first."; empty.hidden = false; return; }
    latest("api/statement" + q({ driver: driverId(), month: month() }), function (rows) {
      clear(body);
      rows.forEach(function (r) {
        var tr = el("tr");
        tr.appendChild(td(r.monthLabel));
        tr.appendChild(money(r.advance.opening));
        tr.appendChild(money(r.advance.given));
        tr.appendChild(money(r.advance.repaid));
        tr.appendChild(money(r.advance.recovered));
        tr.appendChild(money(r.advance.shortfall));
        var close = money(r.advance.closing);
        close.className = "num strong";
        tr.appendChild(close);
        tr.appendChild(money(r.net));
        body.appendChild(tr);
      });
      labelCells("statement-table");
    }, function (err) { empty.textContent = err.message; empty.hidden = false; });
  }

  /* ---------- drivers ---------- */

  function renderDrivers() {
    var body = byId("drivers-table").querySelector("tbody");
    clear(body);
    state.drivers.forEach(function (d) {
      var tr = el("tr");
      var name = td(d.name);
      if (d.phone) name.appendChild(el("span", "sub2", d.phone));
      tr.appendChild(name);
      tr.appendChild(td(d.vehicle || ""));
      tr.appendChild(td(d.engagement === "contractor" ? "Contractor" : "Employee"));
      tr.appendChild(money(d.basePerMonth));
      tr.appendChild(money(d.bataPerDay));
      tr.appendChild(money(d.haltPerNight));
      tr.appendChild(td(d.startMonth + (d.endMonth ? " to " + d.endMonth : ""), "mono"));
      var acts = td("", "acts");
      var edit = el("button", null, "Edit");
      edit.type = "button";
      edit.addEventListener("click", function () { editDriver(d); });
      var del = el("button", "danger", "Delete");
      del.type = "button";
      del.addEventListener("click", function () {
        if (!window.confirm("Delete " + d.name + "?")) return;
        api("DELETE", "api/driver" + q({ id: d.id })).then(function () { flash(d.name + " deleted.", "ok"); return load(); }).catch(fail);
      });
      acts.appendChild(edit);
      acts.appendChild(del);
      tr.appendChild(acts);
      body.appendChild(tr);
    });
    labelCells("drivers-table");
    byId("drivers-empty").hidden = state.drivers.length > 0;
    syncDriverForm();
  }

  function syncDriverForm() {
    byId("d-contract").disabled = byId("d-engagement").value !== "contractor";
  }
  byId("d-engagement").addEventListener("change", syncDriverForm);

  function editDriver(d) {
    editingDriver = d.id;
    byId("d-heading").textContent = "Edit " + d.name;
    byId("d-name").value = d.name;
    byId("d-phone").value = d.phone || "";
    byId("d-vehicle").value = d.vehicle || "";
    byId("d-engagement").value = d.engagement;
    byId("d-base").value = M.plain(d.basePerMonth);
    byId("d-bata").value = M.plain(d.bataPerDay);
    byId("d-halt").value = M.plain(d.haltPerNight);
    byId("d-recovery").value = M.plain(d.recoveryPerMonth);
    byId("d-start").value = d.startMonth;
    byId("d-end").value = d.endMonth || "";
    byId("d-payee").value = d.payeeKind || "individual";
    byId("d-pan").checked = !!d.panOnFile;
    byId("d-small").checked = !!d.smallTransporter;
    byId("d-notes").value = d.notes || "";
    byId("d-cancel").hidden = false;
    syncDriverForm();
    byId("driver-form").scrollIntoView({ behavior: "smooth", block: "start" });
  }

  function resetDriverForm() {
    editingDriver = "";
    byId("driver-form").reset();
    byId("d-heading").textContent = "Add a driver";
    byId("d-start").value = month();
    byId("d-cancel").hidden = true;
    syncDriverForm();
  }
  byId("d-cancel").addEventListener("click", resetDriverForm);

  byId("driver-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    var d;
    try {
      d = {
        id: editingDriver,
        name: byId("d-name").value,
        phone: byId("d-phone").value,
        vehicle: byId("d-vehicle").value,
        engagement: byId("d-engagement").value,
        payeeKind: byId("d-payee").value,
        panOnFile: byId("d-pan").checked,
        smallTransporter: byId("d-small").checked,
        basePerMonth: amount("d-base", "Base pay"),
        bataPerDay: amount("d-bata", "Bata per day"),
        haltPerNight: amount("d-halt", "Halt per night"),
        recoveryPerMonth: amount("d-recovery", "Recovery per month"),
        startMonth: byId("d-start").value,
        endMonth: byId("d-end").value,
        notes: byId("d-notes").value
      };
    } catch (err) { fail(err); return; }
    api("PUT", "api/driver", d).then(function (saved) {
      flash(saved.name + " saved.", "ok");
      resetDriverForm();
      return load().then(function () { byId("g-driver").value = saved.id; render(); });
    }).catch(fail);
  });

  /* ---------- settings ---------- */

  function pct(bp) { return M.plain(bp); } // basis points read as a percentage with two decimals

  function fillSettings(s) {
    byId("s-fleet").value = s.fleet || "";
    byId("s-cap").value = s.deductionCapPct;
    byId("s-minwage").value = M.plain(s.minWageMonthly);
    byId("s-minnote").value = s.minWageNote || "";
    byId("s-ind").value = pct(s.tds.individualBp);
    byId("s-oth").value = pct(s.tds.otherBp);
    byId("s-nopan").value = pct(s.tds.noPanBp);
    byId("s-single").value = M.plain(s.tds.singleLimit);
    byId("s-annual").value = M.plain(s.tds.annualLimit);
    byId("s-capfrom").value = s.fullCapFrom;
    var last = s.payers[s.payers.length - 1];
    byId("s-payer").value = last ? last.kind : "";
    byId("s-payerfrom").value = last ? last.from : defaultPayerMonth();
    byId("s-payers").textContent = s.payers.length ? "Answered so far: " + s.payers.map(function (p) {
      return "from " + p.from + ", " + byId("s-payer").querySelector('option[value="' + p.kind + '"]').textContent;
    }).join("; ") + "." : "";
  }

  // A first answer covers the whole financial year when no contract driver has
  // been paid yet; otherwise it starts now, so issued payslips do not change.
  function defaultPayerMonth() {
    if (state.settings.payers.length || state.drivers.some(function (d) { return d.engagement === "contractor"; })) return state.month;
    var y = parseInt(state.month.slice(0, 4), 10);
    return (state.month.slice(5) >= "04" ? y : y - 1) + "-04";
  }
  byId("s-payer").addEventListener("change", function () {
    var last = state.settings.payers[state.settings.payers.length - 1];
    byId("s-payerfrom").value = !this.value && last ? last.from : defaultPayerMonth();
  });

  function payersFromForm() {
    var kind = byId("s-payer").value, from = byId("s-payerfrom").value;
    if (!kind && !state.settings.payers.length) return [];
    if (!from) throw new Error("Say from which month's pay the answer about who pays holds");
    var others = state.settings.payers.filter(function (p) { return p.from !== from; });
    if (kind) return others.concat([{ from: from, kind: kind }]);
    // "Not answered" takes back the answer given for that month.
    if (others.length === state.settings.payers.length) throw new Error("There is no answer from " + from + " to take back. Set the month to the one the answer starts from.");
    return others;
  }

  function saveSettings(s) {
    return api("PUT", "api/settings", s).then(function (st) {
      state = st;
      fillSettings(st.settings);
      renderLawNote();
      render();
      flash("Settings saved.", "ok");
    }).catch(fail);
  }

  byId("s-save").addEventListener("click", function () {
    var s;
    try {
      s = {
        fleet: byId("s-fleet").value,
        deductionCapPct: parseInt(byId("s-cap").value || "0", 10),
        fullCapFrom: byId("s-capfrom").value,
        payers: payersFromForm(),
        minWageMonthly: amount("s-minwage", "Minimum wage"),
        minWageNote: byId("s-minnote").value,
        tds: {
          individualBp: amount("s-ind", "Individual rate"),
          otherBp: amount("s-oth", "Others rate"),
          noPanBp: amount("s-nopan", "No-PAN rate"),
          singleLimit: amount("s-single", "Single-payment limit"),
          annualLimit: amount("s-annual", "Yearly limit")
        }
      };
    } catch (err) { fail(err); return; }
    saveSettings(s);
  });

  byId("s-reset").addEventListener("click", function () {
    var s = copy(state.defaults);
    s.fullCapFrom = state.settings.fullCapFrom;
    s.payers = state.settings.payers;
    s.fleet = byId("s-fleet").value;
    s.minWageMonthly = state.settings.minWageMonthly;
    s.minWageNote = state.settings.minWageNote;
    saveSettings(s);
  });

  syncEntryForm();
  load();
})();
