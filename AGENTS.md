# AGENTS.md

Guidance for AI agents working in this repository.

## Releases

- Only tag, push a tag, or create a GitHub Release when the maintainer asks.
- A release is an annotated `vX.Y.Z` tag pushed to `origin`, and a GitHub Release for that tag.
- Before tagging, rename the `## [Unreleased]` heading in `CHANGELOG.md` to
  `## [vX.Y.Z](https://github.com/neilotoole/jsoncolor/releases/tag/vX.Y.Z)`. Add an
  `## [Unreleased](https://github.com/neilotoole/jsoncolor/compare/vX.Y.Z...HEAD)` heading only
  with the first entry under it, never empty. The README's release badge follows the latest
  GitHub Release by itself.
- The GitHub Release's notes are the body of that version's section of `CHANGELOG.md`: from
  under its level-two heading to the next level-two heading, without the heading itself, and
  with relative links made absolute. Create it after the tag is pushed, with
  `gh release create vX.Y.Z --title vX.Y.Z --verify-tag --notes-file <file>`. Without
  `--title` the release has no title, and with `--verify-tag` a missing tag fails rather than
  being created on the default branch.
