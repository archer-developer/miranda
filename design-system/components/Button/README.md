# Button

Text buttons: the filled accent primary, the destructive outline (Log out) and the underlined inline link-button (Retry in an error bubble).

## Use
- `mi-btn mi-btn--primary` for the one main action on a screen (Save on Memory, Install in the PWA banner). Fill `color-accent`, hover `color-accent-hover`, pressed `color-accent-active`, text `color-on-accent`. Radius `radius-lg`, padding `space-2` × `space-4`, `label` type.
- While busy: set `disabled` (opacity .6, not-allowed cursor) and swap the label for a `mi-spinner` + "Saving…".
- `mi-btn--danger-outline` only for sign-out style actions: neutral at rest (`color-border`, `color-text-muted`), turns to `color-danger-*` on hover — red is earned on intent, not shown by default.
- `mi-btn--link` for low-weight inline actions inside a message (Retry).

## Consumer provides
A `<button type="button">` with a short verb label (Save, Retry, Install). Optional leading 16px icon.

## Don't
- Don't put two primary buttons side by side.
- Don't add a secondary filled colour — the system has one accent.
