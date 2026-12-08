# Changelog

## Unreleased

- Document previewing, applying, and verifying public mirror updates through the local HTTPS helper.

- Retire the superseded Gitea GitHub mirror workflow. Public mirrors use the authenticated local sync helper.

## 0.4.0+20261113.22

- **Issue #20:** Bound native Windows fixture directory rename retries for transient delete-pending files/locks without changing production directory ownership or move behavior.
- **Issue #20:** Add explicit prepare/finalize/status root rebinding with schema4 fencing, exact path/identity/high-water checks, preserved journal and owner provenance, and no allocation; require explicit manual opt-in for public source copying while retaining automatic validation.

- **Issue #18:** Require Go 1.27.4 in the module and existing CI, and document the independently verified Go 1.20 source-compatibility floor in README text and badges.

- **Issue #16:** Use Go 1.27.4 for current builds while retaining the verified Go 1.27.3 consumer minimum; test both exact compilers in existing CI, disable automatic switching during validation, and keep validation binaries outside source. The standard-library-only module gains no third-party dependencies. Correct fixture path expectations for hosts with aliased temporary roots, preserving production ownership checks.

- **Issue #14:** Add explicit preview/apply recovery of a lagging primary `VERSION` from fully validated authority history, preserving original bytes, identity and allocation receipts; keep normal allocation fail-closed.

## 0.3.1+20261106.13

- **Source PRs #12/#13, issue #11:** Bind authoritative numeric `VERSION` to permanent canonical main, with external journals and ownership; add no-allocation location migration preserving counts, authority IDs, baselines, receipts and retries.
- Clarify one allocation rule for automatic hosting archives versus reviewed owned library compilation/release-source packaging; preserve all historical receipts.
- Add shared readonly placement/tracking checks, require explicit main for initialization/relocation, and bound Windows lock-handoff retries without changing lock ownership.
- Resolve primary main for linked sources, require explicit real main for separate build checkouts, reject copied/pending authorities and old writers, and document host/filesystem/ignore boundaries.

## 0.3.0+20261105.9

- **Source PR #9, issue #8:** Manage the overall build number in a locked, atomically replaced external `VERSION`; add explicit evidence-backed seed/migration APIs and CLI, one-time complete canonical HEAD commit fallback, and preserved legacy receipts/retries.
- Keep application/release identity distinct; update shared policy and skill with legacy-first investigation and continuity semantics.

## 0.2.0+20261105.7

- **Source PR #7, issue #6:** Add explicit persistent build-attempt counters, authority provenance, retry/failure semantics and shared validated linker metadata without runtime allocation.

- **Source PR #5, issue #4:** Document the complete date/PR application identity across display and releases, distinguish Go installation coordinates, and add a discoverable shared Codex skill.

## v0.1.1

- **Source PR #3:** Preserve annotated release tags during public copying, retain the documented v0.1.0 historical refs, and pin current consumer examples.

## v0.1.0

- **Source PR #2:** Configure optional certificate trust for Gitea validation and GitHub copying, and allow manual public-copy CI validation while keeping certificate details outside tracked content.
- Add application version parsing, core inheritance and explicit version bumps.
- Resolve injected and embedded build identity without implicit Git discovery.
- Inspect explicit Git repositories and plan immutable date/PR application tags.
- Add local and explicit remote tag allocation with conflict checks.
- Provide the Go CLI, JSON output, consumer example and CI workflow examples.
