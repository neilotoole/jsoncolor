# AGENTS.md

Guidance for AI agents working in this repository.

## Releases

- A release is an annotated `vX.Y.Z` tag pushed to `origin`, and a GitHub Release for that tag.
- Add an entry for each release to `CHANGELOG.md`. The GitHub Release's notes are that version's
  section of `CHANGELOG.md`.
- Create the GitHub Release, with `gh release create vX.Y.Z --notes-file <file>`, after the tag is
  pushed.
