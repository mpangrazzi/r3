# Ask once per head SHA before running the PR's code

The Tests, Bench and Style Insights execute the Author's code or linter configuration on the Reviewer's machine. Before r3 first runs anything from a PR, it asks for consent, once per head SHA: a new push asks again. The prompt is louder for PRs from forks. We considered sandboxing (`sandbox-exec` or a container), but it is deferred because it is platform-specific and slows every run. Consent is the minimum that keeps "reviewing a PR" from silently meaning "executing a stranger's code".
