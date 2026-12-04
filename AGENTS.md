# Agent guidance

## Commit messages

- Use Conventional Commits for every commit: `<type>[optional scope][!]: <description>`.
- Follow `commitlint.config.mjs`; keep commit subjects at or below 100 characters.
- Use standard types such as `feat`, `fix`, `docs`, `test`, and `ci`. Write a specific description in the imperative mood.
- Mark breaking changes with `!` after the type or scope, or add a `BREAKING CHANGE: ...` footer.
- Release versioning reads Conventional Commit messages: `feat` selects a minor bump, breaking changes select a major bump, and other commits default to a patch bump. See `internal/releaseversion`.
- Before pushing, review commit subjects and ensure they pass the repository's commit lint workflow.