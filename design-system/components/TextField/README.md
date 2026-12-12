# TextField

Auto-growing textarea — the chat composer, and its mono variant for the Memory editor.

## Anatomy
`mi-field`: radius `radius-xl`, 1px `color-border-strong` border, `color-surface` at 60% fill, padding `space-2.5` × `space-4`, `body` type, placeholder in `color-text-faint`. Hover lifts the border to `color-text-faint`; focus switches it to `color-accent-emphasis` (no extra ring — the border is the focus indicator).

`mi-field--mono` (Memory): `mono` type, 40% fill, 14px vertical padding, min height 16rem.

## Consumer provides
A `<label>` (visually hidden is fine — the source uses `sr-only`), placeholder text ending in an ellipsis ("Message Miranda…"), and for the composer the attach/send `IconButton`s in a `mi-composer` row with gap `space-2`, plus the `caption` keyboard hint underneath (hidden on phones).

## Note
At rest, `color-border-strong` on the light canvas is below 3:1 — kept as in source; the hover and focus states carry the affordance.
