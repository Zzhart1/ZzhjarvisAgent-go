
(function () {
  "use strict";

  /* ------------------------------------------------------------------ *
   * Probe definitions.
   * Each probe is a function that returns { status, value } where status
   * is "PASS" | "FAIL" | "WARN". Throwing is allowed: the runner catches
   * the error and reports it as FAIL with the error message.
   * ------------------------------------------------------------------ */

  function truncate(text, max) {
    var s = String(text);
    return s.length > max ? s.slice(0, max - 1) + "\u2026" : s;
  }

  var probes = [
    {
      name: "User agent",
      run: function () {
        var ua = navigator.userAgent;
        if (!ua) {
          return { status: "FAIL", value: "navigator.userAgent is empty" };
        }
        return { status: "PASS", value: truncate(ua, 160) };
      }
    },
    {
      name: "Screen resolution & DPR",
      run: function () {
        var w = window.screen ? window.screen.width : 0;
        var h = window.screen ? window.screen.height : 0;
        var dpr = window.devicePixelRatio || 1;
        if (!w || !h) {
          return { status: "FAIL", value: "screen dimensions unavailable" };
        }
        var status = dpr >= 1 ? "PASS" : "WARN";
        return {
          status: status,
          value: w + " \u00d7 " + h + " px, DPR " + (Math.round(dpr * 100) / 100)
        };
      }
    },
    {
      name: "Viewport size",
      run: function () {
        var vw = window.innerWidth;
        var vh = window.innerHeight;
        if (!vw || !vh) {
          return { status: "FAIL", value: "viewport size unavailable" };
        }
        var status = vw >= 320 ? "PASS" : "WARN";
        return { status: status, value: vw + " \u00d7 " + vh + " CSS px" };
      }
    },
    {
      name: "localStorage",
      run: function () {
        var key = "__ui_probe_test__";
        var token = "probe-" + Date.now();
        try {
          if (!("localStorage" in window) || window.localStorage === null) {
            return { status: "FAIL", value: "localStorage is not exposed" };
          }
          window.localStorage.setItem(key, token);
          var readBack = window.localStorage.getItem(key);
          window.localStorage.removeItem(key);
          var removed = window.localStorage.getItem(key) === null;
          if (readBack !== token) {
            return { status: "FAIL", value: "write/read mismatch" };
          }
          if (!removed) {
            return { status: "WARN", value: "read/write OK, removeItem did not clear key" };
          }
          return { status: "PASS", value: "write, read and remove succeeded" };
        } catch (err) {
          return {
            status: "FAIL",
            value: "blocked: " + (err && err.message ? err.message : String(err))
          };
        }
      }
    },
    {
      name: "fetch API",
      run: function () {
        var hasFetch = typeof window.fetch === "function";
        var hasAbort = typeof window.AbortController === "function";
        if (!hasFetch) {
          return { status: "FAIL", value: "window.fetch is not a function" };
        }
        if (!hasAbort) {
          return { status: "WARN", value: "fetch present, AbortController missing" };
        }
        return { status: "PASS", value: "fetch + AbortController available" };
      }
    },
    {
      name: "Canvas 2D pixel read",
      run: function () {
        var canvas = document.createElement("canvas");
        canvas.width = 2;
        canvas.height = 2;
        var ctx = canvas.getContext("2d");
        if (!ctx) {
          return { status: "FAIL", value: "getContext('2d') returned null" };
        }
        ctx.fillStyle = "#2f6fed";
        ctx.fillRect(0, 0, 2, 2);
        var data = ctx.getImageData(0, 0, 1, 1).data;
        var r = data[0], g = data[1], b = data[2], a = data[3];
        var expected = "47,111,237,255";
        var actual = r + "," + g + "," + b + "," + a;
        if (actual !== expected) {
          return { status: "WARN", value: "pixel read rgba(" + actual + ")" };
        }
        return { status: "PASS", value: "pixel read rgba(" + actual + ")" };
      }
    },
    {
      name: "WebGL support",
      run: function () {
        var canvas = document.createElement("canvas");
        var gl = null;
        try {
          gl = canvas.getContext("webgl2") || canvas.getContext("webgl") ||
               canvas.getContext("experimental-webgl");
        } catch (err) {
          return {
            status: "FAIL",
            value: "context creation threw: " + (err && err.message ? err.message : String(err))
          };
        }
        if (!gl) {
          return { status: "FAIL", value: "no WebGL context available" };
        }
        var version = gl.getParameter(gl.VERSION) || "unknown version";
        var vendor = gl.getParameter(gl.VENDOR) || "unknown vendor";
        var renderer = gl.getParameter(gl.RENDERER) || "unknown renderer";
        var lose = gl.getExtension("WEBGL_lose_context");
        if (lose && typeof lose.loseContext === "function") {
          lose.loseContext();
        }
        return {
          status: "PASS",
          value: truncate(version + " \u2014 " + vendor + " / " + renderer, 140)
        };
      }
    },
    {
      name: "Cookies enabled",
      run: function () {
        var enabled = navigator.cookieEnabled;
        if (typeof enabled !== "boolean") {
          return { status: "WARN", value: "navigator.cookieEnabled is not a boolean" };
        }
        return {
          status: enabled ? "PASS" : "FAIL",
          value: "navigator.cookieEnabled = " + enabled
        };
      }
    }
  ];

  /* ------------------------------------------------------------------ *
   * DOM references
   * ------------------------------------------------------------------ */

  var runBtn = document.getElementById("run-probe");
  var clearBtn = document.getElementById("clear-probe");
  var resultsEl = document.getElementById("probe-results");
  var emptyEl = document.getElementById("probe-empty");
  var summaryEl = document.getElementById("probe-summary");
  var progressBar = document.getElementById("progress-bar");
  var progressTrack = document.getElementById("progress-track");
  var progressLabel = document.getElementById("progress-label");

  var running = false;

  /* ------------------------------------------------------------------ *
   * Rendering helpers
   * ------------------------------------------------------------------ */

  function badgeClass(status) {
    if (status === "PASS") { return "badge pass"; }
    if (status === "FAIL") { return "badge fail"; }
    if (status === "WARN") { return "badge warn"; }
    return "badge run";
  }

  function makeRow(name) {
    var row = document.createElement("div");
    row.className = "row";

    var nameEl = document.createElement("span");
    nameEl.className = "row-name";
    nameEl.textContent = name;

    var badgeEl = document.createElement("span");
    badgeEl.className = "badge run";
    badgeEl.textContent = "RUN";

    var valueEl = document.createElement("span");
    valueEl.className = "row-value";
    valueEl.textContent = "\u2026";

    var timeEl = document.createElement("span");
    timeEl.className = "row-time";
    timeEl.textContent = "\u2014";

    row.appendChild(nameEl);
    row.appendChild(badgeEl);
    row.appendChild(valueEl);
    row.appendChild(timeEl);

    return { row: row, badge: badgeEl, value: valueEl, time: timeEl };
  }

  function setProgress(done, total) {
    var pct = total > 0 ? Math.round((done / total) * 100) : 0;
    progressBar.style.width = pct + "%";
    progressTrack.setAttribute("aria-valuenow", String(pct));
    progressLabel.textContent = done + " / " + total;
  }

  function resetProgress() {
    progressBar.style.width = "0%";
    progressTrack.setAttribute("aria-valuenow", "0");
    progressLabel.textContent = "Idle";
  }

  function clearResults() {
    while (resultsEl.firstChild) {
      resultsEl.removeChild(resultsEl.firstChild);
    }
    summaryEl.hidden = true;
    summaryEl.textContent = "";
    resetProgress();
  }

  function showEmptyState() {
    var p = document.createElement("p");
    p.className = "empty";
    p.id = "probe-empty";
    p.textContent = "No probes have run yet. Press \u201cRun Probe\u201d to start.";
    resultsEl.appendChild(p);
  }

  function formatMs(ms) {
    if (ms < 10) { return ms.toFixed(2); }
    if (ms < 100) { return ms.toFixed(1); }
    return String(Math.round(ms));
  }

  /* ------------------------------------------------------------------ *
   * Runner
   * ------------------------------------------------------------------ */

  function executeProbe(probe) {
    var started = (window.performance && typeof window.performance.now === "function")
      ? window.performance.now()
      : Date.now();
    var outcome;
    try {
      var raw = probe.run();
      if (!raw || typeof raw !== "object") {
        outcome = { status: "FAIL", value: "probe returned no result object" };
      } else {
        var status = String(raw.status || "").toUpperCase();
        if (status !== "PASS" && status !== "FAIL" && status !== "WARN") {
          status = "WARN";
        }
        outcome = {
          status: status,
          value: raw.value === undefined || raw.value === null ? "(no value)" : String(raw.value)
        };
      }
    } catch (err) {
      var message = err && err.message ? err.message : String(err);
      outcome = { status: "FAIL", value: "threw: " + message };
    }
    var ended = (window.performance && typeof window.performance.now === "function")
      ? window.performance.now()
      : Date.now();
    outcome.elapsed = Math.max(0, ended - started);
    return outcome;
  }

  function nextFrame() {
    return new Promise(function (resolve) {
      if (typeof window.requestAnimationFrame === "function") {
        window.requestAnimationFrame(function () { resolve(); });
      } else {
        window.setTimeout(resolve, 16);
      }
    });
  }

  function runAll() {
    if (running) { return; }
    running = true;
    runBtn.disabled = true;
    clearBtn.disabled = true;
    resultsEl.setAttribute("aria-busy", "true");

    clearResults();
    summaryEl.hidden = true;

    var total = probes.length;
    var counts = { PASS: 0, FAIL: 0, WARN: 0 };
    var index = 0;

    setProgress(0, total);
    progressLabel.textContent = "Starting\u2026";

    function step() {
      if (index >= total) {
        finish();
        return;
      }

      var probe = probes[index];
      var ui = makeRow(probe.name);
      ui.row.classList.add("is-running");
      resultsEl.appendChild(ui.row);
      progressLabel.textContent = "Running " + (index + 1) + " / " + total;

      // Yield to the browser so the "RUN" row and progress are painted
      // before the (synchronous) probe body executes.
      nextFrame().then(function () {
        var result = executeProbe(probe);

        ui.badge.className = badgeClass(result.status);
        ui.badge.textContent = result.status;
        ui.value.textContent = result.value;
        ui.time.textContent = formatMs(result.elapsed) + " ms";
        ui.row.classList.remove("is-running");

        counts[result.status] += 1;
        index += 1;
        setProgress(index, total);

        // Small delay keeps the sequential progress visible and readable.
        window.setTimeout(step, 90);
      });
    }

    function finish() {
      running = false;
      runBtn.disabled = false;
      clearBtn.disabled = false;
      resultsEl.setAttribute("aria-busy", "false");
      progressLabel.textContent = "Done";

      summaryEl.textContent = "";
      var strong = document.createElement("strong");
      strong.textContent = counts.PASS + " passed, " + counts.FAIL + " failed, " +
        counts.WARN + " warnings";
      summaryEl.appendChild(strong);
      summaryEl.appendChild(document.createTextNode(
        " \u2014 " + total + " probes in " + formatMs(
          Array.prototype.reduce.call(
            resultsEl.querySelectorAll(".row-time"),
            function (acc, el) {
              var n = parseFloat(el.textContent);
              return acc + (isNaN(n) ? 0 : n);
            },
            0
          )
        ) + " ms total."
      ));
      summaryEl.hidden = false;
    }

    step();
  }

  /* ------------------------------------------------------------------ *
   * Wiring
   * ------------------------------------------------------------------ */

  runBtn.addEventListener("click", runAll);

  clearBtn.addEventListener("click", function () {
    if (running) { return; }
    clearResults();
    showEmptyState();
  });

  // Keep the viewport probe honest if the window is resized after a run:
  // nothing to do on load, but the progress bar starts at zero.
  resetProgress();
})();
