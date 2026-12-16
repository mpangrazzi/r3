# r3

Terminal tool for reviewing GitHub PRs by intent. Go, Bubble Tea v2, tree-sitter (cgo).

- Vocabulary: `GLOSSARY.md`. UI text uses these terms (Code Area, Change, Goal, Insight, Finding...), and the colour palette is "colors", never "theme".
- Decisions: `docs/adr/`. Spec (stories, contracts, known limits): `docs/spec.md`. Facts and spikes: `docs/research/`. User-facing docs: `README.md` (short) and `docs/{install,usage,configuration,how-it-works,development}.md` (detail).
- Two test seams (spec, Testing Decisions): the App seam in `internal/apptest` (real git repo, fake `gh`/`claude` on PATH, assert on the frame) and the pure Analysis seam in `internal/analysis`.
- `internal/analysis` stays pure: no `os/exec`, network or disk.
- Check before handing back: `gofmt -l .`, `go vet ./...`, `go test ./...` (about 2.5 minutes; `TestLargePRBudgets` holds the performance budgets).
