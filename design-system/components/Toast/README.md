# Toast

Transient confirmation or error, stacked bottom-centre on phones and bottom-right from `sm` up; auto-dismisses.

## Anatomy
`radius-xl`, 1px `color-border`, `color-surface` at 95% with backdrop blur, `shadow-toast`, padding `space-4`, gap `space-3`, max width 24rem. Enters with `slide-up` (220ms, cubic-bezier(0.16, 1, 0.3, 1)).

## Variants
success — `check` in `color-success-text`; error — `alert-circle` in `color-danger-icon`; info — `check` in `color-text-muted`. The message is always `color-text`; only the icon is tinted.

## Consumer provides
A short message (set via `textContent` — error text can contain exception strings) and the variant. The region is `aria-live="polite"`, `role="status"`.
