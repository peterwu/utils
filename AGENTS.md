## Language and dependencies

- Go, try to use standard library as much as possible to avoid third-party dependencies.

## Code style

- All source lines must be at most 80 characters wide, counting a
  tab as 4 spaces (visual column width). gofmt output is not
  exempt: wrap signatures, conditions, string literals, and comments
  to fit.
- Check with:
  `awk '{ l=$0; gsub(/\t/, "    ", l); if (length(l) > 80) print FILENAME ":" FNR }'`

## Git

- Commit messages: type prefix (docs:, chore:, fix:, ...), lowercase
  imperative subject ≤72 chars, blank line, body wrapped at 80.
  Example: `docs: rename orchestrator agent to conduct`
- Never push unless explicitly asked.

## Builds and tests

- Always run builds/tests in a disposable sandbox; never mutate the real
  working tree or host caches.
