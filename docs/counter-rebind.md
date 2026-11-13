# Explicit authority root rebinding

`counter-rebind` is a separate, explicit migration for an already-bound schema3
main and external project root. It never moves application roots, allocates,
resets, reseeds or changes the stable application ID. Runtime-only metadata
consumers need no module upgrade; every allocator must use the new schema4-aware
CLI/library after migration. Older releases reject schema4 even at the new paths.
An authority can undergo this guarded schema3-to-schema4 transition once; another
root migration of schema4 is deliberately unsupported.

Stop all builders and filesystem/cloud-sync writers, inventory and back up both
complete roots, and verify the exact authority ID and high-water independently.
The lock only coordinates cooperating allocators; it cannot fence independent
copies, sync services or administrators. Keep those writers stopped on any error.
Use actual canonical host-native paths, never writable aliases or copies. Both
old roots and both new roots must be distinct and nonoverlapping. The journal
must remain at the same relative path beneath the renamed external project root.

Prepare at the original roots (no `--apply` means preview):

```text
go-versioning counter-rebind --phase prepare --main-repo OLD_MAIN --store OLD_PROJECT/artifacts/build-counter --app STABLE_ID --counter-id VERIFIED_ID --expected-last VERIFIED_NUMBER --old-main OLD_MAIN --new-main NEW_MAIN --old-project OLD_PROJECT --new-project NEW_PROJECT --json
```

Repeat the exact command with `--apply`. This preserves `rebind.json` provenance
containing original header and owner, exact planned paths, number, timestamp and
SHA-256 digests of VERSION and every journal tree entry. It then publishes the
schema4 pending fence. No root may move before prepare returns success. A partial
receipt publication is retained; the exact prepare retry validates and syncs it.
A corrupt/incomplete receipt or staged partial file fails closed and requires
operator investigation, never deletion or reseeding to continue. Older builders
must stay stopped even if preparation fails before the schema4 fence publication.

The operator now performs native renames of both entire roots, preserving all
files, rather than copying them. The library does not attempt application-wide
moves or validate non-counter source/output content: preserve and compare the
complete root inventories as a separate owning-project gate. Windows can briefly
report access denied after a released lock becomes delete-pending; inspect and
retry the native rename without changing ACLs or deleting files. Linked Git
worktrees require their own supported Git migration/cleanup before the root move.

Finalize at the new roots with all original plan flags unchanged, replacing only
`--phase finalize`, `--main-repo NEW_MAIN` and `--store NEW_PROJECT/artifacts/build-counter`.
Preview first, then apply. Finalize requires both original roots absent, exact
VERSION bytes, expected ID/high-water, complete validated receipt and issued-log
history, and matching full journal digest. It accepts only the exact original or
already-updated owner when resuming. Owner publication precedes the final header;
normal allocation remains fenced until both are complete. Original and rewritten
operational bindings are preserved in provenance; receipt bytes, IDs, baseline,
request IDs, timestamps and issued log remain unchanged.

Use `--phase status` with the same original/target plan and active main/store to
inspect prepared/completed state. Use `counter-check` after finalization, and
verify historic request retries before resuming builders. Repeated prepare or
finalize applies are idempotent only for their exact recorded phase/paths/number.
Status/finalize provenance inspection expects the recorded high-water and journal
snapshot; after new allocations use normal `counter-status` / `counter-check`.

All phases require explicit `--main-repo`, `--expected-last`, identity and root
flags. The CLI verifies primary Git main and ignored/untracked counter files;
the filesystem API leaves Git designation to the caller. Preview/status may take
and release the normal exclusive lock but do not publish authority changes.

## Private publication

The public-copy workflow has no push trigger. Copying all branches/tags publicly
requires a separately authorized manual dispatch with `publish_public_copy=true`.
The default is false; validation remains automatic. A private release does not
establish public module availability or source/copy parity. Existing public refs
and immutable releases remain intact, and public-copy lag is recorded explicitly.
