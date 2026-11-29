/* eslint-disable */
/**
 * runtime_test.js — headless runtime verification for ui_probe.html
 *
 * No puppeteer/playwright available, so we hand-roll a minimal DOM stub and
 * execute the page's inline <script> inside a Node `vm` context.
 *
 * Usage:  node .zzhjarvis/scratch/runtime_test.js
 * Exit:   0 = all assertions passed, 1 = at least one assertion failed
 */

"use strict";

const fs = require("fs");
const path = require("path");
const vm = require("vm");

const WORKSPACE = path.resolve(__dirname, "..", "..");
const PAGE = process.env.PROBE_PAGE || path.join(WORKSPACE, "ui_probe.html");

/* ------------------------------------------------------------------ *
 * Assertion bookkeeping
 * ------------------------------------------------------------------ */

const results = [];
function check(label, ok, detail) {
  results.push({ label, ok: !!ok, detail: detail || "" });
  const tag = ok ? "PASS" : "FAIL";
  console.log(`[${tag}] ${label}${detail ? "  ->  " + detail : ""}`);
  return !!ok;
}

/* ------------------------------------------------------------------ *
 * Minimal DOM stub
 * ------------------------------------------------------------------ */

function makeStyle() {
  // Plain object is enough: the page only assigns style.width.
  return {};
}

function makeClassList(el) {
  return {
    add(...names) {
      const set = new Set(String(el.className || "").split(/\s+/).filter(Boolean));
      names.forEach((n) => set.add(n));
      el.className = Array.from(set).join(" ");
    },
    remove(...names) {
      const set = new Set(String(el.className || "").split(/\s+/).filter(Boolean));
      names.forEach((n) => set.delete(n));
      el.className = Array.from(set).join(" ");
    },
    contains(name) {
      return String(el.className || "").split(/\s+/).includes(name);
    },
    toggle(name, force) {
      const has = this.contains(name);
      const want = force === undefined ? !has : !!force;
      if (want) this.add(name);
      else this.remove(name);
      return want;
    }
  };
}

/**
 * @param {string} tagName
 * @param {object} opts  { canvasMode: "ok" | "throw" | "null" }
 */
function createElement(tagName, opts) {
  const el = {
    tagName: String(tagName).toUpperCase(),
    nodeType: 1,
    id: "",
    className: "",
    textContent: "",
    hidden: false,
    disabled: false,
    width: 0,
    height: 0,
    style: makeStyle(),
    attributes: {},
    children: [],
    parentNode: null,
    firstChild: null,
    listeners: {},
    _canvasMode: (opts && opts.canvasMode) || "ok"
  };

  el.classList = makeClassList(el);

  el.appendChild = function (child) {
    if (!child) return child;
    child.parentNode = el;
    el.children.push(child);
    el.firstChild = el.children[0] || null;
    return child;
  };

  el.removeChild = function (child) {
    const i = el.children.indexOf(child);
    if (i === -1) throw new Error("removeChild: node is not a child");
    el.children.splice(i, 1);
    child.parentNode = null;
    el.firstChild = el.children[0] || null;
    return child;
  };

  el.insertBefore = function (child, ref) {
    const i = ref ? el.children.indexOf(ref) : -1;
    if (i === -1) return el.appendChild(child);
    el.children.splice(i, 0, child);
    child.parentNode = el;
    el.firstChild = el.children[0] || null;
    return child;
  };

  el.setAttribute = function (name, value) {
    el.attributes[name] = String(value);
    if (name === "id") el.id = String(value);
    if (name === "class") el.className = String(value);
  };
  el.getAttribute = function (name) {
    return Object.prototype.hasOwnProperty.call(el.attributes, name)
      ? el.attributes[name]
      : null;
  };
  el.removeAttribute = function (name) {
    delete el.attributes[name];
  };
  el.hasAttribute = function (name) {
    return Object.prototype.hasOwnProperty.call(el.attributes, name);
  };

  el.addEventListener = function (type, fn) {
    (el.listeners[type] = el.listeners[type] || []).push(fn);
  };
  el.removeEventListener = function (type, fn) {
    const arr = el.listeners[type] || [];
    const i = arr.indexOf(fn);
    if (i !== -1) arr.splice(i, 1);
  };
  el.dispatchEvent = function (event) {
    const evt = event || { type: "event", target: el, preventDefault() {}, stopPropagation() {} };
    (el.listeners[evt.type] || []).slice().forEach((fn) => fn.call(el, evt));
    return true;
  };
  el.click = function () {
    return el.dispatchEvent({ type: "click", target: el, preventDefault() {}, stopPropagation() {} });
  };

  el.querySelector = function () { return null; };
  el.querySelectorAll = function () { return []; };
  el.focus = function () {};
  el.blur = function () {};

  // Canvas surface
  el.getContext = function (kind) {
    if (el._canvasMode === "throw") {
      throw new Error("canvas stub: getContext exploded on purpose");
    }
    if (el._canvasMode === "null") return null;
    if (kind === "2d") {
      return {
        fillStyle: "",
        fillRect() {},
        getImageData() {
          // Matches the page's expected "#2f6fed" -> 47,111,237,255
          return { data: [47, 111, 237, 255], width: 1, height: 1 };
        }
      };
    }
    if (kind === "webgl2" || kind === "webgl" || kind === "experimental-webgl") {
      return {
        VERSION: 0x1f02,
        VENDOR: 0x1f00,
        RENDERER: 0x1f01,
        getParameter(p) {
          if (p === 0x1f02) return "WebGL 2.0 (stub)";
          if (p === 0x1f00) return "StubVendor";
          if (p === 0x1f01) return "StubRenderer";
          return null;
        },
        getExtension() { return null; }
      };
    }
    return null;
  };

  return el;
}

function createTextNode(text) {
  return {
    nodeType: 3,
    textContent: String(text),
    parentNode: null,
    children: [],
    appendChild() { throw new Error("text node cannot have children"); }
  };
}

/* ------------------------------------------------------------------ *
 * localStorage stub (Map-backed, real semantics)
 * ------------------------------------------------------------------ */

function makeLocalStorage() {
  const map = new Map();
  return {
    get length() { return map.size; },
    key(i) { return Array.from(map.keys())[i] ?? null; },
    getItem(k) {
      const key = String(k);
      return map.has(key) ? map.get(key) : null;
    },
    setItem(k, v) { map.set(String(k), String(v)); },
    removeItem(k) { map.delete(String(k)); },
    clear() { map.clear(); },
    _map: map
  };
}

/* ------------------------------------------------------------------ *
 * Console recorder
 * ------------------------------------------------------------------ */

function makeConsoleRecorder() {
  const calls = [];
  const record = (level) => (...args) => {
    calls.push({ level, args: args.map((a) => {
      try { return typeof a === "string" ? a : JSON.stringify(a); }
      catch (_) { return String(a); }
    }) });
  };
  return {
    calls,
    api: {
      log: record("log"),
      info: record("info"),
      debug: record("debug"),
      warn: record("warn"),
      error: record("error"),
      trace: record("trace"),
      dir: record("dir"),
      table: record("table"),
      group: record("group"),
      groupEnd: record("groupEnd"),
      time: record("time"),
      timeEnd: record("timeEnd"),
      assert: record("assert")
    }
  };
}

/* ------------------------------------------------------------------ *
 * Page loading
 * ------------------------------------------------------------------ */

function extractInlineScripts(html) {
  const scripts = [];
  const re = /<script\b([^>]*)>([\s\S]*?)<\/script>/gi;
  let m;
  while ((m = re.exec(html)) !== null) {
    const attrs = m[1] || "";
    if (/\bsrc\s*=/i.test(attrs)) continue; // external, skip
    scripts.push(m[2]);
  }
  return scripts;
}

/**
 * Build a fresh sandbox + run the page script.
 * @param {object} options { canvasMode }
 */
function loadPage(options) {
  const opts = options || {};
  const html = fs.readFileSync(PAGE, "utf8");
  const scripts = extractInlineScripts(html);
  if (scripts.length === 0) throw new Error("no inline <script> found in ui_probe.html");

  const consoleRec = makeConsoleRecorder();
  const localStorage = makeLocalStorage();

  // Pre-register the elements the page looks up by id.
  const registry = new Map();
  const ids = [
    "run-probe", "clear-probe", "probe-results", "probe-empty",
    "probe-summary", "progress-bar", "progress-track", "progress-label"
  ];
  ids.forEach((id) => {
    const el = createElement(id === "probe-results" ? "div" : "div", opts);
    el.id = id;
    registry.set(id, el);
  });
  // The results container starts with the empty-state paragraph as a child.
  const resultsEl = registry.get("probe-results");
  const emptyEl = registry.get("probe-empty");
  emptyEl.className = "empty";
  resultsEl.appendChild(emptyEl);

  const document = {
    readyState: "complete",
    getElementById(id) { return registry.get(id) || null; },
    createElement(tag) { return createElement(tag, opts); },
    createTextNode(text) { return createTextNode(text); },
    querySelector() { return null; },
    querySelectorAll() { return []; },
    addEventListener() {},
    removeEventListener() {},
    body: createElement("body", opts),
    documentElement: createElement("html", opts)
  };

  const rafQueue = [];
  const timers = [];
  let timerSeq = 0;
  let clock = 0;

  const sandbox = {
    console: consoleRec.api,
    document,
    navigator: {
      userAgent: "Mozilla/5.0 (Node vm DOM stub) HeadlessProbe/1.0",
      cookieEnabled: true,
      language: "en-US",
      platform: "stub"
    },
    screen: { width: 1920, height: 1080, availWidth: 1920, availHeight: 1040 },
    localStorage,
    performance: {
      now() { clock += 0.37; return clock; }
    },
    setTimeout(fn, ms) {
      const id = ++timerSeq;
      timers.push({ id, fn, ms: ms || 0 });
      return id;
    },
    clearTimeout(id) {
      const i = timers.findIndex((t) => t.id === id);
      if (i !== -1) timers.splice(i, 1);
    },
    setInterval(fn, ms) { return sandbox.setTimeout(fn, ms); },
    clearInterval(id) { return sandbox.clearTimeout(id); },
    requestAnimationFrame(fn) {
      rafQueue.push(fn);
      return rafQueue.length;
    },
    cancelAnimationFrame() {},
    Date,
    Math,
    JSON,
    Promise,
    Object,
    Array,
    String,
    Number,
    Boolean,
    Error,
    TypeError,
    isNaN,
    parseFloat,
    parseInt,
    encodeURIComponent,
    decodeURIComponent
  };

  sandbox.window = sandbox;
  sandbox.self = sandbox;
  sandbox.globalThis = sandbox;
  sandbox.window.innerWidth = 1280;
  sandbox.window.innerHeight = 800;
  sandbox.window.devicePixelRatio = 2;
  sandbox.window.screen = sandbox.screen;
  sandbox.window.localStorage = localStorage;
  sandbox.window.performance = sandbox.performance;
  sandbox.window.requestAnimationFrame = sandbox.requestAnimationFrame;
  sandbox.window.setTimeout = sandbox.setTimeout;
  sandbox.window.clearTimeout = sandbox.clearTimeout;
  sandbox.window.fetch = function fetch() { return Promise.resolve(); };
  sandbox.window.AbortController = function AbortController() { this.abort = function () {}; };
  sandbox.fetch = sandbox.window.fetch;
  sandbox.AbortController = sandbox.window.AbortController;

  const context = vm.createContext(sandbox);

  scripts.forEach((src, i) => {
    const script = new vm.Script(src, { filename: `ui_probe.html#inline-script-${i + 1}` });
    script.runInContext(context, { timeout: 10000 });
  });

  // Drain the macrotask/microtask queues until the page goes quiet.
  async function drain(maxIterations) {
    const limit = maxIterations || 5000;
    let iterations = 0;
    for (;;) {
      if (iterations++ > limit) throw new Error("drain(): queue never went quiet (possible infinite loop)");
      // flush microtasks
      await new Promise((r) => setImmediate(r));
      if (rafQueue.length) {
        const fns = rafQueue.splice(0, rafQueue.length);
        fns.forEach((fn) => fn(clock));
        continue;
      }
      if (timers.length) {
        timers.sort((a, b) => a.ms - b.ms || a.id - b.id);
        const t = timers.shift();
        clock += t.ms;
        t.fn();
        continue;
      }
      break;
    }
  }

  return {
    sandbox,
    document,
    registry,
    consoleRec,
    localStorage,
    drain,
    resultsEl,
    summaryEl: registry.get("probe-summary"),
    runBtn: registry.get("run-probe"),
    clearBtn: registry.get("clear-probe"),
    progressLabel: registry.get("progress-label"),
    progressBar: registry.get("progress-bar"),
    progressTrack: registry.get("progress-track")
  };
}

/* ------------------------------------------------------------------ *
 * Helpers for inspecting rendered rows
 * ------------------------------------------------------------------ */

function rowsOf(resultsEl) {
  return resultsEl.children.filter(
    (c) => c.nodeType === 1 && String(c.className || "").split(/\s+/).includes("row")
  );
}

function childByClass(el, cls) {
  return el.children.find(
    (c) => c.nodeType === 1 && String(c.className || "").split(/\s+/).includes(cls)
  );
}

function textOf(node) {
  if (!node) return "";
  if (node.nodeType === 3) return node.textContent;
  let out = node.textContent || "";
  (node.children || []).forEach((c) => { out += textOf(c); });
  return out;
}

function badgeStatus(row) {
  const badge = childByClass(row, "badge");
  return badge ? String(badge.textContent || "").trim() : "";
}

/* ------------------------------------------------------------------ *
 * Scenario 1: normal run
 * ------------------------------------------------------------------ */

async function scenarioNormal() {
  console.log("\n=== Scenario 1: normal run (canvas stub healthy) ===");
  const page = loadPage({ canvasMode: "ok" });

  const handler = (page.runBtn.listeners.click || [])[0];
  check("click handler registered on #run-probe", typeof handler === "function",
    typeof handler === "function" ? "1 listener" : "no listener found");

  if (typeof handler === "function") {
    page.runBtn.dispatchEvent({ type: "click", target: page.runBtn, preventDefault() {}, stopPropagation() {} });
  } else {
    // Fallback: the IIFE exposes nothing, so re-dispatch is the only route.
    throw new Error("cannot reach run function: no click handler on #run-probe");
  }

  await page.drain();

  // --- assertion 1: no console.error / console.warn
  const bad = page.consoleRec.calls.filter((c) => c.level === "error" || c.level === "warn");
  check("no console.error / console.warn recorded", bad.length === 0,
    bad.length === 0
      ? `${page.consoleRec.calls.length} console call(s), all non-error/warn`
      : JSON.stringify(bad));

  // --- assertion 2: one row per probe (expect 8)
  const rows = rowsOf(page.resultsEl);
  check("results container has one row per probe (expect 8)", rows.length === 8,
    `rows=${rows.length}`);

  // --- assertion 3: every row has PASS/FAIL/WARN status
  const statuses = rows.map(badgeStatus);
  const validStatuses = new Set(["PASS", "FAIL", "WARN"]);
  const allValid = statuses.length > 0 && statuses.every((s) => validStatuses.has(s));
  check("every row has status PASS/FAIL/WARN", allValid, `statuses=[${statuses.join(", ")}]`);

  // --- assertion 4: summary text pattern
  const summaryText = textOf(page.summaryEl).replace(/\s+/g, " ").trim();
  const summaryRe = /\d+ passed, \d+ failed, \d+ warnings/;
  check("summary matches /\\d+ passed, \\d+ failed, \\d+ warnings/", summaryRe.test(summaryText),
    JSON.stringify(summaryText));

  // Extra sanity (reported, not part of the required five)
  const counts = { PASS: 0, FAIL: 0, WARN: 0 };
  statuses.forEach((s) => { if (counts[s] !== undefined) counts[s] += 1; });
  const expectedSummary = `${counts.PASS} passed, ${counts.FAIL} failed, ${counts.WARN} warnings`;
  check("summary counts agree with rendered badges", summaryText.startsWith(expectedSummary),
    `expected prefix ${JSON.stringify(expectedSummary)}`);

  check("summary element is visible (hidden=false)", page.summaryEl.hidden === false,
    `hidden=${page.summaryEl.hidden}`);

  check("progress label ends at 'Done'", page.progressLabel.textContent === "Done",
    JSON.stringify(page.progressLabel.textContent));

  check("progress bar reached 100%", page.progressBar.style.width === "100%",
    JSON.stringify(page.progressBar.style.width));

  check("aria-busy reset to false", page.resultsEl.getAttribute("aria-busy") === "false",
    JSON.stringify(page.resultsEl.getAttribute("aria-busy")));

  check("run button re-enabled after run", page.runBtn.disabled === false,
    `disabled=${page.runBtn.disabled}`);

  check("localStorage probe cleaned up its test key",
    page.localStorage.getItem("__ui_probe_test__") === null,
    `keys=[${Array.from(page.localStorage._map.keys()).join(",")}]`);

  // Row detail dump for the report
  console.log("  rendered rows:");
  rows.forEach((r, i) => {
    const name = textOf(childByClass(r, "row-name"));
    const value = textOf(childByClass(r, "row-value"));
    const time = textOf(childByClass(r, "row-time"));
    console.log(`    ${i + 1}. [${badgeStatus(r)}] ${name} :: ${value} (${time})`);
  });
  console.log(`  summary: ${summaryText}`);

  return { rows, statuses, summaryText };
}

/* ------------------------------------------------------------------ *
 * Scenario 2: a probe throws -> FAIL, run still completes
 * ------------------------------------------------------------------ */

async function scenarioThrowingProbe() {
  console.log("\n=== Scenario 2: canvas getContext throws (probe must FAIL, run must complete) ===");
  const page = loadPage({ canvasMode: "throw" });

  const handler = (page.runBtn.listeners.click || [])[0];
  if (typeof handler !== "function") throw new Error("no click handler on #run-probe");

  let dispatchThrew = null;
  try {
    page.runBtn.dispatchEvent({ type: "click", target: page.runBtn, preventDefault() {}, stopPropagation() {} });
    await page.drain();
  } catch (err) {
    dispatchThrew = err;
  }

  check("run did not crash the page when a probe throws", dispatchThrew === null,
    dispatchThrew ? String(dispatchThrew && dispatchThrew.message) : "no exception escaped");

  const rows = rowsOf(page.resultsEl);
  check("run still completes with all 8 rows after a throwing probe", rows.length === 8,
    `rows=${rows.length}`);

  const statuses = rows.map(badgeStatus);
  const validStatuses = new Set(["PASS", "FAIL", "WARN"]);
  check("all rows still carry PASS/FAIL/WARN after a throwing probe",
    statuses.length === 8 && statuses.every((s) => validStatuses.has(s)),
    `statuses=[${statuses.join(", ")}]`);

  // The canvas probe is #6 ("Canvas 2D pixel read"); WebGL (#7) also calls
  // getContext and is wrapped in its own try/catch, so it must FAIL too.
  const canvasRow = rows.find((r) => /Canvas 2D pixel read/.test(textOf(childByClass(r, "row-name"))));
  const canvasStatus = canvasRow ? badgeStatus(canvasRow) : "(row missing)";
  const canvasValue = canvasRow ? textOf(childByClass(canvasRow, "row-value")) : "";
  check("throwing probe is rendered as FAIL (not a crash)", canvasStatus === "FAIL",
    `status=${canvasStatus} value=${JSON.stringify(canvasValue)}`);
  check("FAIL row carries the thrown error message", /threw:/.test(canvasValue),
    JSON.stringify(canvasValue));

  const webglRow = rows.find((r) => /WebGL support/.test(textOf(childByClass(r, "row-name"))));
  const webglStatus = webglRow ? badgeStatus(webglRow) : "(row missing)";
  check("WebGL probe (own try/catch) also degrades to FAIL", webglStatus === "FAIL",
    `status=${webglStatus}`);

  // Remaining probes must still have run and produced real values.
  const otherRows = rows.filter((r) => r !== canvasRow && r !== webglRow);
  const othersRan = otherRows.length === 6 && otherRows.every((r) => {
    const v = textOf(childByClass(r, "row-value"));
    return v && v !== "\u2026" && v !== "";
  });
  check("remaining 6 probes still produced values", othersRan,
    `others=${otherRows.length}`);

  const summaryText = textOf(page.summaryEl).replace(/\s+/g, " ").trim();
  check("summary still matches the required pattern after a throwing probe",
    /\d+ passed, \d+ failed, \d+ warnings/.test(summaryText), JSON.stringify(summaryText));
  check("summary reports at least 2 failures", /(\d+) failed/.test(summaryText) &&
    Number(summaryText.match(/(\d+) failed/)[1]) >= 2,
    JSON.stringify(summaryText));

  const bad = page.consoleRec.calls.filter((c) => c.level === "error" || c.level === "warn");
  check("throwing probe produced no console.error / console.warn", bad.length === 0,
    bad.length === 0 ? "clean" : JSON.stringify(bad));

  console.log("  rendered rows:");
  rows.forEach((r, i) => {
    const name = textOf(childByClass(r, "row-name"));
    const value = textOf(childByClass(r, "row-value"));
    console.log(`    ${i + 1}. [${badgeStatus(r)}] ${name} :: ${value}`);
  });
  console.log(`  summary: ${summaryText}`);
}

/* ------------------------------------------------------------------ *
 * Scenario 3: Clear button restores the empty state
 * ------------------------------------------------------------------ */

async function scenarioClear() {
  console.log("\n=== Scenario 3: Clear button restores empty state ===");
  const page = loadPage({ canvasMode: "ok" });
  page.runBtn.dispatchEvent({ type: "click", target: page.runBtn, preventDefault() {}, stopPropagation() {} });
  await page.drain();

  const before = rowsOf(page.resultsEl).length;
  page.clearBtn.dispatchEvent({ type: "click", target: page.clearBtn, preventDefault() {}, stopPropagation() {} });

  const after = rowsOf(page.resultsEl).length;
  const emptyPresent = page.resultsEl.children.some(
    (c) => c.nodeType === 1 && String(c.className || "").split(/\s+/).includes("empty")
  );
  check("Clear removes all result rows", before === 8 && after === 0, `before=${before} after=${after}`);
  check("Clear restores the empty-state paragraph", emptyPresent, `emptyPresent=${emptyPresent}`);
  check("Clear hides the summary", page.summaryEl.hidden === true, `hidden=${page.summaryEl.hidden}`);
  check("Clear resets progress label to Idle", page.progressLabel.textContent === "Idle",
    JSON.stringify(page.progressLabel.textContent));

  const bad = page.consoleRec.calls.filter((c) => c.level === "error" || c.level === "warn");
  check("Clear produced no console.error / console.warn", bad.length === 0,
    bad.length === 0 ? "clean" : JSON.stringify(bad));
}

/* ------------------------------------------------------------------ *
 * Main
 * ------------------------------------------------------------------ */

(async function main() {
  console.log("ui_probe.html runtime verification (Node vm + hand-rolled DOM stub)");
  console.log("page: " + PAGE);
  console.log("node: " + process.version);

  try {
    await scenarioNormal();
    await scenarioThrowingProbe();
    await scenarioClear();
  } catch (err) {
    check("harness completed without an unexpected exception", false,
      (err && err.stack) || String(err));
  }

  const failed = results.filter((r) => !r.ok);
  console.log("\n=== Summary ===");
  console.log(`${results.length - failed.length} assertion(s) passed, ${failed.length} failed`);
  if (failed.length) {
    failed.forEach((f) => console.log(`  FAILED: ${f.label}  ->  ${f.detail}`));
    process.exitCode = 1;
  } else {
    console.log("ALL ASSERTIONS PASSED");
    process.exitCode = 0;
  }
})();
