---
version: alpha
name: watchet
description: >
  Dark-only design system for watchet, a self-hosted monitoring hub. This file
  is the shared foundation for the app (SPA) and the website.
colors:
  brand-green: "#29ea9e"
  brand-blue: "#0091ff"
  canvas: "#080908"
  surface: "#0e100e"
  surface-raised: "#151615"
  surface-selected: "#1d1f1d"
  line: "#1d1f1d"
  border-subtle: "#ffffff12"
  border: "#ffffff1a"
  border-strong: "#ffffff26"
  border-hover: "#ffffff33"
  fill-hover: "#ffffff0d"
  fill-pressed: "#ffffff14"
  track: "#ffffff14"
  text-primary: "#f4f5f4"
  text-secondary: "#bcbebc"
  text-tertiary: "#9d9f9d"
  text-muted: "#858785"
  text-disabled: "#545654"
  inverse: "#f4f5f4"
  inverse-hover: "#e3e5e3"
  inverse-pressed: "#d0d1d0"
  on-inverse: "#080908"
  success: "#29ea9e"
  danger: "#ff5a5f"
  warning: "#f08a3c"
  caution: "#e3ba00"
  info: "#3a93e6"
  neutral: "#686968"
  success-tint: "#29ea9e14"
  danger-tint: "#ff5a5f17"
  warning-tint: "#f08a3c17"
  info-tint: "#3a93e61f"
  neutral-tint: "#ffffff0d"
  success-edge: "#29ea9e40"
  danger-edge: "#ff5a5f50"
  warning-edge: "#f08a3c50"
  info-edge: "#3a93e652"
  neutral-edge: "#ffffff26"
  chart-1: "#0091ff"
  chart-2: "#29ea9e"
  chart-3: "#9e77dc"
  chart-4: "#d1649c"
  chart-5: "#9d9f9d"
  chart-grid: "#ffffff0f"
  link: "#0091ff"
  on-accent: "#ffffff"
  focus-ring: "#0091ff"
  focus-halo: "#0091ff40"
  danger-halo: "#ff5a5f40"
  selection: "#29ea9e40"
  backdrop: "#000000a6"
typography:
  heading-md:
    fontFamily: Manrope
    fontSize: 16px
    fontWeight: 600
    lineHeight: 24px
    letterSpacing: -0.01em
  heading-sm:
    fontFamily: Manrope
    fontSize: 14px
    fontWeight: 600
    lineHeight: 20px
    letterSpacing: -0.005em
  body-lg:
    fontFamily: Manrope
    fontSize: 16px
    fontWeight: 400
    lineHeight: 26px
  body-md:
    fontFamily: Manrope
    fontSize: 14px
    fontWeight: 400
    lineHeight: 22px
  body-sm:
    fontFamily: Manrope
    fontSize: 13px
    fontWeight: 400
    lineHeight: 20px
  label-md:
    fontFamily: Manrope
    fontSize: 14px
    fontWeight: 500
    lineHeight: 20px
  label-sm:
    fontFamily: Manrope
    fontSize: 13px
    fontWeight: 500
    lineHeight: 18px
  caption:
    fontFamily: Manrope
    fontSize: 12px
    fontWeight: 500
    lineHeight: 16px
  overline:
    fontFamily: Manrope
    fontSize: 11px
    fontWeight: 600
    lineHeight: 16px
    letterSpacing: 0.06em
    textTransform: uppercase
  mono-md:
    fontFamily: JetBrains Mono
    fontSize: 13px
    fontWeight: 400
    lineHeight: 20px
  mono-sm:
    fontFamily: JetBrains Mono
    fontSize: 12px
    fontWeight: 400
    lineHeight: 18px
rounded:
  xs: 2px
  sm: 4px
  md: 6px
  lg: 8px
  xl: 10px
  2xl: 14px
  full: 9999px
spacing:
  "0.5": 2px
  "1": 4px
  "1.5": 6px
  "2": 8px
  "3": 12px
  "4": 16px
  "5": 20px
  "6": 24px
  "8": 32px
  "10": 40px
  "12": 48px
  "16": 64px
  "20": 80px
  "24": 96px
  "32": 128px
components:
  button-primary:
    backgroundColor: "{colors.inverse}"
    textColor: "{colors.on-inverse}"
    typography: "{typography.label-sm}"
    rounded: "{rounded.sm}"
    height: 32px
    padding: 0 12px
  button-primary-hover:
    backgroundColor: "{colors.inverse-hover}"
  button-primary-pressed:
    backgroundColor: "{colors.inverse-pressed}"
  button-secondary:
    backgroundColor: transparent
    textColor: "{colors.text-primary}"
    borderColor: "{colors.border}"
    typography: "{typography.label-sm}"
    rounded: "{rounded.sm}"
    height: 32px
    padding: 0 12px
  button-secondary-hover:
    backgroundColor: "{colors.fill-hover}"
    borderColor: "{colors.border-strong}"
  button-ghost:
    backgroundColor: transparent
    textColor: "{colors.text-secondary}"
    typography: "{typography.label-sm}"
    rounded: "{rounded.sm}"
    height: 32px
    padding: 0 10px
  button-ghost-hover:
    backgroundColor: "{colors.fill-hover}"
    textColor: "{colors.text-primary}"
  button-danger:
    backgroundColor: "{colors.danger-tint}"
    textColor: "{colors.danger}"
    borderColor: "{colors.danger-edge}"
    typography: "{typography.label-sm}"
    rounded: "{rounded.sm}"
    height: 32px
    padding: 0 12px
  button-danger-hover:
    borderColor: "{colors.danger}"
  button-success:
    backgroundColor: "{colors.success-tint}"
    textColor: "{colors.success}"
    borderColor: "{colors.success-edge}"
    typography: "{typography.label-sm}"
    rounded: "{rounded.sm}"
    height: 32px
    padding: 0 12px
  button-success-hover:
    borderColor: "{colors.success}"
  input:
    backgroundColor: "{colors.canvas}"
    textColor: "{colors.text-primary}"
    borderColor: "{colors.border-strong}"
    typography: "{typography.body-md}"
    rounded: "{rounded.sm}"
    height: 32px
    padding: 0 10px
  input-hover:
    borderColor: "{colors.border-hover}"
  input-focus:
    borderColor: "{colors.focus-ring}"
    ring: 3px {colors.focus-halo}
  input-error:
    borderColor: "{colors.danger}"
  input-error-focus:
    borderColor: "{colors.danger}"
    ring: 3px {colors.danger-halo}
  textarea:
    backgroundColor: "{colors.canvas}"
    textColor: "{colors.text-primary}"
    borderColor: "{colors.border-strong}"
    typography: "{typography.body-md}"
    rounded: "{rounded.sm}"
    minHeight: 80px
    padding: 8px 10px
  select:
    backgroundColor: "{colors.canvas}"
    textColor: "{colors.text-primary}"
    borderColor: "{colors.border-strong}"
    typography: "{typography.body-md}"
    rounded: "{rounded.sm}"
    height: 32px
    padding: 0 8px 0 10px
  select-open:
    borderColor: "{colors.focus-ring}"
    ring: 3px {colors.focus-halo}
  select-error-open:
    borderColor: "{colors.danger}"
    ring: 3px {colors.danger-halo}
  select-listbox:
    backgroundColor: "{colors.surface-raised}"
    borderColor: "{colors.border}"
    rounded: "{rounded.lg}"
    padding: 4px
    maxHeight: 280px
  select-option:
    textColor: "{colors.text-secondary}"
    typography: "{typography.body-sm}"
    rounded: "{rounded.md}"
    height: 32px
    padding: 0 8px
  select-option-active:
    backgroundColor: "{colors.fill-hover}"
    textColor: "{colors.text-primary}"
  select-option-selected:
    textColor: "{colors.text-primary}"
    iconColor: "{colors.brand-blue}"
  checkbox:
    size: 16px
    rounded: "{rounded.sm}"
    borderColor: "{colors.neutral}"
  checkbox-checked:
    backgroundColor: "{colors.brand-blue}"
    textColor: "{colors.on-accent}"
  switch:
    width: 32px
    height: 18px
    rounded: "{rounded.full}"
    backgroundColor: "{colors.track}"
  switch-on:
    backgroundColor: "{colors.brand-blue}"
  badge-status:
    backgroundColor: "{colors.success-tint}"
    textColor: "{colors.success}"
    borderColor: "{colors.success-edge}"
    typography: "{typography.caption}"
    rounded: "{rounded.sm}"
    height: 20px
    padding: 0 6px
  status-dot:
    size: 8px
    rounded: "{rounded.full}"
    backgroundColor: "{colors.success}"
  uptime-bar:
    height: 28px
    gap: 2px
    rounded: "{rounded.xs}"
  card:
    backgroundColor: "{colors.surface}"
    borderColor: "{colors.border-subtle}"
    rounded: "{rounded.xl}"
    padding: 20px
  code-block:
    backgroundColor: "{colors.canvas}"
    textColor: "{colors.text-primary}"
    borderColor: "{colors.border-subtle}"
    typography: "{typography.mono-md}"
    rounded: "{rounded.lg}"
    padding: 12px 16px
  kbd:
    backgroundColor: "{colors.surface-raised}"
    textColor: "{colors.text-secondary}"
    borderColor: "{colors.border}"
    typography: "{typography.mono-sm}"
    rounded: "{rounded.xs}"
    height: 18px
    padding: 0 4px
  tooltip:
    backgroundColor: "{colors.surface-raised}"
    textColor: "{colors.text-primary}"
    borderColor: "{colors.border-strong}"
    typography: "{typography.caption}"
    rounded: "{rounded.md}"
    padding: 6px 8px
  callout:
    backgroundColor: "{colors.info-tint}"
    textColor: "{colors.text-primary}"
    borderColor: "{colors.info-edge}"
    typography: "{typography.body-sm}"
    rounded: "{rounded.lg}"
    padding: 12px 16px
---

# watchet design system

Dark theme only. There is no light theme yet; token names are semantic
(`surface`, `text-muted`), so a light theme can be added later by giving the
same names new values.

## Files

| Working on | Read |
|---|---|
| Anything visual | this file (tokens, base components, rules) |
| App screens (SPA) | this file + [docs/design/app.md](docs/design/app.md) |

A token used in two places lives here. A token or component used only by the
app or only by the site lives in its own file. Never copy a value from this
file into another one: reference it (`{colors.danger}`).

## Overview

watchet looks like a precise instrument panel: dark, quiet, and calm until
something breaks. The page is near-black with a faint green undertone. Edges
are 1px hairlines of translucent white. Corners are only slightly rounded
(4px on controls, 10px on cards). Depth comes from three surface steps, each
a little lighter than the last, almost never from shadows. The primary button
is white on dark, the brightest object on any screen, so the next action is
always obvious. With nothing broken, a screen is nearly colorless, and a
problem is the first thing the eye finds.

Color carries information. Status colors (green, red, orange, yellow, blue) appear
only where they mean a state. Brand green is the signature and is used
sparingly: the logo, the hero accent on the site, text selection, a few brand
moments. Brand blue marks what you can interact with: links, focus, the
active navigation item, checked controls.

The wordmark (`docs/brand/watchet-wordmark.svg`) is the W of the logo
(`docs/brand/watchet-logo.svg`) with its right arm raised into a green pulse line
that runs over "atchet" in Manrope 700 and fades out. The favicon is the logo on black.

Typography is Manrope throughout: medium weights, tight tracking on large
sizes, tabular figures for every number that changes. Code, IDs, commands and
stack traces use JetBrains Mono.

## Colors

All values are sRGB hex; OKLCH is given where it was the source. Alpha values
are 8-digit hex (`#rrggbbaa`).

### Brand

| Token | Hex | OKLCH | Use |
|---|---|---|---|
| `brand-green` | `#29ea9e` | 0.83 0.18 160 | Logo, site hero accent, eyebrow values, text selection, onboarding progress |
| `brand-blue` | `#0091ff` | 0.65 0.19 251 | Links, focus ring, active nav item, checked checkbox/switch/radio, chart series 1 |

Brand green never fills a button. The `success` status uses the same green (owner, 2026-12-08: brighter status colors than the first palette). Brand blue never
carries text on top of it (white on `#0091ff` is 3.2:1).

### Neutrals

Built from `canvas` at hue 145 with chroma 0.003 to 0.004, so grays share the
canvas undertone.

| Token | Value | OKLCH | Use |
|---|---|---|---|
| `canvas` | `#080908` | 0.138 0.003 145 | Page background, sidebar, inputs, code blocks |
| `surface` | `#0e100e` | 0.17 0.004 145 | Cards, panels, table containers |
| `surface-raised` | `#151615` | 0.20 0.004 145 | Popovers, menus, tooltips, dialogs |
| `surface-selected` | `#1d1f1d` | 0.235 0.004 145 | Active nav item, selected row, active segment |
| `line` | `#1d1f1d` | 0.235 0.004 145 | Solid dividers on canvas: header bottom, sidebar edge |
| `border-subtle` | `#ffffff12` | white 7% | Card and row borders |
| `border` | `#ffffff1a` | white 10% | Secondary buttons, kbd, menus |
| `border-strong` | `#ffffff26` | white 15% | Inputs, tooltips, emphasized edges |
| `border-hover` | `#ffffff33` | white 20% | Hovered inputs and cards |
| `fill-hover` | `#ffffff0d` | white 5% | Hover on rows, ghost buttons, menu items |
| `fill-pressed` | `#ffffff14` | white 8% | Pressed state |
| `track` | `#ffffff14` | white 8% | Empty uptime segments, meter and switch tracks |
| `text-primary` | `#f4f5f4` | 0.97 0.002 145 | Headings, body, values |
| `text-secondary` | `#bcbebc` | 0.80 0.003 145 | Descriptions, secondary values |
| `text-tertiary` | `#9d9f9d` | 0.70 0.003 145 | Labels, table headers, inactive nav |
| `text-muted` | `#858785` | 0.62 0.003 145 | Placeholders, timestamps, axis labels |
| `text-disabled` | `#545654` | 0.45 0.003 145 | Disabled text only |
| `inverse` | `#f4f5f4` | 0.97 0.002 145 | Primary button fill |
| `inverse-hover` | `#e3e5e3` | 0.92 0.003 145 | Primary button hover |
| `inverse-pressed` | `#d0d1d0` | 0.86 0.003 145 | Primary button pressed |
| `on-inverse` | `#080908` | | Text on `inverse` |
| `backdrop` | `#000000a6` | black 65% | Behind dialogs and drawers |

Translucent borders and fills adapt to whatever surface they sit on; use them
by default. Use solid `line` only where a border must look identical over
content that scrolls under it.

### Status

| Token | Hex | OKLCH | States |
|---|---|---|---|
| `success` | `#29ea9e` | 0.83 0.18 160 | Up, resolved, valid, backup succeeded |
| `danger` | `#ff5a5f` | 0.69 0.20 22 | Down, failed, expired, unresolved error, destructive actions |
| `warning` | `#f08a3c` | 0.73 0.15 54 | Degraded, expiring soon, threshold reached, slow |
| `caution` | `#e3ba00` | 0.80 0.16 93 | A day with a short downtime, only in uptime bars |
| `info` | `#3a93e6` | 0.65 0.15 250 | Maintenance, informational notices |
| `neutral` | `#686968` | 0.52 0.003 145 | Paused, pending, unknown, no data |

Each status color has a `-tint` (8 to 9% alpha, badge and callout fill) and an
`-edge` (25 to 31% alpha, badge and callout border). The neutral status uses `neutral-tint` and
`neutral-edge`, and its text is `text-tertiary`, because `neutral` itself is
too dark for text. `caution` has neither: no badge or callout uses it.

### Data visualization

| Token | Hex | OKLCH | Order of use |
|---|---|---|---|
| `chart-1` | `#0091ff` | 0.65 0.19 251 | First series (latency, CPU user, inbound) |
| `chart-2` | `#29ea9e` | 0.83 0.18 160 | Second series |
| `chart-3` | `#9e77dc` | 0.65 0.15 300 | Third series |
| `chart-4` | `#d1649c` | 0.65 0.15 350 | Fourth series |
| `chart-5` | `#9d9f9d` | 0.70 0.003 145 | Fifth series, "other", comparison periods |
| `chart-grid` | `#ffffff0f` | white 6% | Grid lines |

`chart-3` and `chart-4` exist for the app's charts only. The site uses brand
green and brand blue as its only accents, and its product mockups show charts
with one or two series.

Status colors are not series colors. In charts, `warning` and `danger` draw
only thresholds and incident bands, and `info` draws maintenance bands. More
than five series: group the rest into "other" in `chart-5`.

### Interaction

| Token | Value | Use |
|---|---|---|
| `link` | `#0091ff` | Inline links; underline on hover |
| `on-accent` | `#ffffff` | Check marks and radio dots on `brand-blue` (icons only, 3.2:1 passes the 3:1 rule for graphics) |
| `focus-ring` | `#0091ff` | 2px outline, 2px offset, on `:focus-visible` |
| `focus-halo` | `#0091ff40` | 3px halo around a focused input |
| `danger-halo` | `#ff5a5f40` | 3px halo around a focused input that has an error |
| `selection` | `#29ea9e40` | `::selection` background; text stays `text-primary` |

### Contrast (WCAG 2.2)

Checked against `canvas`, `surface`, `surface-raised` and `surface-selected`:

- `text-primary`, `text-secondary`, `text-tertiary` pass AA everywhere;
  `text-muted` is 4.58:1 at worst (on `surface-selected`).
- `success`, `danger`, `warning`, `caution`, `info`, `brand-blue`, `chart-3`, `chart-4`
  are 4.7:1 or better on every surface, so they work as text.
- Status text on its own `-tint` passes AA on `canvas`, `surface` and
  `surface-raised` (4.5:1 or better). On `surface-selected` it drops to
  4.1:1, so a badge inside a selected row loses its fill and keeps the edge.
- Non-text marks that carry meaning (status dots, uptime segments, chart
  lines, checkbox borders, focus ring) are 3:1 or better.
- Card borders are decorative and stay below 3:1 on purpose. Inputs are
  identified by `border-strong`, a darker fill than the card and an
  always-visible label.

## Typography

### Families

- Sans: `"Manrope", ui-sans-serif, system-ui, -apple-system, "Segoe UI", sans-serif`
- Mono: `"JetBrains Mono", ui-monospace, SFMono-Regular, Menlo, Consolas, monospace`

Both are self-hosted woff2 files in the SPA bundle (variable fonts, subsets
latin, latin-ext, cyrillic), `font-display: swap`, Manrope latin preloaded.
No Google Fonts or other CDN: a self-hosted hub must not call third parties.
Weights in use: Manrope 400, 500, 600 (700 only for the wordmark),
JetBrains Mono 400 and 500.

### Shared styles

| Token | Size / line | Weight | Tracking | Use |
|---|---|---|---|---|
| `heading-md` | 16 / 24 | 600 | -0.01em | Card and section titles |
| `heading-sm` | 14 / 20 | 600 | -0.005em | Sub-section titles, dialog titles on mobile |
| `body-lg` | 16 / 26 | 400 | 0 | Lead paragraphs |
| `body-md` | 14 / 22 | 400 | 0 | Default text, inputs |
| `body-sm` | 13 / 20 | 400 | 0 | Secondary text, help, callouts |
| `label-md` | 14 / 20 | 500 | 0 | Nav items, large buttons |
| `label-sm` | 13 / 18 | 500 | 0 | Buttons, form labels |
| `caption` | 12 / 16 | 500 | 0 | Badges, meta, table headers |
| `overline` | 11 / 16 | 600 | 0.06em | Uppercase group labels |
| `mono-md` | 13 / 20 | 400 | 0 | Code blocks, commands, URLs in detail views |
| `mono-sm` | 12 / 18 | 400 | 0 | Stack frames, IDs, kbd, inline code |

Metric styles live in the app file; display styles belong to the website.

### Rules

- Tracking tightens with size: -0.01em at 16 to 20px, -0.02em at 24 to 36px,
  -0.035em at 48px, -0.045em at 60px and up. Text below 14px has no negative
  tracking.
- Headings are 600 in the app and 500 at 28px and up on the site.
- Every number that updates or sits in a column uses
  `font-variant-numeric: tabular-nums`. Manrope ships `tnum`, `zero` and
  `case`; keep them when subsetting.
- Inline code: `mono-sm`, `surface-raised` fill, `rounded.xs`, 0 4px padding.
- Sentence case everywhere. No all-caps except `overline`.
- Body text measure: at most 72 characters.

## Spacing

4px base. Token names match the Tailwind scale (`"4"` = 16px = `p-4`). The app
sizes everything in rem (arbitrary values too: `text-[0.8125rem]`, not
`text-[13px]`), so screens 2200px and wider get the whole UI at 125% from the
root font size. Steps used most: 4, 8, 12, 16, 24, 32. Section rhythm on the
site: 64, 96, 128.

| Gap | Use |
|---|---|
| 4px | Icon to its label inside small controls |
| 6px | Dot to text in a badge, label to input |
| 8px | Buttons in a group, icon to text in buttons |
| 12px | Table cell padding (horizontal), list items |
| 16px | Form fields, card content blocks, mobile gutter |
| 20px | Card padding (app) |
| 24px | Between cards, page padding (tablet), dialog padding |
| 32px | Page padding (desktop), between page sections |

## Shapes

| Token | Value | Use |
|---|---|---|
| `xs` | 2px | Eyebrow chips, kbd, inline code, uptime segments |
| `sm` | 4px | Buttons, inputs, checkboxes, badges |
| `md` | 6px | Menu items, tooltips, segmented controls |
| `lg` | 8px | Popovers, menus, code blocks, callouts |
| `xl` | 10px | Cards, panels, dialogs |
| `2xl` | 14px | Showcase windows on the site |
| `full` | 9999px | Status dots, avatars, switches, count pills |

Nested corners: inner radius = outer radius minus the padding between them,
never larger than the outer one.

## Elevation and depth

| Level | Surface | Border | Shadow | Use |
|---|---|---|---|---|
| 0 | `canvas` | none | none | Page |
| 1 | `surface` | `border-subtle` | none | Cards, panels, tables |
| 2 | `surface-raised` | `border` | `0 8px 24px -8px #000000b3, inset 0 1px 0 #ffffff0a` | Popovers, menus, tooltips, toasts |
| 3 | `surface-raised` | `border` | `0 24px 64px -16px #000000cc, inset 0 1px 0 #ffffff0a` | Dialogs, command palette, drawers |
| Showcase | `surface` | none | `0 0 0 1px #ffffff1f, 0 32px 64px -24px #000000a6, 0 12px 24px -12px #00000066` | Product windows on the site |

Dialogs and drawers sit on `backdrop`, no blur. The top inset highlight
(`#ffffff0a`) is the only light effect on raised surfaces.

## Motion

| Token | Value | Use |
|---|---|---|
| `duration-instant` | 100ms | Color and background on hover |
| `duration-fast` | 150ms | Buttons, switches, checkboxes |
| `duration-base` | 200ms | Popovers, tooltips, menus, tabs |
| `duration-slow` | 300ms | Dialogs, drawers, toasts |
| `duration-showcase` | 600ms | Site showcase transforms |
| `ease-standard` | `cubic-bezier(0.2, 0, 0, 1)` | Default |
| `ease-out` | `cubic-bezier(0.2, 0.7, 0.2, 1)` | Entrances, showcase lifts |

Popovers enter with opacity and a 4px slide from their anchor; dialogs with
opacity and scale from 0.98. Nothing bounces. `prefers-reduced-motion` is ignored: Windows reports
`reduce` whenever its "Animation effects" are off, so people who never asked
for it lost every animation (2026-12-12).

## Iconography

- Lucide (the shadcn-svelte default), stroke width 1.5.
- Sizes: 14px in 28px controls and badges, 16px by default, 20px in empty
  states and feature tiles.
- Icons take `currentColor`. Default color `text-tertiary`; `text-primary`
  when active or hovered. Status icons take their status color.
- An icon-only button always has an `aria-label` and a tooltip.

## Base components

### Buttons

Sizes (height / horizontal padding / type):

| Size | Height | Padding | Type | Use |
|---|---|---|---|---|
| `sm` | 28px | 10px | `label-sm` | Table row actions, toolbars |
| `md` | 32px | 12px | `label-sm` | Default in the app |
| `lg` | 36px | 14px | `label-md` | Form submit, site header |
| `xl` | 42px | 16px | `label-md` | Site hero and CTA |

Variants:

- **Primary**: `inverse` fill, `on-inverse` text. One per view. Hover
  `inverse-hover`, pressed `inverse-pressed`.
- **Secondary**: transparent, `border` edge, `text-primary`. Hover
  `fill-hover` and `border-strong`.
- **Ghost**: transparent, `text-secondary`. Hover `fill-hover` and
  `text-primary`. Toolbars, icon buttons, menus.
- **Danger**: `danger-tint` fill, `danger-edge` edge, `danger` text. Hover
  turns the edge solid `danger`; the fill stays, because a denser fill drops
  the text below 4.5:1 inside dialogs. Every destructive action, including
  the confirm button in its dialog.
- **Success**: the danger button's twin in `success`: `success-tint` fill,
  `success-edge` edge, `success` text, hover turns the edge solid `success`.
  For actions that bring an object back to a healthy or accepted state
  (Resolve, Resume checks, Mark as fixed, Approve), and as the positive
  choice next to a danger button ("Resolve" beside "Delete issue"). Not a
  replacement for the white primary: a form submit or "Add site" stays
  primary. At most one success button per group. App only: on the site,
  status colors stay inside product mockups.
- **Link**: `link` color, no padding, underline on hover.

Icon and label gap 6px; a trailing arrow sits 4px from the label. Disabled:
40% opacity, no hover. Loading: a 14px spinner replaces the leading icon, the
width stays the same.

### Form controls

- **Input**: `canvas` fill, `border-strong` edge, `rounded.sm`, 32px high,
  `body-md`, placeholder `text-muted`. Hover `border-hover`. Focus:
  `focus-ring` edge plus a 3px `focus-halo`. Error: `danger` edge, 12px
  `danger` message below; focused with an error, the edge stays `danger` and
  the halo becomes `danger-halo` (the error color wins over the focus color).
- **Textarea**: the input's colors and states, 8px 10px padding, 80px min
  height (3 lines), resizes vertically only, scrolls past 320px. Code-like
  content (headers, JSON bodies, YAML) uses `mono-sm`. An optional counter
  sits under the right edge in `caption` weight 400 `text-muted`, `danger`
  once over the limit.
- **Select** (closed): the input's colors and states, 8px right padding with
  a 16px chevron in `text-tertiary`; the value in `text-primary`, the
  placeholder in `text-muted`. Open: the trigger takes the focus style and
  the chevron turns 180°; with an error it keeps the `danger` edge and
  `danger-halo`.
- **Select listbox** (open): level 2 surface (`surface-raised`, `border`,
  `rounded.lg`, the level 2 shadow), 4px below the trigger (above it when
  there is no room), at least the trigger's width, 4px padding, max 280px
  high, then scrolls. Options: 32px, `rounded.md`, `body-sm`,
  `text-secondary`; the hovered or keyboard-active option gets
  `fill-hover` and `text-primary`; the selected option is `text-primary`
  with a 16px `brand-blue` check at the right; disabled options
  `text-disabled`. Group labels in `overline` `text-muted`. More than 10
  options: a borderless search field with a 16px search icon on top,
  `line` under it, and "No matches" in `body-sm` `text-tertiary` when the
  filter is empty. Multi-select: a checkbox at the left of each option
  instead of the check, and the trigger shows the first value and "+N".
- **Label**: `label-sm`, `text-secondary`, 6px above the control. Help text:
  `caption` weight 400, `text-tertiary`, 6px below.
- **Checkbox**: 16px, `rounded.sm`, `neutral` edge. Checked: `brand-blue`
  fill, white check. Error: `danger` edge, and the focus outline turns
  `danger`. Disabled, checked or not: `border-default` edge, `fill-hover`
  fill (`fill-pressed` when checked), `text-muted` check, `text-disabled`
  label. **Radio**: same, `rounded.full`, white 6px dot.
- **Switch**: 32x18 track, `track` off and `brand-blue` on, 14px
  `text-primary` knob.
- **Number input** (`common/NumberInput.svelte`): the input's look, the unit
  inside on the right in `caption` `text-tertiary`, and a 20px column of up
  and down buttons at the right edge that shows on hover and focus (no native
  spinner). Every number field uses it.
- Other disabled controls: 40% opacity.

### Status

- **Status dot**: 8px circle in the status color with a 3px halo at 20% of the
  same color (`box-shadow: 0 0 0 3px color-mix(in srgb, <color> 20%, transparent)`).
  A dot for an ongoing incident pulses: the halo grows to 6px and fades,
  1.6s, infinite. Only `danger` and `warning` dots pulse.
- **Status badge**: 20px high, `caption`, `rounded.sm`, 6px dot + label,
  status `-tint` fill, `-edge` border, status color text. Labels are words,
  never color alone: Up, Down, Degraded, Maintenance, Paused, Pending.
- **Uptime bar**: a row of equal vertical segments, 2px gap (1px past 30
  segments, so 90 days fit a table column; segments shrink, never overflow),
  28px high, `rounded.xs`. One segment per day (or per bucket); color is the worst state
  in that bucket: `success`, `caution`, `warning`, `danger`, `info` for
  maintenance, `track` for no data. Hover: the segment brightens (`filter: brightness(1.25)`)
  and shows a tooltip with date, uptime %, incident count, downtime.
  Thresholds that decide degraded versus down belong to the feature spec, not
  to the design.

### Surfaces

- **Card**: `surface`, `border-subtle`, `rounded.xl`, 20px padding. Title
  `heading-md`, optional description `body-sm` `text-secondary`, actions top
  right. Clickable card: hover `border-hover`, no lift.
- **Callout**: status `-tint` fill, `-edge` border, `rounded.lg`, 12px 16px
  padding, 16px status icon, `body-sm` text in `text-primary`.
- **Tooltip**: `surface-raised`, `border-strong`, `rounded.md`, `caption`
  weight 400, max width 280px, 400ms open delay, 0 close delay. In the app:
  `common/Tip.svelte` over any content, `common/InfoTip.svelte` for an (i)
  after a title that explains it.
- **Code block**: `canvas` (sunken inside cards), `border-subtle`,
  `rounded.lg`, `mono-md`. Ghost icon button "Copy" at top right; after copy
  the icon becomes a `success` check for 1.5s. Long lines scroll
  horizontally, never wrap commands.
- **Kbd**: `mono-sm` at 11px, 18px high, `surface-raised`, `border`,
  `rounded.xs`.

## Do's and don'ts

Do:

- Keep one white primary button per view; everything else is secondary,
  ghost or link.
- Pair every status color with a word or an icon.
- Use translucent borders for edges and surface steps for depth.
- Use tabular figures for numbers that change or align.
- Keep brand green rare enough that it stays noticeable.

Don't:

- Fill buttons with brand green or brand blue (the success button is a tint
  of the status green, not a brand fill).
- Use brand green for "up"; `success` is the status green.
- Put text on `brand-blue`, `chart-*` or status fills (badges use tints).
- Add soft drop shadows to cards, gradients to buttons, or blur behind
  dialogs.
- Round corners by more than 10px in the app.
- Introduce a color that is not a token here. A new hue needs the owner's
  approval; a new neutral is a white or black alpha step.

## Voice

Plain words, sentence case, numbers over adjectives ("Down for 4 min", not
"Experiencing issues"). No exclamation marks. Errors say what happened and
what to do next.

## Implementation (shadcn-svelte, Tailwind v4)

The SPA is Svelte 5 with shadcn-svelte. Dark only, so values go in `:root`
and `html` gets `color-scheme: dark`.

```css
:root {
  --radius: 8px;
  --background: #080908;
  --foreground: #f4f5f4;
  --card: #0e100e;
  --card-foreground: #f4f5f4;
  --popover: #151615;
  --popover-foreground: #f4f5f4;
  --primary: #f4f5f4;
  --primary-foreground: #080908;
  --secondary: #151615;
  --secondary-foreground: #f4f5f4;
  --muted: #151615;
  --muted-foreground: #858785;
  --accent: #ffffff0d;          /* shadcn "accent" is the neutral hover fill */
  --accent-foreground: #f4f5f4;
  --destructive: #ff5a5f;
  --border: #ffffff12;
  --input: #ffffff26;
  --ring: #0091ff;
  --chart-1: #0091ff;
  --chart-2: #29ea9e;
  --chart-3: #9e77dc;
  --chart-4: #d1649c;
  --chart-5: #9d9f9d;
  --sidebar: #080908;
  --sidebar-foreground: #9d9f9d;
  --sidebar-primary: #0091ff;
  --sidebar-primary-foreground: #ffffff;
  --sidebar-accent: #1d1f1d;
  --sidebar-accent-foreground: #f4f5f4;
  --sidebar-border: #1d1f1d;
  --sidebar-ring: #0091ff;
}

@theme inline {
  --font-sans: "Manrope", ui-sans-serif, system-ui, -apple-system, "Segoe UI", sans-serif;
  --font-mono: "JetBrains Mono", ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  --radius-xs: 2px;
  --radius-sm: 4px;
  --radius-md: 6px;
  --radius-lg: 8px;
  --radius-xl: 10px;
  --radius-2xl: 14px;
}

html { color-scheme: dark; background: #080908; }
body { font: 400 14px/22px var(--font-sans); color: #f4f5f4; -webkit-font-smoothing: antialiased; }
::selection { background: #29ea9e40; }
:focus-visible { outline: 2px solid #0091ff; outline-offset: 2px; }
```

These base rules go inside `@layer base`. Unlayered, they beat every
Tailwind utility, so the global blue outline would draw over an input's own
focus halo and over the error colors.

The remaining tokens (status, tints, edges, text levels, `track`) go into
`@theme` as `--color-<token>` so Tailwind classes exist for them
(`bg-danger-tint`, `text-text-muted`). The corner radius values are set explicitly because
shadcn's derived `--radius-xl` (radius + 4px) would give 12px.

shadcn variants against this system:

- Our secondary button is shadcn's `outline` variant; the stock `secondary`
  variant is not used.
- The stock `destructive` button (white text on red, 3.5:1) is restyled to
  the danger button above.
- A `success` button variant is added; shadcn has none.
- Button, input and select heights are 32px, not the stock 36px.

## Agent quick reference

- Page `#080908`, card `#0e100e`, popover `#151615`, selected `#1d1f1d`.
- Text `#f4f5f4` / `#bcbebc` / `#9d9f9d` / `#858785`.
- Borders white 7% / 10% / 15%; hover fill white 5%.
- Primary button: `#f4f5f4` fill, `#080908` text, 4px radius, 32px high.
- Up `#29ea9e`, down `#ff5a5f`, degraded `#f08a3c`, short downtime `#e3ba00`,
  maintenance `#3a93e6`, paused `#686968`.
- Interactive and focus `#0091ff`; brand signature `#29ea9e`.
- Manrope 14/22 body, 600 headings in the app; JetBrains Mono for code.
- Corner radius 4px on controls, 10px on cards; no card shadows.
