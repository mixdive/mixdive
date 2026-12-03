## What this changes

<!-- One or two sentences: the behavior before, the behavior after. Link the issue it closes. -->

Closes #

## How it was checked

<!-- Tests added or changed, and what you ran by hand. -->

- [ ] `go vet ./...` and `gofmt -l .` are clean
- [ ] `go test ./...` passes against a MongoDB (no skipped tests)
- [ ] `cd web && npm run build` passes, if the console changed
- [ ] The wire contract (`docs/ingest-api.md`) is updated, if anything a client sends changed
