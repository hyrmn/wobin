# Design

Visual direction borrowed from [fider.io](https://fider.io) — friendly, rounded, warm, with one bold yellow primary action. Tokens below were extracted from Fider's production CSS (Nov 2026).

## Fider-extracted tokens

| Token | Value | Use |
|---|---|---|
| `--color-ink` | `#2b2b2b` | body text |
| `--color-surface` | `#f9f5f2` | page background (cream) |
| `--color-surface-dark` | `#f1ebe4` | darker cream |
| `--color-primary` | `#f7cb45` | primary CTA background (yellow) |
| `--color-primary-ink` | `#282825` | text on primary buttons (near-black) |
| `--color-grey` | `#585f69` | secondary text |
| `--color-error` / `--color-error-soft` | `#b42318` / `#fef3f2` | errors |
| `--color-focus` | `#4d65ff` | focus outlines |
| `--color-pastel-pink` | `#ffbfe2` | accent (empty states, hero) |
| `--color-pastel-yellow` | `#f9e48f` | accent |
| `--color-pastel-blue` | `#95d6ed` | accent |

Primary button (Fider's exact recipe): yellow background, **1px black border**, dark text, `border-radius: 8px`, `padding: 12px 24px`, font-weight 500. Secondary buttons: transparent background, black border. Fider's brand font is the licensed "Unigeo 32" — we substitute **Poppins** (headings/buttons) and **Plus Jakarta Sans** (body), self-hosted woff2 (OFL license).

## Status palette

| Status | Color | Notes |
|---|---|---|
| Home | blue `#2563eb` | white text |
| Office | green `#16a34a` | white text |
| Vacation | fuchsia `#c026d3` | white text |
| Sick | yellow `#f7cb45` | dark text (contrast) |
| Weekend (unset) | grey `#e5e0da` | dark text |

Color never carries meaning alone: every day cell shows a text label (`HOME`, `OFFICE`, …) and an `aria-label` with the date; statuses meet AA contrast.

## Layout principles

- **Mobile-first.** Day cells are ≥ 44px tap targets. On mobile the four state buttons live in a sticky bottom bar; on desktop they sit in a top bar under the header.
- Monday-first calendar (German convention); weekend columns render grey.
- Typography: `font-display` (Poppins) for headings/buttons, `font-sans` (Plus Jakarta Sans) for body.
- Surfaces: cream page background, white cards with black 1px borders, 8px radii. Pastels only as accents.

## Template contract (Go ↔ HTML ↔ tests)

Each page template defines `content`; `base.html` provides the `layout` shell. Every render receives `page{Request, Data}`. HTMX POSTs return partials, not full pages.

| Template | Data (`Data`) | Partials defined |
|---|---|---|
| `login.html` | — (later: `Error string`) | — |
| `register.html` | — (later: `Error string`) | — |
| `calendar.html` | `MonthView{Label, Prev, Next, Current string; Weeks [][]DayCell; Counts map[string]int}` | `calendar-grid` (grid only, no header) |
| `bulk.html` | `{Today string}` | — (result container `#bulk-result` is client-side) |
| `settings.html` | `{Tokens []TokenView}` (Wave 2) | `token-list`, `token-reveal` |
| `report.html` | `{Year int; Months []MonthRow}` (Wave 2) | — |

- `DayCell{Date, Status, ShortStatus, AriaLabel string; DayNum int; Weekend, Today, Outside bool}` — `Date` is `""` for padding cells; `ShortStatus` is the compact cell label (HOME/OFF/VAC/SICK); `AriaLabel` is human-readable ("Sunday 30 November, Home").
- **Test contract:** every real day cell must render `data-date="YYYY-MM-DD"` and `data-status="home|office|vacation|sick|"` (empty when unset). Integration tests and the e2e suite assert on these attributes, never on colors.
- All HTMX requests inherit `hx-headers` with `X-CSRF-Token` from `base.html`; regular form POSTs include the hidden `gorilla.csrf.Token` field.

## Verification

- Frontend work is verified with agent-browser screenshots at 390px and 1280px widths (mobile-first + desktop), including focus states, the sticky state bar, and dialogs.
- Fider.io itself is the visual reference; capture it with agent-browser when in doubt about spacing/rounding/button feel.
