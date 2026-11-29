# TODO.md

## Plan Summary

Create index.html in the workspace with a title containing "Hello" and one greeting line in the body, then verify existence with python.

## Acceptance Criteria

- index.html exists in the workspace root
- <title> contains the word Hello
- Body contains exactly one greeting line
- python check confirms the file exists (exit code 0)

## Verification Commands

```
python -c "import os; print('exists:', os.path.isfile('index.html'))"
grep -i '<title>' index.html
grep -i 'hello' index.html
```

## Todos

- [x] Create index.html with <title>Hello...</title> and a single greeting line in the body (todo-1) (todo-1)
- [~] Run a python check that the file exists and print the result (todo-2) (todo-2)
- [ ] Confirm the python check passed and report (todo-3) (todo-3)
