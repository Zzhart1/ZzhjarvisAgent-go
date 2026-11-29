# TODO.md

## Plan Summary

Build a single self-contained amiya.html character intro page with strict no-external-resource and no-blue constraints.

## Acceptance Criteria

- amiya.html exists in workspace root and is the only new file
- Exactly one inline <style> block in head; no <link>, <script>, src=, url(, @import, http/https
- Title is exactly 阿米娅
- Intro paragraph <=100 Chinese chars and contains 罗德岛
- 关键设定 has exactly 3 labeled items
- 时间线 has exactly 4 <li> items
- No blue-family colors; black/white/grey + one warm accent
- Semantic header/main/section/h2/footer, lang=zh-CN, charset, viewport, max-width ~760px centered

## Verification Commands

```
python -c "import re;s=open('amiya.html',encoding='utf-8').read();print(len(re.findall(r'[\u4e00-\u9fff]',s)))"
grep -c '<li' amiya.html
```

## Todos

- [x] Count intro paragraph characters and trim if needed (todo-1)
  - 65 chars total incl. punctuation, 60 CJK chars — under 100, keep as-is.
- [x] Write amiya.html with full structure and styles (todo-2)
- [x] Verify constraints with grep/script checks (todo-3)
  - All checks passed: title, 65-char intro, 4 li, 3 dt/dd, no http/link/script/src=/url(/@import/blue, only grey+black+white+#8b1a1a.
- [x] Clean up temp files and report findings (todo-4)
  - Scratch dir removed; workspace root contains only amiya.html and TODO.md.
