# TODO.md

## Plan Summary

Research Amiya from Arknights and build a polished standalone HTML fan page with a python-based verification check.

## Acceptance Criteria

- HTML file exists at workspace/amiya.html
- Contains 'Amiya' in the <title>
- Contains at least 2 external links
- No broken image references (all src attributes non-empty)

## Verification Commands

```
python -c "import re,pathlib; p=pathlib.Path('amiya.html'); assert p.exists(), 'missing'; t=p.read_text(); assert 'Amiya' in t, 'title'; assert len(re.findall(r'<a ', t))>=2, 'need >=2 links'; assert not re.findall(r'src=\"\"', t), 'broken src'; print('OK')"
```

## Todos

- [ ] Research Amiya's character (background, personality, role in Arknights) (todo-1)
- [ ] Design the HTML page structure (hero, profile, abilities, trivia, gallery) (todo-2)
- [ ] Gather image URLs for Amiya (official art or fan art with links) (todo-3)
- [ ] Write the HTML file with inline CSS (todo-4)
- [ ] Verify the page renders correctly with the python check command (todo-5)
