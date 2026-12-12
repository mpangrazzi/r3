# A Change is a symbol, found with tree-sitter (cgo)

The navigation unit below a Theme is the modified symbol (function, method, type), found by parsing both sides of each file with tree-sitter. Edits outside any symbol, and files in languages without a bundled grammar, fall back to diff hunks. Raw hunks would avoid the cgo dependency and its cross-compilation cost, but they split one logical change into several and merge unrelated ones. Reviewing by symbol is the point of the tool.

We use the official `github.com/tree-sitter/go-tree-sitter` bindings, pinned to a commit because releases are rarely tagged, plus one module per grammar. TypeScript and TSX are separate languages. We rejected `smacker/go-tree-sitter` despite its bundled grammars because it is unmaintained.
