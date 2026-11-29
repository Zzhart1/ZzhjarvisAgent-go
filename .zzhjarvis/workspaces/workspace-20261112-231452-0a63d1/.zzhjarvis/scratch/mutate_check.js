// Sanity check: prove the harness FAILS when the page is broken.
// Copies ui_probe.html to scratch, injects a bug, points the harness at it.
const fs = require("fs");
const path = require("path");

const root = path.resolve(__dirname, "..", "..");
const src = path.join(root, "ui_probe.html");
const harness = path.join(__dirname, "runtime_test.js");

const mutations = {
  // 1. remove the try/catch around probe.run() -> a throwing probe must crash
  no_try_catch: (html) => html.replace(
    "    try {\n      var raw = probe.run();",
    "    try {\n      var raw = probe.run(); // MUTATED"
  ).replace(
    "    } catch (err) {\n      var message = err && err.message ? err.message : String(err);\n      outcome = { status: \"FAIL\", value: \"threw: \" + message };\n    }",
    "    } catch (err) { throw err; }"
  ),
  // 2. break the summary wording
  bad_summary: (html) => html.replace(
    'counts.PASS + " passed, " + counts.FAIL + " failed, " +',
    'counts.PASS + " ok, " + counts.FAIL + " failed, " +'
  ),
  // 3. drop a probe so only 7 rows render
  drop_probe: (html) => html.replace(
    '      name: "Cookies enabled",',
    '      name: "Cookies enabled (disabled)",\n      skip: true,'
  ).replace(
    "    var total = probes.length;",
    "    probes = probes.filter(function (p) { return !p.skip; });\n    var total = probes.length;"
  ),
  // 4. emit a console.warn
  noisy: (html) => html.replace(
    "  function runAll() {\n    if (running) { return; }",
    "  function runAll() {\n    console.warn(\"noisy mutation\");\n    if (running) { return; }"
  )
};

const which = process.argv[2];
if (!which || !mutations[which]) {
  console.log("usage: node mutate_check.js <" + Object.keys(mutations).join("|") + ">");
  process.exit(2);
}

const html = fs.readFileSync(src, "utf8");
const mutated = mutations[which](html);
if (mutated === html) {
  console.log("MUTATION DID NOT APPLY: " + which);
  process.exit(2);
}

const target = path.join(__dirname, "mutated_page.html");
fs.writeFileSync(target, mutated, "utf8");

// Point the harness at the mutated page via env var override.
const harnessSrc = fs.readFileSync(harness, "utf8").replace(
  'const PAGE = path.join(WORKSPACE, "ui_probe.html");',
  'const PAGE = process.env.PROBE_PAGE || path.join(WORKSPACE, "ui_probe.html");'
);
const harnessCopy = path.join(__dirname, "runtime_test_mutated.js");
fs.writeFileSync(harnessCopy, harnessSrc, "utf8");
console.log("prepared mutated page + harness for: " + which);
