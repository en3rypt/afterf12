# ![AfterF12](brand/lockup.svg)

**Turn the phone you already own into a live control deck for your Mac.**  
Mute your mic, run tests, and review coding-agent requests without switching windows.

No dedicated hardware · No mobile app required · No AfterF12 account or subscription

**[Try the local demo](#try-the-demo)** · **[Set up your Mac](#install)** · [Platform support](#platform-support) · [Privacy](#security-and-privacy) · Roadmap

![The AfterF12 editor on a Mac beside two phones. One phone shows a deck of keys and live widgets. The other shows a command from Claude waiting for approval.](docs/images/hero.png)

Early preview · Build from source on macOS 13+ · Core deck tested on an Android phone in Chrome

## Why AfterF12

**What comes after F12? You decide.** Put a **Run tests** key beside your keyboard. Tap to start, hold to stop, or tap a failed run to see its output. Put your Git branch and pending approvals right next to that key. Your main screen stays on the code.

AfterF12 runs in your Mac’s menu bar. **Scan a QR code and your browser becomes the deck.** On your local network, the phone talks directly to the Mac without a cloud relay.

- **One key can start a whole project.** Open your editor and terminal, start the dev server, wait for its port, then open the site. The [built-in starters](#make-a-deck) are editable.
- **See the state before you tap.** Check whether the Mac’s microphone is muted, adjust volume, or see which sessions need you. Turn your own [command output into a live key](#put-command-output-on-a-key).
- **Review requests where you see them.** Read the command or proposed change from [Claude Code or Codex](#claude-code-and-codex). Approve, deny, or take it back to the Mac. Both integrations are optional.
- **Change tools without rebuilding your deck.** Have profiles follow the active Mac app, or pin one on the phone. Give a meeting page big audio controls and a coding page more room for Git and test results.
- **Choose what each device can do.** Give a spare phone volume controls without giving it the power to run scripts or answer agent requests. [Six permissions](#security-and-privacy) are configurable per device.

**About 30 KB** for the initial phone page, compressed. **About 10 MB** for the Mac executable. Extra features load on demand. The [build checks](Makefile) keep both the page and the program small.

![Three phone screens. A deck with session, Git, usage, clock, and volume widgets. A request from Claude to run npm test, with Deny and Approve. The same deck in the light Paper theme.](docs/images/screens.png)

From the local demo: a live deck, a command review, and the same layout in the Paper theme. All data is simulated.

## Platform support

**Best-tested setup: an Apple silicon Mac and an Android phone running Chrome.** The Mac runs the app and editor. The phone or tablet needs only a browser.

| Device                   | Status            | What that means today                                                                                                                                |
| ------------------------ | ----------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------- |
| Mac · macOS 13+          | **Available**     | Build from source. Developed and run on Apple silicon. Intel Macs are unverified.                                                                    |
| Android phone · Chrome   | **Device-tested** | QR pairing, using the deck, and Chrome’s **Create shortcut** were checked on a phone. Standalone installation over HTTPS still needs a device check. |
| Android tablet · Chrome  | **Preview**       | Uses the same browser deck. Not yet checked on a tablet.                                                                                             |
| iPhone and iPad · Safari | **Preview**       | Browser deck and Home Screen setup are implemented. Pairing and full-screen use still need real-device confirmation.                                 |
| Windows PC               | **Compile only**  | The code compiles for Windows x64. Desktop control is not supported yet.                                                                             |
| Linux PC                 | **Planned**       | No Linux host yet.                                                                                                                                   |

**What’s been tested?** The project has over 900 automated tests, including an end-to-end suite that runs the real program with simulated phones, agents, and services. The [device test log](docs/roadmap.md#real-device-checks) distinguishes that coverage from hands-on use. Both HTTPS modes, Claude Code, Codex, GitHub checks, locked-phone notifications, and keyboard and media keys still need real-world verification.

**Multiple devices?** You can pair several phones to one Mac and set permissions separately. Each deck connects to one computer. A built-in computer switcher and a combined dashboard are not available.

## Try the demo

**No phone or coding agent needed.** Try the editor and deck side by side in two browser windows. The demo uses sample apps and sessions. It doesn’t control your Mac or change your agent settings.

With [Go 1.27](https://go.dev/dl/) or newer, Git, and `make` installed:

```sh
git clone https://github.com/en3rypt/openDeck.git afterf12
cd afterf12
make mock
```

1. Open the **Phone** and **Admin** links printed in the terminal on the same computer. Include the part after `#`.
2. Narrow the Phone window. In Admin, open **Layout** and drag a widget onto an empty slot. Watch it appear on the deck.
3. Press `Ctrl+C` in the terminal to stop the demo.

## Install

This preview builds from source. You’ll need macOS 13 or later, the [Xcode Command Line Tools](https://developer.apple.com/xcode/resources/), and [Go 1.27+](https://go.dev/dl/). Use Chrome on Android or Safari on iPhone or iPad. [Check device support](#platform-support) before you start.

### Build and start

If you already cloned the project for the demo, run just the last two commands from that folder.

```sh
git clone https://github.com/en3rypt/openDeck.git afterf12
cd afterf12
make app
open build/AfterF12.app
```

The first launch opens **Phones** in your Mac’s browser. To get back there later, choose **AfterF12 → Connect a phone…** in the menu bar.

### Choose a connection

Pick the connection before you pair, because switching modes removes existing pairings.

|                        | Wi-Fi                            | Own certificate                                                                                                        | Tailscale                 |
| ---------------------- | -------------------------------- | ---------------------------------------------------------------------------------------------------------------------- | ------------------------- |
| **Transport**          | HTTP, not encrypted              | HTTPS on your Wi-Fi                                                                                                    | HTTPS over your tailnet   |
| **Phone setup**        | Scan a QR code                   | Install AfterF12’s certificate once and compare the fingerprint on both devices                                        | Tailscale on both devices |
| **Available features** | Keys, macros, widgets, approvals | Wi-Fi features plus optional notifications, conversation history, pull request titles, check names, and keyboard input | Same as own certificate   |

For either HTTPS mode, select **Make it private…** on the **Phones** page, then **Own certificate…** or **Tailscale…**.

> [!WARNING]
> The default **Wi-Fi** mode uses **unencrypted HTTP**. Signing requests doesn’t hide their contents. Use this mode only on a network you trust, and never forward the deck or editor ports to the public internet.

### Pair a phone

1. Set **A new phone gets** to **View only** for a first look. Click **Show code** and scan the QR code with the phone. The code expires after two minutes.
2. On the Mac, click **Change…** next to the phone, enable **Press keys**, and **Save**. Tap **Quieter** on the phone to try the volume control.
3. **Optional:** Tap the profile name and choose **Add to home screen**. On iPhone and iPad, follow the steps in the deck so the icon keeps its pairing. On Android over HTTPS, choose **Install as an app** instead. If Chrome can’t install it, **Create shortcut** still opens the deck in Chrome.

## Make a deck

Choose **Open editor → Layout** on the Mac. Pick from **19 types of keys and widgets** and drag them onto a 24-slot page. The grid rotates from 4 × 6 in portrait to 6 × 4 in landscape. Resize a key up to 2 × 2, undo an edit, or use **+** to add a page. Changes save automatically.

Start with app launchers, links, media controls, or a key that locks the Mac. Add a macOS Shortcut, copy a snippet, or trigger a [keyboard shortcut you’ve configured](#security-and-privacy). For more than one step, start with an editable macro. Macros and script widgets need **Run macros and shortcuts**.

Three layouts to try:

- **On a call:** put **Mic**, a **Volume slider**, and **Meeting mode** together. The starter mutes the Mac’s microphone and opens Zoom if it’s installed.
- **In a project:** place **Start project**, **Run tests**, and **Build** below your Git status. The starters use `npm run dev` on port `3000`, `npm test`, and `npm run build`. Edit the commands to fit your project.
- **Between tasks:** combine a clock with the **Battery**, **Free disk space**, and **Commits today** script widgets. They run on the Mac, so use a trusted phone.

### Change the look

In **Look**, mix four key styles with four color themes. Preview all **16 combinations** before you apply one.

![The Look page of the editor: a preview deck beside the styles Matte, Soft, Glass, and Contrast and the themes Graphite, Midnight, Moss, and Paper.](docs/images/look.png)

### Put command output on a key

In **Layout → Widgets**, drag **Script** onto the grid. For a teammate’s local time, paste this into **Command**:

```sh
TZ=America/Los_Angeles date '+%H:%M %Z'
```

Click **Test** to run it on the Mac and preview the key. Set **Runs** to **Every minute**. Scheduled keys run only while a phone with **Run macros and shortcuts** is connected. For a richer widget, print `@value 42` on its own line for a progress bar, or `@state ok` / `@state bad` for a status color.

### Share a layout

Export just the pages you want as a template and reconnect them to projects on another Mac. Review commands, text, and labels before sharing. Imported commands stay disabled until you turn them on.

## Claude Code and Codex

**Keep your editor on the code and your phone on what needs you.** The **Sessions** widget shows which sessions are working, waiting, finished, or failed. Open a pending request to review the command or change, answer a question, or deny a request with a reason.

To connect an agent, open **Claude** or **Codex** in the editor, choose **Show what will be added**, review the hook changes, then select **Turn on**. In Codex, use `/hooks` to review and trust the entries. Grant **Answer requests** only to phones you trust with commands and proposed changes.

AfterF12 adds a **Sessions** page if it detects an agent on first launch. You can also add **Sessions** and **Approvals** keys in **Layout**. Inspect a request before you approve or deny it. Some approvals require a hold. To take back pending requests, choose **Answer at the computer** from the menu bar.

| Feature            | What you get                                                                                                                         | What it needs                                                                                                                                                                                                 |
| ------------------ | ------------------------------------------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Project status** | Git changes and the last detected test run. Pull requests and checks with **Settings → Ask GitHub about pull requests**              | Your signed-in [GitHub CLI](https://cli.github.com/) for pull requests                                                                                                                                        |
| **Usage limits**   | A widget for either agent                                                                                                            | Opt-in. Readings come from Claude Code’s status line or Codex’s local session files                                                                                                                           |
| **Follow-ups**     | A prompt key sends a saved prompt to an eligible waiting Claude Code session. Without it, the key copies the prompt for you to paste | Claude Code 2.1.333+. Uses the session’s existing permissions                                                                                                                                                 |
| **Alerts**         | A notification on a locked phone when an agent needs you                                                                             | HTTPS, a browser with Web Push, and an awake Mac. Enable **Phones → Notifications** on the Mac, then **Notify when locked** in the phone’s profile menu. The browser’s push service delivers the notification |

## Security and privacy

**The editor stays on your Mac.** It listens only on the Mac’s loopback address. Pairing gives each phone its own key to sign requests. Signing doesn’t encrypt traffic: use [HTTPS](#choose-a-connection) for sensitive work.

**You choose which services to connect.** GitHub, Tailscale, and Web Push are optional and off by default. On Android, choosing to install the web app can send the deck’s name, icon, and address to Google. Installation isn’t required for browser controls.

**View only** still shows the deck, running apps, and session names and states. **Full control** adds ordinary keys, macros, approvals, and session management. Macros and scripts can run commands as your Mac user. Grant only the permissions each device needs, and use **Phones → Remove** to revoke a pairing.

Two permissions are separate even from **Full control** and require HTTPS:

- **Read titles, names and conversations** unlocks pull request titles, check names, and optional conversation history. History is off by default. When it’s enabled, AfterF12 keeps the last 50 entries per session in memory until it quits.
- **Press shortcuts and type stored text** allows only shortcuts and text configured on the Mac. Launch `AfterF12.app`, enable **Settings → Keyboard** in the editor, then choose **Ask macOS**. Media keys also need that Mac permission, but use the phone’s ordinary **Press keys** permission.

New installs store settings, device keys, and certificates in `~/Library/Application Support/AfterF12`. Keep that folder private. Back it up with AfterF12 closed before you upgrade, because older builds may reject newer settings.

Upgrading from Tapwren or Sidekey

If you used **Start at login**, switch it off in the previous app before quitting it. Back up your data, then start AfterF12 and re-enable the login item.

If you used `-data`, keep using the same folder. Otherwise, AfterF12 uses its own folder if present, then looks for a recognized `Tapwren` installation, then `Sidekey`, under `~/Library/Application Support`. It reuses the folder in place so pairings and absolute hook paths stay valid. Previously installed certificates can still show the old name; check the tag and full fingerprint.

## Troubleshooting

- **The phone can’t connect.** Check that both devices can reach each other on the same network, or that Tailscale is connected on both. Allow incoming connections for AfterF12 if macOS asks. For an expired QR code, click **New code**.
- **The editor asks you to sign in again.** Use **Open editor** from the menu bar for a fresh link. Reopen the app if the menu icon is hidden.
- **Keyboard actions stopped after rebuilding.** The default build uses an ad hoc signature. You may need to remove and re-add AfterF12 under **System Settings → Privacy & Security**. The editor’s **Keyboard** section names the pane for your macOS version.

## Project status

AfterF12 is a **source-built preview**. The next priorities are reliable recovery after sleep and Wi-Fi changes, a notarized Mac download, and a read-only system dashboard that won’t need permission to run scripts. See the [roadmap](docs/roadmap.md) for the release criteria and plans for Windows and Linux.

Want to see how it feels on your desk? [Try the demo](#try-the-demo) with sample data or [build the Mac app](#install) to pair your phone.

## Contributing

The Mac app uses Go’s standard library, cgo, and native macOS frameworks. The browser UI is plain HTML, CSS, and JavaScript modules. You don’t need third-party Go modules, frontend packages, or a separate JavaScript build step.

| Path                                                                         | What’s there                                                                                       |
| ---------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------- |
| [`cmd/deck`](cmd/deck)                                                       | The menu bar app: servers and integrations wired together                                          |
| [`cmd/mockdeck`](cmd/mockdeck)                                               | The demo: serves the web files from disk with sample data                                          |
| [`web/phone`](web/phone), [`web/admin`](web/admin), [`web/extra`](web/extra) | The deck, the editor, and features loaded on demand                                                |
| [`internal/httpd`](internal/httpd)                                           | Phone requests, kept apart from the loopback-only editor and hooks                                 |
| [`internal/agent`](internal/agent)                                           | Coordination of agent requests                                                                     |
| [`internal/osx`](internal/osx)                                               | Native Mac integrations                                                                            |
| [`docs/spec.md`](docs/spec.md)                                               | Design decisions, implementation history, and manual checks. Later sections supersede earlier ones |
| [`docs/brand-guidelines.md`](docs/brand-guidelines.md)                       | The name, the logo, and how to regenerate the icons                                                |

Run these from the repository root on macOS:

```sh
make check   # Formatting, vet, race tests, Windows compile check, web limits and packed assets
make e2e     # Exercise the program with an isolated home and simulated integrations
```

For a pull request, keep the change focused, add a regression test for a fix, and describe what you verified. For UI changes, include before-and-after screenshots made with `make mock` and its sample data.

To [report a problem](https://github.com/en3rypt/openDeck/issues/new), include the macOS version, the phone and browser, the connection mode, and steps to reproduce. Keep pairing codes, full URLs, and private session details out of reports.
