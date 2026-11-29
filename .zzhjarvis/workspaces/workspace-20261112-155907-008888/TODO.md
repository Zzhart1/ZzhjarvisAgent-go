# TODO.md

## Plan Summary

Create a minimal index.html in the workspace whose <title> contains "Hello", then verify with a shell check.

## Acceptance Criteria

- index.html exists in the workspace root
- The file contains a <title> element whose text includes "Hello"
- The HTML is well-formed (has html/head/title structure)
- Verification command actually runs and passes

## Verification Commands

```
test -f index.html && echo EXISTS
grep -o '<title>[^<]*</title>' index.html
grep -qi '<title>[^<]*hello[^<]*</title>' index.html && echo TITLE_OK
```

## Todos

- [!] Check whether index.html already exists in the workspace (read before modify) (todo-1)
  - Blocked: both call_code_agent and call_search_agent fail with 'LLM HTTP 400: Invalid schema for function notepad_read: null is not of type "array"'. No file operations could be performed.
- [!] Create index.html with a valid HTML skeleton and <title> containing Hello (todo-2)
  - Blocked by the same agent infrastructure error; index.html was never created.
- [!] Verify: file exists and title contains Hello via grep (todo-3)
  - Cannot verify: no file exists to check, and no tool available to run shell commands directly.
