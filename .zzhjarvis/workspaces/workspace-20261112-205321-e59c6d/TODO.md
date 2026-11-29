# TODO.md

## Plan Summary

Confirm amiya.html exists with correct content and footer source links; fix anything missing, then verify with file_read.

## Acceptance Criteria

- amiya.html exists in workspace
- Single file with inline CSS, black text on white background
- Body introduces Amiya covering race, class, organization, CV
- Footer lists cited source links as external <a href> anchors
- file_read confirms footer source links present

## Verification Commands

```
python -c "import re,pathlib; p=pathlib.Path('amiya.html'); assert p.exists(), 'missing'; t=p.read_text(encoding='utf-8'); assert 'Amiya' in t, 'title'; assert len(re.findall(r'<a ', t))>=2, 'need >=2 links'; print('OK')"
```

## Todos

- [x] Inspect current amiya.html content and footer (todo-1)
- [ ] Fix/complete content and footer source links if needed (todo-2)
- [ ] Verify with file_read that footer contains source links (todo-3)
