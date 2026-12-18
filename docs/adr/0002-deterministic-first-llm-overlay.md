# Deterministic view first, LLM overlay streams in

**Status:** amended in v0.8.0. Opening a PR runs no model. The overlay is shown from the cache, and the Reviewer asks for a new one with `g` twice or by changing the analysis settings in `G`. A PR that is easy to read never needs a model run, so it never costs one. The rest still holds: the deterministic view comes first, and the overlay replaces its grouping when it arrives.

On open, the TUI immediately shows a structure computed deterministically from the diff (paths, symbols, file kinds, Noise detection). The LLM-derived Goal and grouping arrive asynchronously, are cached by head SHA, and replace the deterministic grouping when ready. The UI never blocks on the LLM. We rejected an LLM-only design because it makes first paint take seconds to minutes, and a deterministic-only design because it can't capture intent.
