# NavLink

Primary navigation links — pills in the desktop header, full-width rows in the mobile drawer.

- Desktop: `radius-full`, 14px horizontal padding, min height `size-control`, gap `space-2` between icon and label.
- Mobile drawer: `radius-lg`, padding `space-2.5` × `space-3`, gap `space-3`.
- Rest `color-text-muted`; hover and current page (`aria-current="page"`) `color-surface-2` fill + `color-text`.

## Consumer provides
The route (hash links: `#/chat`, `#/history`, `#/memory`, `#/logs`, `#/profile`), a 16px icon of the same name from the Icons set, and the localized label. The router sets `aria-current`.
