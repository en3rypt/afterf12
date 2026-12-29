# AfterF12 brand guide

![AfterF12](../brand/lockup.svg)

**What comes after F12? You decide.**

On a familiar keyboard, the function row stops at F12. On the screen beside it, the next key might mute a call, run a test suite, or show what a coding agent is waiting for. That last example matters: the screen can show the result as well as trigger the action.

Say **“after eff twelve.”** Write **AfterF12** as one word, with a capital A and F. Use `afterf12` for the executable, filenames and URL slug. Use **AfterF12 by en3rypt** when attribution helps. A *deck* is what you build in AfterF12.

## What to say

**Tagline:** Where your keyboard ends.

**Repository description:** Turn a phone or tablet into a custom control deck for your Mac. Run macros, watch live widgets and review coding-agent requests in your browser.

**First demo:** Scan the code on your Mac. Tap **Quieter** on your phone and watch the volume change. Then add a key of your own. No mobile app or cloud account required.

Use the question and answer for a launch or README. Use the shorter tagline beside an image of the product. In a store listing or search result, lead with the description. In the app, skip the slogan and name the action.

Lead with the task, then the technology. Use **tap** on the phone, **click** on the Mac, and **hold** when a decision needs deliberate confirmation. Say what actually happened: “Copied” is different from “Sent.” For a problem, give the next action: “This code expired. Click New code on your Mac.”

### Claims to keep precise

- **Today:** an Apple silicon Mac preview with a browser deck. Target browsers are Safari on iPhone and iPad and Chrome on Android. Don't imply native mobile apps or verified support for every device.
- **Roadmap:** Windows and Linux hosts. Keep the name and mark independent of any OS, streaming tool or particular coding agent.
- **Local by default:** ordinary Wi-Fi uses unencrypted HTTP. GitHub, Tailscale and Web Push are optional. Don't promise that all data stays on the computer or that every operation works over HTTP.
- **The name:** AfterF12 refers to the familiar row of function keys. It is not a browser extension, a required keypress or a technical limit. Pair the name with “phone or tablet control deck” on first contact, and write it joined, because “after F12” with a space reads as an ordinary phrase.
- **Distribution:** link to [AfterF12 Releases](https://github.com/en3rypt/afterf12/releases) or the [Homebrew tap](https://github.com/en3rypt/homebrew-tap). State that the preview isn't notarized and macOS may block it.

## Brand use

The [MIT License](../LICENSE) covers the code and documentation. It does not grant trademark rights in the AfterF12 name. The official logo, wordmark and app icons are not licensed under MIT.

You may use the name and artwork to identify the original project, show screenshots, and redistribute unmodified official builds. Use distinct branding for a modified distribution. You can credit AfterF12 without implying that your version is official or endorsed.

## Visual identity

The **next key** lifts out of the top stroke of an F. The slight tilt distinguishes it from a static grid. This silhouette works at favicon size without fitting “F12” inside a tiny square. The social card shows the idea in sequence: F10, F11, F12, your key, then controls you can put there.

- **Electric lime `#CAFA47`** on **graphite `#141414`** gives 15.2:1 contrast. Use it for the mark, F12 lettering, selected editor rail and primary editor/setup actions. Use black text on lime (17.3:1). Lime on white is only 1.2:1; use the graphite-backed lockup on light surfaces.
- **Porcelain `#F4F4F2`** on graphite gives 16.7:1 contrast. Use it for the “After” lettering. For a single-ink reproduction use one solid dark or light fill across the whole mark.
- **On the deck**, reserve orange for the existing attention and action cues. Keep success, error and activity distinct. Pair colors with text, icons or shape, as in the menu bar’s outline and filled states. See [WCAG: Use of Color](https://www.w3.org/WAI/WCAG22/Understanding/use-of-color.html).
- **Type:** the lettering is drawn as paths. Use system sans-serif for UI and system monospace for commands. Keep [interface tokens](../web/shared/tokens.css) local so the deck doesn't need a font download.
- **Spacing:** allow one detached key’s width around the mark in layouts. Use the mark alone below 160 px of horizontal space. Keep the gap and angle of the loose key. Don't add a glow or put the tagline inside the logo.

## Assets

- [Mark](../brand/mark.svg) and [wordmark](../brand/wordmark.svg) — editable SVG masters, no external fonts.
- [Horizontal lockup](../brand/lockup.svg) — README and documentation. Use “AfterF12” as alt text when the name isn't already adjacent.
- [Social preview](../brand/social.png) — 1280 × 640, ready for the repository’s social preview setting.
- [Phone and browser icon](../web/shared/icon.png) — 180 × 180, full bleed so the platform can mask it.
- [Mac app icon](../packaging/AppIcon.icns) — 16 through 512 points at 1× and 2×.

Edit the two SVG masters, then run `swift brand/export.swift` from the repository root on macOS. The exporter sets the spacing, backdrop and social key legends. Check in the regenerated assets and run `make check` and `make app`. Normal builds use the checked-in exports.
