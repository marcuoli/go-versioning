# Source and public mirror

Gitea owns implementation history. The GitHub repository is the public
distribution copy. Review the full Gitea main commit and its ancestry for
public distribution before syncing it. Keep private source and releases on
Gitea. If private-only commits are ahead of GitHub main, stop the standard
sync and preserve the approved public history.

## Sync from Windows

Use PowerShell 7.2 or later from the shared development tooling checkout.
The helper reads the source over HTTPS using local Git authentication and
pushes to GitHub over HTTPS using the existing GitHub CLI login. That
GitHub account needs write access to the existing public repository.
Keep both shared Gitea Actions runners disabled.

After the change is merged and the permanent source checkout is
synchronized, replace the placeholder with the full reviewed Gitea main
commit. The first command previews the refs. Inspect the preview before
applying the same selection.

~~~powershell
$tool = (Resolve-Path '.\powershell\Sync-PublicGitHubMirror.ps1').Path
$reviewedMain = '<full reviewed Gitea main SHA>'
& $tool -Repository go-versioning -MainCommit $reviewedMain
& $tool -Repository go-versioning -MainCommit $reviewedMain -Apply
~~~

For a public release, add `-Tag` with the explicitly approved tag name to
both commands. The helper copies main and only the supplied tags. It
checks the configured public destination, verifies ancestry and uses an
ordinary atomic push. If a branch cannot fast-forward or an existing tag
has a different identity, reconcile the histories before retrying.
Preserve published tags. Publish release pages and assets separately
through the approved release workflow.

Verify the public main SHA and selected tag object IDs against the reviewed
source refs, then check GitHub Actions on the published commit. For a
library release, verify that a fresh consumer can download the published
module.

## Historical `v0.1.0` tag

The existing mirror has an immutable exception for `v0.1.0`. The Gitea
annotated tag object is `71d1b1e9fd62f5f25e425746370a8af074b0e122` and
peels to `71b1ece94d0b85eec80cb794bdb72d14272bc951`. The GitHub
lightweight tag points directly to that same commit. The helper checks
both identities before syncing. Omit `v0.1.0` from the requested tags and
preserve the existing refs. If either identity is missing or different,
resolve the history separately before attempting a sync.
