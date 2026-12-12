# Header

The sticky app header: brand, primary nav, and the status/utility cluster.

## Anatomy
- Bar: 1px bottom `color-border`, `color-bg` at 80% (60% where backdrop-filter is supported) with backdrop blur, `z-header`. Content max width 80rem, padding `space-3` × `space-4` (`space-6` from `sm`), top padding honours `env(safe-area-inset-top)`.
- Brand: the round app icon (`size-brand-icon`, 2px `color-border-strong` ring) + "Miranda" in `wordmark`. The neon wordmark from `logo.svg` is NOT used in the app chrome.
- Right cluster: `StatusPill`, language switch (lg+), notification `IconButton`, theme toggle, profile link with 28px avatar; below `sm` the nav collapses into a burger-triggered drawer (`shadow-drawer`, opacity/transform only).

## Consumer provides
Nav items, connection state, user display name and avatar URL.
