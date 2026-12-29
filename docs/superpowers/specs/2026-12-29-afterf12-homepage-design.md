# AfterF12 homepage

The public address will be `afterf12.en3rypt.com`. The page should answer three questions before asking visitors to build from source: what does my device become, what can I do with it, and what runs on my Mac?

## First screen and product tour

Use Studio’s light background, official graphite lockup, lime F12 keycap and italic “You decide.” Lead with **your phone or tablet**. A dedicated device is optional. The main action leads to a simulation on this page. The second leads to macOS requirements and build instructions.

Show the Mac editor next to the matching browser deck using the project’s sample screenshots. Let the visitor compare the layout, appearance and an optional command request. On narrow screens prioritize one readable phone, with a separate editor view. No automatic cycling.

## Your day, in keys

Combine Daybook’s three moments with Key lab’s six keys in one section. Selecting a moment explains the task and points out the relevant controls. Pressing a key also selects the matching moment.

- Morning: open a project, run a sample test suite and inspect Git status. Leave the test result on its key.
- Midday: inspect a sample request to run `npm test`. Explain that Claude Code and Codex are optional.
- Meeting: toggle the sample microphone and reduce the sample volume without leaving the page.

Mark the simulation clearly. It uses local, temporary page state, never connects to a computer and never runs commands. Reset clears all state, including pending timers. A late test result must not overwrite feedback about a different key.

## Setup and limits

Explain QR pairing, permissions and the default unencrypted Wi-Fi mode. Link to the guide, the two-window local demo and the source build. Distinguish the Android phone checks from unverified tablets and iOS devices. Windows and Linux are not usable hosts yet.

Keep the static showcase separate from the packaged Mac app. Use local assets and no tracking. Keep the current product description, images, setup and support information readable without JavaScript. Provide keyboard controls, visible focus, live feedback and reduced-motion support.

## Review before publication

Check narrow and wide layouts, screen-reader names, every screenshot choice, timeline and key interaction, rapid changes during a test, reset, and links to the guide and README. Publish only the showcase at the approved subdomain, never the Mac editor, pairing server or demo server.
