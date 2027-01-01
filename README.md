<h1 align="center">
  <img src="docs/images/cover.png" width="100%" alt="AfterF12 — Your keyboard, continued. A phone with live Git status, coding sessions, and custom keys beside the F12 key.">
</h1>

<p align="center">
  <strong>Turn your phone or tablet into a live control deck for your Mac.</strong><br>
  Run tests, check a build, or mute your mic without switching windows.<br>
  Scan a QR code to open the deck in your browser. No extra hardware, mobile app, account, or subscription required.
</p>

<p align="center">
  <a href="#try-the-demo"><img alt="Try the demo" src="docs/images/try-demo.svg" width="146"></a>
  <a href="#install"><img alt="Get for Mac" src="docs/images/build-mac.svg" width="146"></a>
</p>

<p align="center">
  <sub>Apple silicon · macOS 13+ · Mac preview · DMG or Homebrew</sub><br>
  <a href="#platform-support">Device support</a> &nbsp;·&nbsp;
  <a href="docs/guide.md">Setup guide</a> &nbsp;·&nbsp;
  <a href="#security-and-privacy">Privacy</a> &nbsp;·&nbsp;
  <a href="docs/roadmap.md">Roadmap</a>
</p>

## What comes after F12?

The first key is for something you do every morning. Let’s call it **Start project**.

Hold it down. Your Mac opens the project in your editor and terminal, starts the dev server, waits for its port, then opens the site. That’s five steps on one key, and it’s [already in the starter collection](docs/guide.md#try-a-starter).

Next to it, put **Run tests**. Tap to start. Hold to stop. If a run fails, tap the red key to read the output. Your editor stays right where you left it.

### One session is waiting. Which one?

You’re halfway through a change when the **Sessions** widget shows **1 waiting**. Tap the waiting session to see the project, the request, and the exact command without digging through terminal tabs.

![Demo sequence: one session is waiting. Claude asks to run npm test. The phone offers Deny, Approve, or Answer at computer.](docs/images/review.png)

Approve opens once the whole request has been on your screen. Approve it, deny it with a reason, or take it back to the Mac. [Claude Code and Codex](docs/guide.md#claude-code-and-codex) are optional. The rest of the deck works without either.

### Then the meeting starts

Hold **Meeting mode** to mute the Mac’s mic and open Zoom if it’s installed. Set a profile to follow Zoom and the test controls give way to a big mic key and a volume slider. With the slides filling your screen, you can still glance down to check: *am I muted?*

## Make a deck

Drag a key into place on the Mac. Watch it appear on your phone. Give the controls you use most a little more room, or pin a favorite profile so it stays put when you switch apps.

[![The AfterF12 layout editor next to a phone showing the matching deck and another showing a command review.](docs/images/hero.png)](docs/guide.md#make-a-deck)

<p align="center">
  <strong>19</strong> key and widget types &nbsp;·&nbsp; <strong>14</strong> keys per page &nbsp;·&nbsp; <strong>6</strong> looks, and styles of your own<br>
  <sub>Images use sample data from the local demo.</sub>
</p>

**What would you put on yours?**

- **A build monitor.** Put your Git branch, last detected test run, and GitHub checks beside a button that runs your build. [Connect GitHub →](docs/guide.md#optional-integrations)
- **A tiny dashboard.** Show a teammate’s local time, free disk space, or today’s commit count. A script can turn its output into a label, a color, or a progress bar. [Make a live key →](docs/guide.md#put-command-output-on-a-key)
- **A layout worth sharing.** Export just the pages you want, and reconnect them to projects on another Mac. Imported commands start disabled. [Share a template →](docs/guide.md#share-a-layout)

## Try the demo

**Two browser windows. No phone needed.** Explore the deck with sample apps and sessions. The demo doesn’t control your Mac or change your agent settings.

With [Go 1.27+](https://go.dev/dl/), Git, and `make` installed:

```sh
git clone https://github.com/en3rypt/afterf12.git
cd afterf12
make mock
```

Open the full **Admin** and **Phone** links from the terminal on the same computer, including everything after `#`. Narrow the Phone window. In Admin, drag a clock onto an empty slot in **Deck** and watch the other window. Press `Ctrl+C` to stop.

## Install

**[Download for Mac](https://afterf12.en3rypt.com/#setup)** · [Checksums and release notes](https://github.com/en3rypt/afterf12/releases)

On an Apple silicon Mac running macOS 13+, open the DMG, drag AfterF12 to Applications, and eject the disk image. No development tools required.

> [!IMPORTANT]
> Both installation options use the same preview. It isn't notarized by Apple. macOS may block it. Keep Gatekeeper enabled.

**Prefer Homebrew?** Review the [public cask](https://github.com/en3rypt/homebrew-tap/blob/main/Casks/afterf12.rb) before trusting it.

```sh
brew tap en3rypt/tap
brew trust --cask en3rypt/tap/afterf12
brew install --cask afterf12
```

**Updating?** Quit AfterF12 first. For Homebrew, run `brew update` followed by `brew upgrade --cask afterf12`. For a direct download, replace the app in Applications with the new copy from the DMG.

<details>
<summary>Build from source instead</summary>

With [Go 1.27+](https://go.dev/dl/) and the [Xcode Command Line Tools](https://developer.apple.com/xcode/resources/), run the following. Already in the demo checkout? Start at `make app`.

```sh
git clone https://github.com/en3rypt/afterf12.git
cd afterf12
make app
open build/AfterF12.app
```

</details>

Open AfterF12 on your Mac and choose **Connect a phone…** from its menu bar icon.

> [!IMPORTANT]
> The default Wi-Fi connection uses **unencrypted HTTP**. Only use it on a network you trust. For sensitive work, [choose HTTPS](docs/guide.md#choose-a-connection) before pairing. Switching modes removes existing pairings. Never expose the ports to the public internet.

1. On the Mac, click **Show code**. A first phone starts as **Press keys**; you can choose another level beside the code.
2. Scan the code with your phone. The deck opens in its browser. A phone without a camera can [type a code](docs/guide.md#pair-a-phone-without-a-camera) instead.
3. Tap **Quieter** on the phone to lower the volume.

[Customize your first page](docs/guide.md#make-a-deck) · [Answer a request](docs/guide.md#answer-a-request) · [Add a Home Screen icon](docs/guide.md#save-the-deck-to-your-home-screen) · [When something doesn’t work](docs/guide.md#when-something-doesnt-work)

## Platform support

**The Mac runs AfterF12. Your phone or tablet is the controller.** Pair several devices to one Mac and give each different permissions. One deck controls one computer today.

| Device | Status today |
|---|---|
| **Mac · macOS 13+** | DMG and Homebrew preview for Apple silicon only. Intel Macs are unverified. |
| **Android phone · Chrome** | QR pairing, deck use, and creating a shortcut tested on a phone. Standalone installation over HTTPS is unverified. |
| **Android tablet · Chrome** | Browser preview. Not yet tested on a tablet. |
| **iPhone and iPad · Safari** | Browser deck and Home Screen flow implemented. Real-device testing pending. |
| **Windows / Linux** | No usable host yet. Windows x64 compiles; Linux is planned. |

The [device test log](docs/roadmap.md#real-device-checks) tracks hands-on results separately from automated tests. HTTPS setup, agent integrations, GitHub checks, locked-phone alerts, and keyboard and media keys still need real-world verification.

## Security and privacy

**Your Mac serves the deck.** A [menu bar app of FIGURE](docs/roadmap.md#sizes) sends your phone a first page of FIGURE compressed. Local control needs no cloud relay. The editor stays on the Mac. GitHub, Tailscale, and Web Push are optional and off by default.

Each phone gets its own signing key and six configurable permissions. **View only** still reveals running apps and session names. Macros can run commands as your Mac user. Reading conversations and typing require HTTPS and separate permission, even with **Full control**.

[Review permissions](docs/guide.md#security-and-privacy)

## Contributing

**Does the first tap work after your phone wakes up?** Pair a device, lock it, wake it, and try a volume key. [Tell us what happened](https://github.com/en3rypt/afterf12/issues/new) with your macOS version, device, browser, and connection mode. Leave out pairing codes, full URLs, and private session details.

<details>
<summary><strong>Inside the codebase · build, test, and contribute</strong></summary>

The [Mac app](cmd/deck) uses Go’s standard library, cgo, and native macOS frameworks. The [browser UI](web) uses plain HTML, CSS, and JavaScript modules. There are no third-party Go modules or frontend packages.

- [Demo](cmd/mockdeck) · [Phone UI](web/phone) · [Editor](web/admin) · [On-demand features](web/extra)
- [HTTP servers](internal/httpd) · [Agent requests](internal/agent) · [Mac integrations](internal/osx)
- [Specification](docs/spec.md) · [Brand guide](docs/brand-guidelines.md)

Run from the repository root on macOS:

```sh
make check   # Formatting, vet, race tests, Windows compilation, web limits and packed assets
make e2e     # Real program with simulated phones, agents and services
make dmg     # Apple silicon: build a local disk image, checksum and Homebrew cask
```

See [macOS distribution](docs/macos-distribution.md) for the release dry run, tag workflow and verification steps. Local builds aren't notarized by Apple.

Open a pull request against `main` from a branch or fork. Keep it up to date with `main`, resolve review conversations, and wait for `app-check` and `site-check` to pass. This applies to maintainers too.

Keep pull requests focused, add a regression test for a fix, and describe what you verified. For UI changes, include before-and-after screenshots using `make mock` and its sample data.

</details>

## License

The code and documentation are available under the [MIT License](LICENSE). The AfterF12 name, logos and icons are covered separately by the [brand guidelines](docs/brand-guidelines.md#brand-use).

---

<p align="center">
  <strong>AfterF12</strong> by <a href="https://github.com/en3rypt">en3rypt</a><br>
  <a href="#try-the-demo">Try the demo</a> &nbsp;·&nbsp;
  <a href="docs/guide.md">Read the guide</a> &nbsp;·&nbsp;
  <a href="docs/roadmap.md">See what’s next</a>
</p>
