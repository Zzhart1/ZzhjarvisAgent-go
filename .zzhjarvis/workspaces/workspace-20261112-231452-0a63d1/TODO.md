# TODO.md

## Plan Summary

Simulate the DOM in Node to runtime-verify ui_probe.html's inline script, then clean up temp files and print listings.

## Acceptance Criteria

- runtime_test.js lives in .zzhjarvis/scratch/ and executes the page's inline script in a vm context with a hand-rolled DOM stub
- All 5 assertion groups print PASS/FAIL and the script exits non-zero on any failure
- No console.error/console.warn recorded during a normal run
- 8 result rows rendered, each with PASS/FAIL/WARN status, summary matches /\d+ passed, \d+ failed, \d+ warnings/
- A throwing probe (getContext throws) is caught and rendered as FAIL while the run still completes
- verify.py, extracted.js and runtime_test.js are deleted; ls -la printed for workspace root and scratch dir
- ui_probe.html unmodified unless a real bug is found

## Verification Commands

```
node .zzhjarvis/scratch/runtime_test.js
ls -la
ls -la .zzhjarvis/scratch/
```

## Todos

- [x] Inspect workspace and read ui_probe.html (todo-1)
  - Workspace has ui_probe.html (19662 B) + TODO.md. Node v22.23.2, Python 3.13.16. Scratch dir does not exist yet.
- [~] Write .zzhjarvis/scratch/runtime_test.js with DOM stub + vm harness (todo-2)
- [ ] Run the harness, iterate until all assertions pass (todo-3)
- [ ] Fix any real bug found in ui_probe.html (only if real) (todo-4)
- [ ] Job B: delete temp files and print ls -la listings (todo-5)
- [ ] Update TODO.md and report (todo-6)
