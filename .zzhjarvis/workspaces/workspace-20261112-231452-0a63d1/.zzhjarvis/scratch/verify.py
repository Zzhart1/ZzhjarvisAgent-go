import re, sys, subprocess, os

path = "ui_probe.html"
src = open(path, encoding="utf-8").read()
problems = []

checks = {
    "doctype first": src.lstrip().lower().startswith("<!doctype html>"),
    "html lang=en": '<html lang="en">' in src,
    "meta charset": '<meta charset="utf-8">' in src,
    "viewport meta": 'name="viewport"' in src,
    "title has Probe": bool(re.search(r"<title>[^<]*Probe[^<]*</title>", src)),
    "body tag": "<body>" in src and "</body>" in src,
    "h1 UI Probe": "<h1>UI Probe</h1>" in src,
    "run button id": 'id="run-probe"' in src,
    "clear button id": 'id="clear-probe"' in src,
    "results id": 'id="probe-results"' in src,
    "no document.write": "document.write" not in src,
    "no external http(s) refs": not re.search(r'(src|href)\s*=\s*["\']https?://', src),
    "no <link>": "<link" not in src.lower(),
    "no <script src": "<script src" not in src.lower(),
    "no document.all": "document.all" not in src,
    "no attachEvent": "attachEvent" not in src,
    "no showModalDialog": "showModalDialog" not in src,
    "no unescape(": "unescape(" not in src,
    "no document.createEvent": "document.createEvent" not in src,
    "no window.event": "window.event" not in src,
    "no XMLHttpRequest": "XMLHttpRequest" not in src,
    "no console.* calls": not re.search(r"\bconsole\.", src),
}
for k, v in checks.items():
    if not v:
        problems.append("STRUCT FAIL: " + k)

for tag in ["html", "head", "body", "style", "script", "main", "header", "div", "p", "span", "button"]:
    opens = len(re.findall(r"<%s[\s>]" % tag, src))
    closes = len(re.findall(r"</%s>" % tag, src))
    if opens != closes:
        problems.append("TAG IMBALANCE %s: %d open / %d close" % (tag, opens, closes))

scripts = re.findall(r"<script>(.*?)</script>", src, re.S)
if len(scripts) != 1:
    problems.append("expected exactly 1 inline script, found %d" % len(scripts))
js = scripts[0]
os.makedirs(".zzhjarvis/scratch", exist_ok=True)
open(".zzhjarvis/scratch/extracted.js", "w", encoding="utf-8").write(js)
r = subprocess.run(["node", "--check", ".zzhjarvis/scratch/extracted.js"],
                   capture_output=True, text=True)
if r.returncode != 0:
    problems.append("JS SYNTAX ERROR:\n" + r.stderr)

probe_names = re.findall(r'name:\s*"([^"]+)",\s*\n\s*run:', js)
print("probes found (%d): %s" % (len(probe_names), probe_names))
if len(probe_names) < 6:
    problems.append("fewer than 6 probes")

print("file size: %d bytes" % len(src.encode("utf-8")))
if problems:
    print("\n".join(problems))
    sys.exit(1)
print("ALL STATIC CHECKS PASSED")
