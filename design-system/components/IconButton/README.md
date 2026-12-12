# IconButton

Square 44px icon-only buttons used in the header and the chat composer.

## Variants
- Ghost (`mi-iconbtn`): header bell, theme toggle, burger. `color-text-muted` at rest; `color-surface-2` fill + `color-text` on hover; radius `radius-lg`.
- With unread dot (`mi-iconbtn__dot`): 8px `color-danger-icon` dot at top-right.
- Outline (`--outline`): composer attach button; `color-border-strong` border on `color-surface`/60, radius `radius-xl`.
- Accent (`--accent`): composer send; `color-accent` fill, `color-on-accent` icon.

## Consumer provides
An `aria-label` (required — there is no visible text) and one 20px icon from the Icons set.

## Rules
- Hit target is always `size-control` (44px), even when the icon is 16–20px.
- The theme toggle shows the CURRENT theme's icon (moon in light, sun in dark), not the destination.
