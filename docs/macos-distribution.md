# macOS preview packaging

The direct download and the Homebrew cask use **one disk image**. Packaging
is local: it does not create a GitHub release, register a tap, or update the
website. The default build is ad-hoc signed, not Apple-notarized. Gatekeeper
may block a downloaded copy, including one installed by Homebrew.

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

## Publishing a preview

[AfterF12 Releases](https://github.com/en3rypt/afterf12/releases) hosts the
downloads. The shared [en3rypt tap](https://github.com/en3rypt/homebrew-tap)
hosts the cask. For each new version:

1. Confirm the version in `internal/brand/brand.go`. Keep the bundle ID
   `com.en3rypt.afterf12` stable across releases. Both the app signature
   and the cask's uninstall action use this ID.
   Decide on signing and notarization before distributing the build.
2. In `en3rypt/afterf12`, attach the DMG, `.sha256` file and `LICENSE` to a
   release tagged `v<version>` at the reviewed commit. State the macOS and Apple silicon requirements
   and whether the build is notarized. Verify the public download against
   the checksum before publishing its cask.
3. Commit the matching `Casks/afterf12.rb` to the tap. Use the generated
   file, not the `.in` template. Never replace an already-published image:
   rebuilding can change its digest even at the same version. Keep the original
   `v0.1.0` tap release available for older links. That preview predates the
   bundled license; distribute it with the license from AfterF12 Releases.
4. Update the download, checksum and release links in `site/index.html` and
   `README.md`, and the allowed release version in `scripts/site/check.py`.
   Follow [the website checks](site-ci.md) before publishing the page.

On current Homebrew, add the tap and review the cask before trusting it:

```sh
brew tap en3rypt/tap
brew trust --cask en3rypt/tap/afterf12
brew install --cask afterf12
```

The short name on a fresh Homebrew installation requires acceptance into
[Homebrew's official catalog](https://docs.brew.sh/Acceptable-Casks).
