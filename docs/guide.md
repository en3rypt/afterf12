# AfterF12 · Setup and field guide

[Overview](../README.md) · [Pair a phone](#pair-a-phone) · [Use the deck](#use-the-deck) · [Build a deck](#make-a-deck) · [Coding agents](#claude-code-and-codex) · [Permissions](#security-and-privacy) · [When something doesn’t work](#when-something-doesnt-work)

If you want to explore the editor before granting any permissions, [run the local demo](../README.md#try-the-demo). It uses sample data in two browser windows.

## Install

On Apple silicon with macOS 13 or later, [download the DMG or install with Homebrew](https://afterf12.en3rypt.com/#setup). Both options use the same preview. It isn't notarized by Apple, so macOS may block it. Keep Gatekeeper enabled.

For the DMG, drag AfterF12 to Applications and eject the disk image. Open AfterF12 from Applications. See the [source build instructions](../README.md#install) if you're developing the app. [Check device support](../README.md#platform-support) before pairing.

The first launch opens a welcome page in your Mac’s browser, with the code that pairs your first phone. To pair a phone later, choose **AfterF12 → Connect a phone…** in the menu bar. To start automatically, choose **Start at login**.

### Choose a connection

Pick the connection before you pair. Switching modes removes existing pairings.

> [!WARNING]
> The default **Wi-Fi** mode uses **unencrypted HTTP**. Signing requests doesn’t hide their contents. Use this mode only on a network you trust, and never forward the deck or editor ports to the public internet.

- **Wi-Fi:** scan a QR code on the same network. You can use keys, macros, widgets, and approvals with the appropriate device permissions.
- **Own certificate:** for HTTPS on your network, choose **Set it up** under **Own certificate** on the Phones page. Follow the steps to install the certificate and compare its full fingerprint on both devices.
- **Tailscale:** for HTTPS over your tailnet, set up Tailscale on both devices and choose **Set it up** under **Tailscale**.

Both HTTPS modes also let you opt into notifications, conversation history, pull request titles, check names, and keyboard input. These still need their own permissions or settings.

### Pair a phone

1. On **Phones**, click **Show code** and scan the QR code with the phone's camera. Under **A new phone starts as**, the first phone is set to **Press keys** and each later one to **View only**. Choose another level before you scan, and a new code is made. The code expires after two minutes.
2. Tap **Quieter** on the phone to try the volume control.
3. To change what a phone may do, click it under **Paired phones**.

While no phone is paired, **Overview** shows a welcome page with the same code. **Skip to the overview** puts it away.

### Pair a phone without a camera

1. On **Phones**, click **Show code**, then **No camera?** under the picture. In its place stand an address and a code of 26 letters and digits, in groups.
2. On the phone, open that address in its browser. Choose **Type a code**, enter the code, and tap **Connect**. Dashes and spaces don't matter, and a capital and a small letter are the same.
3. The code works for five minutes, for one phone. **Show the picture again** goes back to the QR code.

While a certificate is being set up, only the picture works.

### When Tailscale stops

If Tailscale is off, or its rule is missing, phones can't connect and the Wi-Fi port stays closed. Open **Phones**: the **Tailscale** card says why, and **Manage** shows what to do.

| It says | Do this |
|---|---|
| Tailscale isn't on this computer any more | Install it again, or go back to Wi-Fi. |
| Tailscale isn't running | Open Tailscale and sign in, then **Check again**. |
| HTTPS is off in your Tailscale network | Turn on MagicDNS and HTTPS certificates in Tailscale's admin console. |
| This computer has a new name in Tailscale | **Repair** uses the new name. It asks first, because every paired phone is removed. |
| The rule for AfterF12 is gone | **Repair** adds it again. Your phones stay paired. |
| Another program uses port 47802 in Tailscale | `tailscale serve status` shows it. |

**Go back to Wi-Fi** removes every paired phone, and nothing is encrypted after it.

### Save the deck to your Home Screen

Tap the profile name on the phone to see the options for your browser.

- **Android, Chrome:** **Add to home screen** explains how to create a shortcut. Over HTTPS, choose **Install as an app** instead. If Chrome can’t install it, **Create shortcut** still opens the deck in Chrome. Installing the web app can send the deck’s name, icon, and address to Google.
- **iPhone or iPad, Safari:** choose **Add to home screen** in the deck first. Follow the steps shown there so the saved icon keeps its pairing. Don't share the URL.

Installation is optional. You can keep using the deck in a browser tab.

## Use the deck

Each page of the deck has 18 places. The four at the top left are one large card, and the rest are your keys. A page with many wide keys is longer on a phone held upright, and scrolls. Change pages in the list of pages, at the side or along the lower edge, or swipe over the keys. The profile's name at the start of that list, and **Settings** at its end, open the options. The line above the keys names the computer and says whether the connection is private. On a large screen, such as a tablet, a board above the keys shows the time, your sessions and the usage limits that are known.

**The card** shows the first of these that applies: a request from an agent; the connection, while it is lost; a request that this phone may not answer; news of a session that failed or finished; a session that waits at the computer; and otherwise **Nothing waits**. A request never opens by itself and no page turns by itself: tap the card.

**Numbers and colours.** Keys are numbered through a profile, from F13, as on a keyboard's top row. The card has the first number of each page. A key has the colour of what it does, or the one you give it: in the editor, choose the key and pick under **Colour**. Orange is only for what needs you, and lime for what is switched on, live or connected.

**A key that needs a hold** has a ring around its mark. Keep your finger down until the ring is full.

**What a key says.** An arrow behind a word says that a tap opens something. Without an arrow a tap presses the key.

| A key says | What it means |
|---|---|
| **Sent** | The press has left the phone, and the computer has not answered yet |
| **Done**, **Passed** | It was done, or a macro ended well |
| **Failed** | It did not work. A tap shows why, and lets you try again |
| **At the computer** | Something there stands in the way, such as a password field. A tap says what to do |
| **Not sent** | It never arrived, and nothing happened |
| **Not sure** | The press left and no answer came. A tap shows what is known, and the page changes once the phone has learned what happened. It offers to press again only if nothing arrived. If it can't be learned any more, look at the computer, then tap **Got it**: the key can be pressed again |
| **Let go too early** | A hold was not held long enough, and nothing was sent |
| **Off in the editor**, **Not allowed**, **Not finished**, **Private link only**, **No microphone** | The key can't be used now, and says why |

While a key says **Failed**, **Not sure** or **At the computer** with an arrow, no touch presses it: a tap or a hold opens the reason. It presses again once the word has gone. A key that shows what a script printed does the same while it says **Not sure**; one whose script failed says why and runs again at a tap.

## Make a deck

Choose **Open editor** on the Mac, then **Deck**. Drag an app, action, or widget onto a page. A page has 18 places, six by three when the phone is held sideways and three by six upright. The four at the top left are kept for requests from your agents, so 14 are yours. Resize a key up to 2 × 2, undo an edit, or use **+** to add a page. Changes save automatically. The editor is dark or light, as your Mac is set.

Press **/** to search the keys on your deck and everything you can add; **Enter** takes the first result. Click keys with **⌘** or **⇧** held to move, copy, or remove several at once, or to give them one colour. A new key that runs a command asks for a hold; you can change that on the key. For a shortcut key, click **Record** and press the keys. The browser keeps some of them for itself, such as ⌘W, so choose those with the buttons.

In **Macros**, choose a step to change or delete it in the panel at the right.

### Undo, or a question first

What **Undo** can bring back, such as a key, page, profile, macro, or step, is removed at once, and a message offers **Undo**. Before something it can’t bring back (removing a phone, going back to Wi-Fi, switching to an encrypted connection, turning an agent off, or quitting) the editor says what you lose and asks first.

### Go back, back up, start again

The top line says whether your work is saved. **Not saved** comes with the reason and **Try again**. If a value is refused, everything else is still saved, and the field says what is wrong. If the deck was changed in another editor window, you choose between the newer version and yours. A key that still lacks something, such as an address, stays on your deck as a draft: phones show it as not usable.

- **One page:** on **Deck**, choose **History**. Pick a change to see the page as it was, then **Restore this page**. A page you deleted is in the profile’s panel, under **Deleted pages**. **Overview → Recent changes** leads to the same places.
- **The last change:** **Settings → Go back to it** takes back the whole of it.
- **A backup:** **Settings → Save a backup** writes your deck, macros, styles, and settings to one file. It holds your commands and stored texts as you wrote them, so keep it where only you can read it. Paired phones, keys, and certificates are not in it.
- **Restore:** **Restore from a file** says what differs and asks first. A file that was changed, or that was made on another Mac, arrives with everything that can start something switched off, and keeps your own settings apart from the look and its styles, the clock, **Follow the front app**, and **Keep the phone awake**.
- **Start again:** **Settings → Reset** gives you the deck of the first start and removes every paired phone and the history. It can’t be taken back, so save a backup first. Your connection and the agents’ own files stay.

The history stays on this Mac, for 30 days at most. It includes what you have deleted since; **Delete the history** removes it.

Beside the folder of a project, **Choose** opens the Mac’s own window for folders. Typing the path works too.

![The Mac editor beside a paired deck and an agent request, using demo data.](images/hero.png)

Start with app launchers, links, media controls, or a key that locks the Mac. Add a macOS Shortcut, copy a snippet, or trigger a [keyboard shortcut you’ve configured](#security-and-privacy). For more than one step, start with an editable macro. Macros and script widgets need **Run macros and shortcuts**.

### Try a starter

- **On a call:** put **Mic**, a **Volume slider**, and **Meeting mode** together. The starter mutes the Mac’s microphone and opens Zoom if it’s installed.
- **In a project:** place **Start project**, **Run tests**, and **Build** below your Git status. The starters use `npm run dev` on port `3000`, `npm test`, and `npm run build`. Edit the commands to fit your project.
- **Between tasks:** combine a clock with the **Battery**, **Free disk space**, and **Commits today** script widgets. They run on the Mac, so use a trusted phone.

### Make it look like yours

In **Style**, choose one of six looks: **Tide** (the standard), **Graphite**, **Mono**, **Midnight**, **Moss**, or **Paper**, which is light. A look is worn at once by all your phones, and **Undo** takes it back.

Change one of the twelve settings and you have a style of your own: base, colour, tint, contrast, ground, second colour, surface, corners, gap, weight, mark, and hold signal. The preview follows while you move a control, and your phones change when you let go. If text could no longer be read, AfterF12 makes it lighter or darker and says so. You can keep up to 12 styles.

**Save as a file** writes a style to a file that you can pass on, and **Add from a file** brings one in. An added style isn't worn until you choose **Wear it**. A request from an agent never follows a style: apart from light or dark, it looks the same in every one.

**Default look** brings back Tide. If you can't read the deck on a phone, add `?plain` to the end of its address to see the default look on that phone.

![The Style page with its six looks, a sample deck in Midnight, and the twelve settings.](images/look.png)

### Put command output on a key

In **Deck → Widgets**, drag **Script** onto the grid. For a teammate’s local time, paste this into **Command**:

```sh
TZ=America/Los_Angeles date '+%H:%M %Z'
```

Click **Test** to run it on the Mac and preview the key. Set **Runs** to **Every minute**. Scheduled keys run only while a phone with **Run macros and shortcuts** is connected. For a richer widget, print `@value 42` on its own line for a progress bar, or `@state ok` / `@state bad` for a status color.

### Share a layout

Export just the pages you want as a template and reconnect them to projects on another Mac. Review commands, text, and labels before sharing: the editor marks lines that may be private, and you decide about each with **Leave it in** before you can save or copy the file. When you use a template, you see what each key does before anything is added. Imported commands stay disabled until you turn them on, which you can do once their whole text has been in view.

## Claude Code and Codex

Both integrations are optional. To connect one, open **Agents**, choose one, press its first switch, read the change, then **Turn on**. In Codex, use `/hooks` to review and trust the entries.

AfterF12 adds a **Sessions** page if it detects an agent on first launch. You can also add **Sessions** and **Approvals** keys in **Deck**. Grant **Answer requests** only to phones you trust with commands and proposed changes.

Open a pending request to review the command or change, answer a question, or deny a request with a reason. Some approvals require a hold. To take back pending requests, choose **Answer at the computer** from the menu bar.

![The demo deck in Graphite, a request to run npm test, and the same deck in Paper.](images/screens.png)

### Optional integrations

- **Project status:** check Git changes and the last detected test run. For pull requests and checks, sign into the [GitHub CLI](https://cli.github.com/) and enable **Settings → Ask GitHub about pull requests**.
- **Usage limits:** opt into a widget for either agent. Readings come from Claude Code’s status line or Codex’s local session files.
- **Follow-ups:** a prompt key can send a saved prompt to an eligible waiting Claude Code session with its existing permissions (Claude Code 2.1.333+). Otherwise the key copies the prompt for you to paste.
- **Locked-phone alerts:** use HTTPS, a browser with Web Push, and an awake Mac. Enable **Phones → Notifications** on the Mac, then **Notify when locked** in the phone’s profile menu. The browser’s push service delivers the notification. Review the request in the deck.

## Security and privacy

The editor listens only on the Mac’s loopback address. Pairing gives each phone its own key to sign requests. Signing doesn’t encrypt traffic: use [HTTPS](#choose-a-connection) for sensitive work. GitHub, Tailscale, and Web Push are optional and off by default.

**View only** still shows the deck, running apps, and session names and states. **Full control** adds ordinary keys, macros, approvals, and session management. Macros and scripts can run commands as your Mac user. Grant only the permissions each device needs, and use **Phones → Remove** to revoke a pairing.

Two permissions are separate even from **Full control** and require HTTPS:

- **Read titles, names and conversations** unlocks pull request titles, check names, and optional conversation history. History is off by default; turn it on under **Agents** with **Keep conversations for your phones**. When it’s enabled, AfterF12 keeps the last 50 entries per session in memory until it quits.
- **Press shortcuts and type stored text** allows only shortcuts and text configured on the Mac. Launch `AfterF12.app`, enable **Settings → Keyboard** in the editor, then choose **Ask macOS**. Media keys also need that Mac permission, but use the phone’s ordinary **Press keys** permission.

AfterF12 stores settings, device keys, and certificates in `~/Library/Application Support/AfterF12` unless you specify a folder with `-data`. Keep that folder private. Before you update, quit AfterF12 and copy the folder: for now a new version can start with new settings. It then keeps your file beside them, as `config.json.broken-` and a number, and your phones stay paired.

## When something doesn’t work

Open **Help** in the editor, or choose a question under **If something does not work** on **Overview**. Start from what you see:

| You see | What Help checks |
|---|---|
| **The phone can’t connect** | This computer’s network, the page for phones, whether a phone reached it, and its code |
| **A key does nothing** | The last presses that reached this computer, and what came of each |
| **A request doesn’t arrive** | The last request, from the agent to the phone |
| **No notification arrives** | The encrypted connection, the switch, and each phone’s sign-up |
| **The phone shows an old deck** | What is saved here against the profile each phone shows |

Each answer gives one cause and one step. It is called **The cause** only where the program knows it, and **Most likely** otherwise. The checks run on this computer and send nothing. To answer them, AfterF12 keeps the last presses, requests and tries to pair in memory for an hour, without names, commands or texts. All of it is gone when you quit. A tap on a key that needs a hold never leaves the phone, so it isn’t listed.

If a question stays open, **Open the log** shows the folder with what the program noted, without your data.

Two things Help doesn’t cover:

- **The editor asks you to sign in again.** Use **Open editor** from the menu bar for a fresh link. Reopen the app if the menu icon is hidden.
- **Keyboard actions stopped after rebuilding.** The default build uses an ad hoc signature. You may need to remove and re-add AfterF12 under **System Settings → Privacy & Security**. The editor’s **Keyboard** section names the pane for your macOS version.

[Report a problem](https://github.com/en3rypt/afterf12/issues/new) · [Back to AfterF12](../README.md)
