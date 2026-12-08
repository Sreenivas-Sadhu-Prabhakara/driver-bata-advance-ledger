/* Money in the browser, without floats. The API speaks integer paise; these
 * two functions are the only place rupees typed by a person become paise, and
 * paise become rupees on screen. */
(function (global) {
  "use strict";

  // "1,500.50" → 150050. Returns null for anything that is not an amount with
  // at most two decimal places.
  function toPaise(raw) {
    var s = String(raw === undefined || raw === null ? "" : raw).replace(/[₹,\s]/g, "");
    if (s === "") return 0;
    var m = /^(-?)(\d*)(?:\.(\d{0,2}))?$/.exec(s);
    if (!m || (m[2] === "" && !m[3])) return null;
    var whole = m[2] || "0";
    var frac = ((m[3] || "") + "00").slice(0, 2);
    if (whole.length > 10) return null;
    var v = parseInt(whole, 10) * 100 + parseInt(frac, 10);
    return m[1] ? -v : v;
  }

  function group(n) {
    var d = String(n);
    if (d.length <= 3) return d;
    var head = d.slice(0, -3), tail = d.slice(-3), parts = [];
    while (head.length > 2) { parts.unshift(head.slice(-2)); head = head.slice(0, -2); }
    if (head) parts.unshift(head);
    return parts.join(",") + "," + tail;
  }

  // 12345650 → "₹1,23,456.50"; whole rupees drop the paise.
  function rupees(paise) {
    var v = Number(paise) || 0, sign = v < 0 ? "-" : "";
    v = Math.abs(v);
    var r = Math.floor(v / 100), p = v % 100;
    return sign + "₹" + group(r) + (p ? "." + (p < 10 ? "0" : "") + p : "");
  }

  // 150050 → "1500.50", for putting an amount back into an input.
  function plain(paise) {
    var v = Number(paise) || 0, sign = v < 0 ? "-" : "";
    v = Math.abs(v);
    var p = v % 100;
    return sign + Math.floor(v / 100) + (p ? "." + (p < 10 ? "0" : "") + p : "");
  }

  global.Money = { toPaise: toPaise, rupees: rupees, plain: plain };
})(window);
