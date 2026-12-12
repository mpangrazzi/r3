# Deterministic view first, LLM overlay streams in

On open, the TUI immediately shows a structure computed deterministically from the diff (paths, symbols, file kinds, Noise detection). The LLM-derived Goal and grouping arrive asynchronously, are cached by head SHA, and replace the deterministic grouping when ready. The UI never blocks on the LLM. We rejected an LLM-only design because it makes first paint take seconds to minutes, and a deterministic-only design because it can't capture intent.
