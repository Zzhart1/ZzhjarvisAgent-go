# TODO.md

## Plan Summary

Create a minimal HTML5 probe page directly with Set-Content and verify it.

## Acceptance Criteria

- webui_probe.html exists in workspace root
- Valid minimal HTML5 doc with <title> containing 'Probe'
- Body has exactly one greeting line, no scripts/styles
- No temporary helper files created

## Verification Commands

```
Get-Content webui_probe.html
Test-Path webui_probe.html
```

## Todos

- [x] Write webui_probe.html directly via Set-Content (no helper scripts) (todo-1)
  - Written directly via Set-Content, then rewritten with UTF8Encoding($false) to drop the BOM. No helper scripts.
- [x] Print full contents and confirm existence (todo-2)
  - Full contents printed; Test-Path returned True.
- [x] Verify no temp files left behind (todo-3)
  - Root listing: .zzhjarvis, TODO.md, webui_probe.html only.
