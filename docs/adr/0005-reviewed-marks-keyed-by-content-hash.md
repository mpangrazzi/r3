# Reviewed marks are keyed by content hash, not position

A Reviewed mark is stored against a hash of the Change's normalized content (its symbol identity plus its diff lines), not against file and line numbers. This keeps marks valid across rebases and force-pushes, which move lines without changing content, and makes "new since my last review" a set difference. The cost is that any edit to a Change, however trivial, clears its mark. That is the behaviour we want.
