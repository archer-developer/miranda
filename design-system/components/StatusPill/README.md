# StatusPill

Outlined header pills: the live-connection indicator and the language switch.

- Connection: 8px dot + `caption-strong` label in `color-text-muted`, 1px `color-border`, `color-surface` at 40%. Dot is `color-text-faint` and softly pulsing (2s) while connecting, `color-success-dot` once live. On narrow screens only the dot shows — keep the `title` attribute for the label.
- Language switch: segmented pill; active segment `color-surface-2` + `color-text`, others `color-text-faint`. Labels are the language codes the app ships (EN, RU, BE).

## Consumer provides
The connection state and its localized label; the list of locales with the active one marked.
