# Accessibility

The target is **WCAG 2.2 level AA** on every page, in both themes. Most of it is proven on every `task e2e` run;
the rest is a short manual check before a release.

## What the tests prove

| Suite | Checks |
|---|---|
| `e2e/a11y.mjs` | [axe-core](https://github.com/dequelabs/axe-core) (WCAG 2.0–2.2 A/AA and best-practice rules) on every page in dark and light, and in an open modal |
| | One `h1` per page; the first Tab shows "Skip to content", which jumps into `main` |
| | Reflow at 320 px (1280 px at 400% zoom) with WCAG text spacing: no sideways scroll, no clipped text (1.4.10, 1.4.12) |
| | Reduced motion: nothing keeps moving except a slowed busy spinner |
| | Windows high contrast (forced colours): every control keeps a visible edge and focus ring |
| | Regions the server pushes into every second are not live regions; flash messages are announced politely |
| `e2e/pages.mjs` | Text contrast on every page in both themes; fits 360 px; only theme colours |
| `e2e/ui.mjs` | Component contrast, keyboard use of modal, dropdown, tabs and panels, and everything with JavaScript off |

axe-core is a test-only package, pinned to an exact version in `e2e/package.json`, with install scripts turned
off (`e2e/.npmrc`). The app never serves it.

New pages are picked up automatically if they are listed in `listedPages` in `e2e/lib.mjs`.

## Rules for new pages

- Build from `internal/ui`; its components carry the right roles, names and keyboard behaviour.
- One `<main id="main">` per page and one `h1`. Use `ui.PageHeader` with `Nested: true` when a header is
  only an example.
- Every control has a visible label, and its accessible name starts with that label (2.5.3): prefer
  "Mark paid: INV-1002" over "Mark INV-1002 paid".
- No `autofocus` on page load, and no `outline: none` without a replacement focus style.
- Anything the server pushes or polls into must not be `aria-live`. Use `ui.Table`'s `Refreshes` for a table
  that updates itself.
- Text must wrap: a row of controls needs `flex-wrap` so it reflows at 320 px.

## Manual check before a release

Automated rules find about half of real problems. Before a release, on the pages that changed:

1. **Keyboard only:** reach and use everything with Tab, Shift+Tab, Enter, Space, Esc and the arrow keys. Focus is
   always visible and never hidden behind something sticky.
2. **Screen reader:** VoiceOver (macOS: Cmd+F5) or NVDA (Windows, free). Navigate by headings (VO+Cmd+H / H) and
   landmarks (VO+U / D). Each control says what it is and what it does; errors and flash messages are read out.
3. **Zoom to 200% and 400%:** nothing overlaps or gets cut off.
4. **Windows high contrast or macOS Increase contrast:** everything is still visible.
