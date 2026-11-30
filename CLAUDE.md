# podcastinator

## Release notes

Every change someone using podcastinator would notice gets an entry in `RELEASE_NOTES.md`, in the same branch as the change. Don't wait to be asked.

- Add it under `## Unreleased` at the top, creating that section (just under the intro line) if it isn't there. `make cut` renames it to the version.
- Group entries under `### Added`, `### Changed`, `### Fixed` or `### Removed`, only the ones that apply.
- Write each entry as a bullet that says what changed and why it matters to a user, in the style of the entries already there: the main point in bold for anything significant, then a sentence or two of detail. Say what a user has to do, such as rebuild feeds or update the CI role's policy.
- If a later commit on the branch changes something an Unreleased entry describes, update that entry rather than adding another.
- Leave out changes nobody using the tool would see: refactors, tests, CI.
- Use example names (`example-show`, `my-feed`), never real feeds.
