# Checking the AfterF12 website

The public [product page](https://afterf12.en3rypt.com/) lives in `site/`.
It is separate from the app's browser deck in `web/`. No build or package
installation is needed. From the repository root, use Python 3.10+ and Node 22+:

```sh
python3 scripts/site/check.py
python3 -B scripts/site/test_check.py -v
python3 -B scripts/test_release.py -v
node --check site/demo.js
node --test scripts/site/*.test.mjs
node scripts/site/deploy.mjs preview
```

To preview locally, run `python3 -m http.server 8000 --bind 127.0.0.1 --directory site`
and open `http://127.0.0.1:8000/`. Check the tour, keys and FAQ at both desktop
and phone widths. The interaction tests simulate DOM events and timers; they
don't check browser rendering.

## Changing the page

- Add or remove assets in `scripts/site/files.json` in the same change as the
  page. Keep all asset references in `index.html`. The inventory rejects
  unlisted files, symlinks, empty files, files over 1 MiB and totals over 4 MiB.
- Link to the project repository for source, release notes and downloads.
  Checks require a versioned DMG and matching checksum from AfterF12 Releases.
  Use the shared Homebrew tap only for the tap and cask links.
  Verify actual downloads separately; the checks make no network requests.
- Review new assets for private data and scripts for unintended behavior.
  Passing CI is not approval to publish a change.

## CI and publishing

The `site-check` job runs on pull requests targeting `main` and on pushes to
`main`, including documentation-only changes. It uses a read-only checkout
without persisted credentials. Tests run offline, with no Cloudflare token,
deployment step or artifact upload. Dependabot checks action pins weekly.

The separate [Mac preview workflow](macos-distribution.md#release-a-new-preview)
publishes the reviewed `site/` files on a new version tag, after it verifies
the GitHub downloads and updates the cask. A branch push or manual dry run
does not change production. The deployment checks the existing `afterf12-site`
Worker, logs its previous version, uploads only the manifest assets and
verifies the live homepage. It does not manage DNS or custom domains.

For a website-only manual deployment, use a clean tested commit and check
that the release links already work. Never upload the repository root.
Record the previous Worker version and verify the live page and demo.
