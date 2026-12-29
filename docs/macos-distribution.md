# macOS preview packaging

The direct download and the Homebrew cask use **one disk image**. Only a
new version tag triggers publication. A push to `main`, a manual workflow
run or local `make dmg` will not publish. The preview is ad-hoc signed, not
Apple-notarized. Gatekeeper may block it, including through Homebrew.

## One-time setup for the owner

In [Settings → Environments](https://github.com/en3rypt/afterf12/settings/environments),
restrict `release` to **tags** matching `v*.*.*` (no branches). Require
`en3rypt` to approve deployments, allow self-review for the solo maintainer
and disable administrator bypass. Keep the release tag ruleset restricted to
administrators and immutable releases enabled. Set the environment variable
`CLOUDFLARE_ACCOUNT_ID` for `afterf12-site`, then add two **environment secrets**:

- `HOMEBREW_TAP_TOKEN`: an expiring [fine-grained GitHub token](https://github.com/settings/personal-access-tokens/new)
  for **only** `en3rypt/homebrew-tap`, with **Contents: Read and write** and
  **Pull requests: Read and write**. The tap requires PRs even for automation.
  Do not grant administration, workflow or branch bypass permissions.
- `CLOUDFLARE_API_TOKEN`: a [custom Cloudflare token](https://dash.cloudflare.com/profile/api-tokens)
  with **Account → Workers Scripts → Edit** for the one account hosting the site.
  No DNS, zone or token-management permissions. This permission covers other
  Workers on the account too; keep it out of repository-wide secrets.

Use GitHub's environment UI or run these commands and enter the tokens at
the hidden prompts. Never put them in the command line, chat or a commit.

```sh
gh secret set HOMEBREW_TAP_TOKEN --repo en3rypt/afterf12 --env release
gh secret set CLOUDFLARE_API_TOKEN --repo en3rypt/afterf12 --env release
```

## Release a new preview

1. Run `python3 scripts/release.py prepare 0.2.0` with the next numeric
   version. It updates `internal/brand/brand.go` and the website together.
   Review both files and merge them into `main` through a PR. Keep the bundle ID
   `com.en3rypt.afterf12` stable. The README links to the live install page
   so it never advertises an unpublished asset.
2. Use [Mac preview → Run workflow](https://github.com/en3rypt/afterf12/actions/workflows/release.yml)
   on `main` for a rehearsal, or run `gh workflow run release.yml --ref main`.
   This runs the app tests, site checks and packaging on Apple silicon without
   deployment credentials, artifact uploads or publication.
3. From an up-to-date `main`, the repository owner tags the reviewed commit.
   Push **one tag at a time** and let publication finish before advancing `main`.

```sh
git tag v0.2.0
git push origin v0.2.0
```

4. After the Mac build passes, open the run in Actions and select **Review
   deployments**. Check the tag, commit and release-related changes before
   approving `release`. Reject unexpected requests. Only the owner should
   initiate or retry a release.

The [workflow](../.github/workflows/release.yml) checks the tag against the
version and current `main` commit. A read-only Mac job runs `make check`,
`make e2e` and `make dmg`. After approval, a separate Linux job checks the transferred
package, reads the tap and checks the Worker before any public writes.
Preflight cannot prove write access. It then:

1. Creates a **prerelease** with generated notes, DMG, SHA-256 and MIT license
   in [AfterF12 Releases](https://github.com/en3rypt/afterf12/releases).
   GitHub locks the tag and assets on publication. This is not retroactive
   for the original `v0.1.0` preview.
2. Downloads all three files and compares them byte for byte. It opens a
   [tap](https://github.com/en3rypt/homebrew-tap) PR from a fresh branch,
   merges only the generated cask commit by SHA and verifies the published
   cask. The tap requires a PR, with no bypass for the release token.
3. Publishes only the checked `site/` inventory to Cloudflare and compares the
   live homepage against the release. No Apple signing credentials are used.

## If publishing stops

Check the failed step before retrying. These three services cannot be
updated atomically. Fix missing permissions or expired secrets, then choose
**Re-run failed jobs** within seven days while the tag still matches `main`.
This reuses the original build. Do not rebuild an already published version:
disk images can have different hashes. A matching release or cask is safe
to retry; a different published image or a newer version stops the rollout.
Inspect any incomplete GitHub draft or open tap PR before retrying. Close
superseded automation PRs; a retry creates a fresh branch if needed. If `main` has advanced
or the build expired, reconcile the original verified assets manually or
prepare a higher version. Never move a tag or overwrite a public download.

If production verification fails, inspect the Worker deployment and roll
back to the previous version ID logged by the Cloudflare step if necessary.
Keep the original `v0.1.0` tap release for older links. Its image predates
the bundled license; redistribute it with the license from AfterF12 Releases.

## Build and verify

On Apple silicon, use the [source build prerequisites](../README.md#install)
and run these commands separately from the repository root:

```sh
make check
make dmg
```

`make dmg` builds the app, stages only `AfterF12.app` and an `Applications`
shortcut, verifies the disk image, and writes three files under
`build/dist/<version>/`. For example, for version `0.1.0`:

```sh
cd build/dist/0.1.0
shasum -a 256 -c AfterF12-0.1.0-arm64.dmg.sha256
hdiutil verify AfterF12-0.1.0-arm64.dmg
ruby -c Casks/afterf12.rb
```

Open the image in Finder, drag the app to Applications, eject the image,
and launch the copied app. Before public distribution, test a downloaded
copy on a clean Mac without development tools. Verify first launch, pairing,
one control, and an upgrade. Don't disable macOS security checks.

## Verify the published cask

On current Homebrew, add the tap and review the cask before trusting it:

```sh
brew tap en3rypt/tap
brew trust --cask en3rypt/tap/afterf12
brew install --cask afterf12
```

The short name on a fresh Homebrew installation requires acceptance into
[Homebrew's official catalog](https://docs.brew.sh/Acceptable-Casks).
