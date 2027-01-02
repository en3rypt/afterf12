# AfterF12 roadmap

Last updated: 2 January 2027.

This is the one place that says what AfterF12 has, what comes next, and what it leaves out. It replaces the earlier feature lists.

**Where it is going:** any phone or tablet as a control deck for any computer (Mac, Windows or Linux), in the browser, local by default.

**The order in short:** make what exists dependable, make it possible for others to install, then add one new feature, a read-only system monitor. Everything else waits behind those three.

## How to read the status words

| Word | Meaning |
|---|---|
| **Built** | In the code and passing the automated tests. Those tests use simulated phones, agents and services |
| **Partial** | Some of it is built. The row says which part |
| **Planned** | Not started |
| **Not planned** | Left out on purpose. See [Not planned, and why](#not-planned-and-why) |

**Built does not mean checked.** A feature is checked when someone has used it on a real device and written the date into the [table of real-device checks](#real-device-checks). As of this date that table has one row. Nothing is recorded for iPhone, iPad, Tailscale, Codex, pull requests through a real `gh`, notifications through a real push service, keyboard and media keys, or installing the deck as an app.

## Principles that every feature keeps

- **Nothing is required besides the program and a browser.** No account, no phone app, no cloud relay, no subscription.
- **Local by default.** Anything that contacts an outside service is optional, stays off until switched on, and says what it sends.
- **Each phone has its own permissions.** A feature that shows more or does more needs a permission that can be withheld.
- **A press never repeats by itself.**
- **Quality first, size second.** Sizes are figures to watch, not limits: `make check` and `make build` report them, say when one is above its figure, and go on. Nothing is left out or shortened to stay under one.

### Sizes

| What | Figure to watch | Measured | Above it by |
|---|---|---|---|
| The phone's first load, download | 32,768 bytes | 48,605 | 15,837 |
| The phone's first load, source | 83,968 bytes | 178,451 | 94,483 |
| Files loaded on demand, all together, download | 61,440 bytes | 115,857 | 54,417 |
| The largest file loaded on demand, download | 8,192 bytes | 12,247 | 4,055 |
| What a phone loads by itself after the first load, download | 28,672 bytes | 62,662 | 33,990 |
| The setup page, download | 6,144 bytes | 5,154 | |
| The editor, packed | none | 247,184 | |
| The program | 10,485,760 bytes | 10,976,034 | 490,274 |

The numbers are from 2 January 2027. A figure that is passed is not a fault and stops no build. What is loaded on demand still stays out of the first load, so that the deck appears as fast as it can.

## Now: the next three months

Three tracks, in this order. Nothing from [Next](#next-in-this-order) starts before the release test of track 1 passes.

### Now 1. Make it dependable

The deck should be dependable whether you switch back to it on your everyday phone or leave a tablet on your desk all day. After a meeting you should be able to tell whether the computer is reachable, which readings are current, which actions succeeded and what still needs you.

| Work | Status | Done when |
|---|---|---|
| Real-device checks | Partial | Every row of the table below has a date or a written-down problem |
| Install the deck as an app on Android | Built, not checked | The eight rows of the hand check in section 96.9 of the [specification](spec.md) |
| Tell five outcomes of a press apart: not sent; sent, outcome unknown; confirmed; failed; needs the computer | Built, not checked | Each outcome has its own look, and the release test below passes |
| Fresh state after a reconnect, before sensitive keys can be pressed | Partial: the phone reconnects and reloads its state by itself | The release test below |
| No repeated action after a lost answer | Built: a repeated request is answered from memory for two minutes | Zero repeats in 100 controlled interruptions |
| Show which computer is connected and how old each reading is | Partial: the line of status names the computer, and usage, Git, script and volume readings show their age when they are old or the connection is lost | Every live reading shows its age once it is stale |
| One failed widget doesn't break the rest of the deck | Planned | A widget that throws shows its own error, and the other keys still work |
| Pair without a camera | Built, not checked | A phone with a broken or covered camera can be paired |
| Simpler HTTPS setup | Planned | Fewer steps than today, measured on a new phone. |
| Setup diagnostics and guided troubleshooting | Built, not checked | "The phone can't connect" leads to a named cause without reading a log |
| Restore one older page without touching the others | Built, not checked | Restoring a page keeps other pages, newer edits and removed phones as they are |
| Read a request to the end before approving it, and know what became of the answer | Built, not checked | The rows of section 114.6 of the [specification](spec.md) |
| A page for each session, its conversation, prompts and new sessions | Built, not checked | The rows of section 115.5 |
| This phone's settings, notifications and home screen | Built, not checked | The rows of section 116.4 |
| Pairing, a lost connection and the certificate, step by step | Built, not checked | The rows of section 117.7 |

#### Real-device checks

Add a row or a date whenever something is tried on a real device.

| Device and browser | Connection | What was checked | Date |
|---|---|---|---|
| Android phone, Chrome | Not recorded | Pairing by QR code, using the deck, Chrome's "Create shortcut" | 28 December 2026 |
| Android phone, Chrome | Own certificate | Installing as an app, notifications on a locked phone | |
| Android tablet, Chrome | | | |
| iPhone, Safari | | Pairing, Home Screen icon keeps its pairing, notifications | |
| iPad, Safari | | | |
| Any phone | Tailscale | | |
| Mac | | Claude Code, Codex, pull requests through `gh`, keyboard and media keys | |
| Android and iPhone | | An eight-hour desk test with sleep, charging, rotation and reconnects | |
| Android phone or tablet | | Reading and answering requests: how 0.4 s under a finger feels, a hard fling, zoom, sunlight (section 114.6) | |
| Android | Private | A request's notification on a phone locked for an hour | |
| iPhone, Safari | | Every menu name on the home screen page and in the certificate steps | |
| Android and iPhone | | TalkBack, then VoiceOver: from the deck to an answer | |
| Any phone | | The quiet deck and the rest screen, overnight on a charger | |

**Release test.** Sleep the phone, restart the program on the computer, interrupt the Wi-Fi, and lose the answer to an action that already ran. There must be no repeated effect, no key that looks usable but isn't, no stale approval, and no old queued action that runs by itself.

### Now 2. Make it possible for others to use

| Work | Status | Note |
|---|---|---|
| An open-source license | Implemented | [MIT](../LICENSE) for code and documentation. [Brand use](brand-guidelines.md#brand-use) is separate. |
| A security policy and a private way to report a problem | Planned | |
| A contribution guide | Partial: a section of the README | |
| Automated app checks | Implemented | [macOS CI](../.github/workflows/app-check.yml) runs `make check` and `make e2e` on PRs targeting `main` and pushes to `main` |
| A signed and notarized download | Partial | [DMG and Homebrew preview](../README.md#install) available for Apple silicon. Developer ID signing and notarization are still pending. |
| Lasting identifiers, settled before the first public release | Implemented | `com.en3rypt.afterf12` for the app, `com.en3rypt.afterf12.agent` for login, and `https://afterf12.en3rypt.com/` as the Web Push subject. |
| A product page at `afterf12.en3rypt.com` | Live | [AfterF12](https://afterf12.en3rypt.com/) |
| A trademark search for the name | Planned | Before the first public release |
| Bring a person's settings to a new version | Planned | Not before people depend on it. Until then a new version may start with new settings and keeps the old file beside them. |

**Done when** someone who has never seen the project can download it, start it, pair a phone and press a key within three minutes, without building anything.

### Now 3. A system monitor, the first new feature

See how your computer is doing on a phone or tablet without giving that device permission to run anything.

**First version:** processor activity, memory pressure, power source and battery, free disk space, and the age of each sample. As single tiles and as one full-screen dashboard.

**Rules for it**

- One sampler serves every phone, and it stops when nobody is looking.
- A new permission, "health only", gives the readings without app names, session names, scripts or agent activity. Today's "View only" still shows running apps and session names.
- A missing reading is shown as missing, never as zero.
- The readings come through the platform layer. Its interface is defined for Mac, Windows and Linux before the Mac side is written, so the same tiles work on all three later.

**Second step, after measuring the cost:** short trends, network rates, uptime, warnings for a reading that stays high, and a desk mode. Of the desk mode, the quiet deck and the rest screen are built: after 2 minutes without a touch the keys dim, and a switch on the phone adds a large clock with counts of sessions, which moves a little each minute against burn-in. A dashboard of readings and dimming at night are not built.

**Not in it:** temperatures and graphics load, because macOS has no public way to read them (to be confirmed), and lists of the busiest apps, which a health-only phone may not see.

**Depends on:** track 1's release test.

**Release test.** Connect two phones, hide the deck on one, then disconnect both. Sampling is shared and stops without viewers. The health-only phone sees no project names, scripts or agent activity. Missing data never appears as a valid zero.

## Next: in this order

### Next 4. Windows and Linux hosts

**Why here:** the tracks after this one hold the most system-specific code of the whole list: audio devices, what is playing, windows. Written for the Mac first, each would be written three times.

**State:** the Mac host is built. Windows only compiles: pairing, the tray icon and the desktop controls aren't there. Linux isn't started.

**Done when,** on each system: a phone pairs; app, link, volume and lock keys work; macros and scripts run; the editor works; the system monitor shows its readings; the checks run there; and the release test of track 1 passes on a real computer.

### Next 5. Media and audio

**Built:** volume slider, louder, quieter and mute keys, a microphone key that shows the live state, and play or pause, next and previous. The three media keys need the Mac's Accessibility permission. "Meeting mode" exists as a starter macro.

**Planned:** switching the output, choosing the microphone, a warning when headphones disconnect, volume presets, audio scenes (headphones, gaming, music, movie) with "restore what was before", what is playing with its artwork and position, favourite playlists, a sleep timer, presentation controls.

**Check before committing**

- **What is playing:** Apple restricted the system framework that most tools read it from. Written from memory, so confirm it.
- **Spotify:** its service needs a cloud sign-in. Controlling the app on the computer may do instead.

**Release test.** Mute twice, disconnect the headphones, change the output on the computer itself, and interrupt a slider while it is dragged. The deck shows the true state or shows it as unavailable. Nothing unmutes by itself and no toggle replays.

### Next 6. Developer controls

**Built:** Claude Code and Codex sessions, a page for each, approving and denying with reasons after reading to the end, answering questions, conversation history, usage limits, follow-up prompts, notifications on a locked phone, Git status, pull requests and checks, the last detected test run, script keys, macros with live output, and a "Start project" starter. The agent, GitHub and notification parts are not checked against the real services.

**Planned**

- **Agents:** one inbox for everything that needs you, a timeline of each session, forecasts of usage, more agents.
- **Git:** checks tied to the exact commit, the reason a workflow failed, a review-first push that names destination and branch, worktree conflicts, incoming review requests, a summary of changed files, GitLab and Gitea.
- **Environment:** Docker containers and Compose, development servers and their ports, a build and test dashboard, restarting local services, finding projects by itself.
- **Project Readiness:** one tile that says whether the work is committed, pushed, tested, passing, reviewed, and waiting for an agent's question.

**Keep in mind:** AfterF12's strength is that it is dependable, local and needs no app. This track favours Project Readiness and the inbox over a longer list of agent features.

**Release test.** Run two sessions with similar names, answer one request from another device, and make a local edit after the checks passed. The old approval disappears, and the earlier green result doesn't vouch for the new edit.

### Next 7. Productivity

**Built:** a clock, app keys, keyboard shortcuts, stored text, macros, shortcuts of the Shortcuts app, links, copying stored text.

**Planned:** a focus timer and other countdowns, world clocks, break reminders, an end-of-day summary, the calendar with a countdown to the next meeting and a one-tap join, a meeting checklist, camera and microphone controls, quick notes, checklists, morning and shutdown routines, workspace presets, "Since you left", and **Resume Work**: save the project, agent session, deck profile and timer before a meeting, and bring them back with one tap.

**Release test.** Switch profiles during a press, pause for a meeting, close the original session and reconnect. Only targets that still exist are restored, and restoring one page never overwrites newer edits elsewhere.

### Next 8. The editor

**Built:** drag and drop with undo, pages and profiles, keys up to 2 × 2, a colour for each key, a preview drawn as the phone draws it, six looks and styles of your own made from twelve settings, style files, a profile that follows the front app, a pinned profile, templates, search across keys, selecting several keys.

**Planned:** keys that stay on every page, linked keys that share one setting, separate layouts for phone and tablet and for portrait and landscape, other grid sizes, folders, copy and paste between profiles, your own images and icons, reusable key styles, dials and progress rings, accessibility work. A tablet has a deck of its own shape already, with a board above the keys; there are no switches for the board yet.

## Later: ideas that wait for evidence

None of these is scheduled. Each one names what would move it up.

| Idea | What would move it up |
|---|---|
| Smart home through Home Assistant: lights, switches, climate, sensors, scenes, energy, rooms | One real user pilots one workflow first |
| OBS and Discord voice status | The same |
| Visual automation, "when, if, then": conditions, schedules, triggers from apps, readings and webhooks, delays, reusable flows, a history, a test run | The monitor and audio state exist to trigger from |
| Several computers from one phone | Start with the cheap form, a list of saved decks. Each computer is a separate web address with its own certificate, so one page can't simply switch between them |
| A gallery of templates, icon packs, themes, recipes and dashboards | A template format that has stopped changing |
| A documented local API and a command line | After Next 4 |
| A widget format, an integration kit with a simulator, declared permissions | After the local API |
| Other languages | After the texts settle |
| A desktop browser as the controller | A request from a real user |
| A soundboard, push-to-talk | The audio track is done |
| Temperatures and graphics load | A public way to read them on each system |
| A history of past actions, cost forecasts, several agents working together | Requests from users of Next 6 |

## Not planned, and why

| Left out | Why |
|---|---|
| A marketplace that runs other people's code | It is the largest risk a tool with these permissions can take. Script keys and templates cover most of the need |
| Clipboard history on the phone | It would send whatever was copied, passwords included, to another device |
| Window management | A product of its own. A shortcut key can already drive a window manager |
| Volume for each app | macOS has no public way to set it |
| "Approve" inside a notification | A request is answered only on its own screen, after reading it |
| A required account, a cloud relay, or a native phone app | Against the principles above |

## Every feature and its status

"When" names the track. Rows that share a status are listed together.

### Foundation

| Feature | Status | When |
|---|---|---|
| Pairing by QR code | Built | |
| Wi-Fi, own certificate and Tailscale connections | Built | |
| Permissions for each phone | Built | |
| The deck in a browser, without an app | Built | |
| Installing the deck as an app on Android | Built, not checked | Now 1 |
| Reconnecting after sleep and network changes | Partial | Now 1 |
| Live state on keys, and what became of a press | Built, not checked: sound, sessions, requests, Git, usage and the outcome of a press | Now 1 |
| No repeated action after a lost answer | Built | Now 1, to prove |
| Pairing without a camera | Built, not checked | Now 1 |
| Simpler HTTPS setup, a connection indicator, isolated widget failures | Planned | Now 1 |
| Guided troubleshooting | Built, not checked | Now 1 |
| Backups and restoring single pages | Built, not checked | Now 1 |
| Feedback after each action | Built, not checked | Now 1 |
| A history of actions | Planned | Later |
| Checks on real Android, iPhone and iPad devices | Partial | Now 1 |

### System monitoring

| Feature | Status | When |
|---|---|---|
| Disk space and battery | Partial: as example scripts, which need the permission to run macros | Now 3 |
| Processor activity, memory pressure, sample age | Planned | Now 3 |
| A health-only permission, single tiles, a full-screen dashboard, one shared sampler | Planned | Now 3 |
| Trends, network rates, uptime, warnings for a reading that stays high | Planned | Now 3, second step |
| Desk mode: the quiet deck, a rest screen with a large clock, burn-in protection, touch to return, letting the screen go dark | Built, not checked | Now 3, second step |
| Desk mode: a dashboard of readings, night dimming | Planned | Now 3, second step |
| Keeping the phone's screen on | Built | |
| Opening Activity Monitor with one tap | Built: any app key does it | |
| The health of local services | Planned | Next 6 |
| Temperatures, graphics load, the busiest apps | Planned | Later |

### Media and audio

| Feature | Status | When |
|---|---|---|
| Volume slider, louder, quieter, mute | Built | |
| Microphone mute with live state | Built | |
| Play or pause, next, previous | Built | |
| Meeting mode | Partial: a starter macro | Next 5 |
| Output switching, microphone choice, headphone warning, volume presets | Planned | Next 5 |
| Audio scenes with "restore what was before" | Planned | Next 5 |
| What is playing, artwork, position and seeking | Planned | Next 5, after a check |
| Spotify, Apple Music, favourite playlists, a sleep timer, presentation controls | Planned | Next 5 |
| A soundboard, push-to-talk, OBS, Discord | Planned | Later |
| Volume for each app | Not planned | |

### Developer controls

| Feature | Status | When |
|---|---|---|
| Claude Code and Codex: sessions, approve and deny, questions, conversation history, usage limits | Built | |
| Reading a request to its end before approving, what became of it, all that waits | Built, not checked | Now 1 |
| Follow-up prompts, notifications on a locked phone | Built, not checked | Now 1 |
| Git status, pull requests, checks, the last test run | Built | |
| Script keys, macros with live output | Built | |
| Project start | Partial: a starter macro | Next 6 |
| One inbox, session timelines, more agents | Planned | Next 6 |
| Commit-aware checks, failure reasons, push preflight, worktree conflicts, review requests, changed-file summary, GitLab and Gitea | Planned | Next 6 |
| Docker, development servers, ports, a build and test dashboard, service restarts, project detection | Planned | Next 6 |
| Project Readiness | Planned | Next 6 |
| Cost forecasts, agents working together | Planned | Later |

### Productivity

| Feature | Status | When |
|---|---|---|
| Clock, app keys, keyboard shortcuts, stored text, macros | Built | |
| Timers, world clocks, focus sessions, break reminders, end-of-day summary | Planned | Next 7 |
| Calendar, meeting countdown, one-tap join, checklist, camera and microphone controls | Planned | Next 7 |
| Quick notes, checklists, routines, workspace presets, Resume Work, "Since you left" | Planned | Next 7 |
| Clipboard history, window management | Not planned | |

### The editor

| Feature | Status | When |
|---|---|---|
| Drag and drop, pages, profiles, key sizes and colours, looks, styles of your own, following the front app, pinning, templates, search, multi-select | Built | |
| Keys on every page, linked keys, layouts by device and orientation, grid sizes, folders | Planned | Next 8 |
| Copy and paste, own images, key styles, dials, progress rings, accessibility | Planned | Next 8 |
| Other languages | Planned | Later |

### Systems and devices

| Feature | Status | When |
|---|---|---|
| Mac as the host | Built | |
| Windows as the host | Partial: it compiles | Next 4 |
| Linux as the host | Planned | Next 4 |
| Android, iPhone and iPad in the browser | Built. Only one Android phone is checked | Now 1 |
| An icon on the home screen | Built | |
| Several computers, a desktop browser as the controller | Planned | Later |

### Automation, smart home and community

| Feature | Status | When |
|---|---|---|
| Visual automation | Planned | Later |
| Home Assistant | Planned | Later |
| Gallery, local API, command line, widget format, integration kit | Planned | Later |
| A plugin marketplace | Not planned | |

### Launch

| Feature | Status | When |
|---|---|---|
| Name, logo and README | Built | |
| MIT license, product page, DMG and Homebrew preview | Built | Now 2 |
| Security policy, Developer ID signing and notarization | Planned | Now 2 |
| Required app and website checks | Built | Now 2 |
| Contribution guide | Partial | Now 2 |
| Automated releases | [Tag workflow](macos-distribution.md#release-a-new-preview) | Mac previews; production requires release environment credentials |

## How progress is measured

These are targets, not measured results.

| Measure | First target |
|---|---|
| First useful action | 8 of 10 new testers succeed alone within three minutes on a home network. Certificate setup is measured apart |
| Response to a touch | Visible within 150 ms for 95 of 100 presses on a named reference network |
| Recovery | Fresh state within five seconds after the connection returns, or an explanation the user can act on |
| Repeated actions | None in 100 controlled interruptions |
| Cost of monitoring | No sampling without a viewer. Compare with zero, one and two phones |
| Permissions | Nothing restricted in a health-only answer, and no command run from an import that wasn't reviewed |
| A long day | An eight-hour desk test on Android and iPhone |

## Open decisions

1. **The size rule for features loaded on demand: decided.** Quality comes first. Every size, of the first load, of a file, of all files together and of the program, is a figure to watch: it is measured and reported, and stops no build. So no limit for each feature is needed, and no planned feature waits for one. See [Sizes](#sizes).
2. **When to port.** This roadmap defines the monitor's interface for all three systems first and ports the host at Next 4. Porting before the monitor is the other defensible order.

## See also

- [Build specification](spec.md), for what was built and how it was tested
- [Brand guide](brand-guidelines.md), for the name, the logo and how to describe the product
