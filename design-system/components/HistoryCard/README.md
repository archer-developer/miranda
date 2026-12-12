# HistoryCard

Expandable conversation card in the History screen.

## Anatomy
- Container: `radius-xl`, 1px `color-border`, `color-surface` at 40%.
- Head (a full-width button, `aria-expanded`): date in `label` + `color-text`, optional `Badge`, source in `caption` `color-text-faint`, one-line truncated summary in `color-text-faint`, and a `chevron-right` that rotates 90° when open (200ms).
- Body: top border `color-border` at 70%; transcript lines with a `caption-strong` role label (`color-text-muted` for the user, `color-accent-emphasis` for Miranda) and `body-relaxed` text in `color-text-muted`.
- Padding `space-4` × `space-4` (`space-5` horizontally from `sm`). List gap `space-3`.

## Consumer provides
Start time, source label, summary text and — lazily on expand — the transcript lines. Show a `Skeleton` card while the list loads.
