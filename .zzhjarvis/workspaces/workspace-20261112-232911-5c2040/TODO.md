# TODO.md

## Plan Summary

Write a minimal single-paragraph HTML5 probe page and verify its exact contents.

## Acceptance Criteria

- drawer_probe.html exists in workspace root
- Document has <!DOCTYPE html>, <html lang="en">, <head> with <meta charset="utf-8"> and <title>Drawer Probe</title>
- Body contains exactly one <p>Drawer probe line.</p> and nothing else
- No scripts, external resources, or extra elements
- cat drawer_probe.html output reported exactly
- Workspace root contains only drawer_probe.html, TODO.md, NOTEPAD.md

## Verification Commands

```
cat drawer_probe.html
ls -la
```

## Todos

- [x] Inspect workspace root contents (todo-1)
  - Root had only TODO.md plus .zzhjarvis scratch dir.
- [x] Create drawer_probe.html with exact required content (todo-2)
- [x] Verify with cat drawer_probe.html and report exact output (todo-3)
- [x] Confirm workspace root contains only drawer_probe.html, TODO.md, NOTEPAD.md (todo-4)
  - Root contains drawer_probe.html, TODO.md, NOTEPAD.md, plus harness-owned .zzhjarvis/.
