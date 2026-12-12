Miranda is a personal assistant for a home and a family — smart-home control, diary and reminders, nutrition, open-ended chat. Its web dashboard is a calm, neutral workspace with **one** indigo accent; the neon-on-night moon mark is the brand's face and stays in the logo, never in the UI chrome. Build anything for Miranda from the tokens below, in both themes.

## Content fundamentals

- **Miranda is "she", the user is "you".** "Miranda fills this in automatically as she learns about you. Edit or delete anything that's wrong." Never "we", never "the AI".
- **Sentence case everywhere** — titles, buttons, nav: "My memory", "Start a conversation", "Sign in to Miranda".
- **Short and literal.** Buttons are one verb ("Save", "Retry", "Install"). Empty states are a title plus one sentence: "Conversations with Miranda will show up here."
- **Errors say what failed, then the cause**: "Request failed: …", "Couldn't upload avatar", "Biometric sign-in failed. Try your password instead."
- **Ellipsis for in-progress and placeholders** — the real character `…`: "Message Miranda…", "Saving…", "Loading…".
- **Keyboard hints use a middle dot**: "Enter to send · Shift+Enter for a new line".
- **No emoji** in UI copy. Every string ships in English, Russian and Belarusian — leave room for ~30% longer labels.

## Color

- Write UI colour only through the semantic `color-*` tokens (`color-bg`, `color-surface`, `color-text`, …). The ramp tokens (`color-slate-*`, `color-indigo-*`, `color-red-*`, `color-amber-*`, `color-emerald-*`) exist only to feed them; never reference a ramp step in markup.
- **Grounds:** page on `color-bg`; cards, bubbles, inputs and toasts on `color-surface`, usually translucent (40–95%) over the page; hover fills and placeholders on `color-surface-2`. In light, `color-bg` is slate-50 so white `color-surface` reads raised.
- **Text tiers:** `color-text` for primary copy, `color-text-muted` for secondary, `color-text-faint` for hints, timestamps and placeholders. All three clear 4.5:1 on `color-bg` and `color-surface` in both themes.
- **One accent.** `color-accent` (indigo-500, identical in both themes) fills primary buttons, the user's chat bubble, the send button and progress bars, with `color-on-accent` text. Hover `color-accent-hover`, pressed `color-accent-active`. When accent is text or a line on the page (links, focus ring, focus border, the "Miranda" role label), use `color-accent-emphasis` — indigo-600 in light, indigo-400 in dark.
- **Status** families stay small and always come with a word or icon: danger (`color-danger-bg/-border/-text/-icon`) for error bubbles, error toasts and the unread dot; warning (`color-warning-*`, fill only at 10%) for the "open" badge; success (`color-success-text/-dot`) for "Connected", "Live" and success toasts.
- **Brand neon** (`brand-cyan` → `brand-violet` → `brand-magenta` on `brand-night`/`brand-void`) belongs to the logo, app icons and marketing surfaces. Do not use it for buttons, links, states or backgrounds in the dashboard, and never as a gradient behind UI text.
- Text selection: accent at 25% over `color-surface` in light, 45% over black with white text in dark (a `color-mix()` the token file cannot hold).

## Typography

- One family: the **system UI stack** (`font-sans`) — San Francisco, Segoe UI or Roboto depending on platform. No webfonts: the dashboard runs on a home LAN and must render with no internet route. `font-mono` is the platform monospace, for the memory editor and logs.
- Styles: `page-title` (24/32, 600, −0.025em) once per screen; `section-title` (20/28) inside screens; `wordmark` for the header name; `body` (14/20) for UI; `body-relaxed` (14, 1.625) for chat and transcripts; `label` (14, 500) for buttons, nav and card titles; `caption` / `caption-strong` (12/16) for hints, badges and meta; `mono` for code-like text.
- Hierarchy comes from weight (400 → 500 → 600) and the three text colours, not from many sizes. Nothing in the app is larger than 24px.

## Spacing, layout and shape

- 4px base (`space-1`); use the listed steps — `space-2.5` (10px) and `space-0.5`/`space-1.5` are real, frequent values.
- Page gutter `space-4` on phones, `space-6` from 640px. Reading columns (chat, memory, history) are capped at 48rem and centred; the header content at 80rem.
- Radii by role: `radius-lg` buttons and nav rows, `radius-xl` inputs, cards and toasts, `radius-2xl` chat bubbles (tail corner `radius-md`), `radius-full` for pills, badges, avatars and dots.
- **Borders, not shadows.** Separate surfaces with a 1px `color-border` hairline. Only floating layers get a shadow: `shadow-toast` for toasts, `shadow-drawer` for the mobile drawer. Frosted bars (header, composer) are `color-bg` at 80% with backdrop blur.
- Every interactive target is at least `size-control` (44px). Phones are portrait-only: a rotate prompt covers landscape below 600px tall.
- No nested cards.

## Motion

- Durations: 120–180ms for hover/press feedback (150ms colour transitions), 180–250ms for open/close, 250–350ms for larger entrances.
- Named animations: `fade-in` 160ms ease-out; `scale-in` 150ms from 0.96; `slide-up` / `slide-down` 220ms over 6px; `shimmer` 1.8s for skeletons; `pulse-soft` 2s for the connecting dot. Easing for entrances: `cubic-bezier(0.16, 1, 0.3, 1)`.
- Animate opacity and transform only — never width, height or layout.
- Respect `prefers-reduced-motion`: every animation and transition collapses to ~0ms (states still change, nothing moves).

## States and accessibility

- Focus: a solid 2px `color-accent-emphasis` outline, offset 2px, on `:focus-visible` only. Inputs instead switch their border to `color-accent-emphasis`.
- Hover: ghost controls gain `color-surface-2` and step their text up one tier (`color-text-muted` → `color-text`). Accent fills go to `color-accent-hover`.
- Disabled: 60% opacity and a not-allowed cursor; busy buttons show a 16px spinner plus "…ing" label.
- Loading: shaped `Skeleton`s with the shimmer sweep, never a blinking pulse or a lone spinner on an empty page.
- Live regions: the chat thread and toasts are `aria-live="polite"`. Icon-only buttons always carry an `aria-label`. A skip link ("Skip to content") appears on first Tab.
- Known gap kept from source: `color-border-strong` input borders are below 3:1 on the light canvas; hover and focus states carry the affordance.

## Iconography

- Line icons on a 24×24 grid, 2px stroke, round caps and joins, no fill — Lucide-style, embedded as inline `<svg>` with `stroke="currentColor"`, sized by the caller (16px inline, 20px in toasts, composer and header buttons). See the **Icons** asset group for the full set (25 icons); add icons only when a screen actually uses them.
- Icons inherit the colour of their text tier; never colour an icon with a brand neon.
- The app icon (round moon with chevrons) is used at 32px in the header with a 2px `color-border-strong` ring; the neon `logo.svg` wordmark is for splash and marketing use only.

## Theming

Light is the default; dark applies with `data-theme="dark"` here (the app puts a `.dark` class on `<html>`, set before first paint from localStorage, falling back to `prefers-color-scheme`). Dark moves the whole neutral ramp one step lighter than near-black (canvas slate-900, surface slate-800) and raises the text tiers a notch so `color-text-faint` stays above 4.5:1. The accent and status hues keep their family in both themes.

## Components

`components/bundle.css` is a plain-CSS rendition (`mi-*` classes) of the Tailwind utility strings the app builds its markup from: Button, IconButton, TextField, ChatBubble, Badge, StatusPill, NavLink, Header, HistoryCard, Toast, Skeleton, EmptyState. In the real codebase keep writing Tailwind utilities against the same `--color-*` variables (`bg-(--color-surface)/70`) — the class names here are for prototypes, canvases and other consumers without Tailwind.
