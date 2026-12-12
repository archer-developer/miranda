# Miranda ADR index

Numbered per the workspace STANDARDS.md convention (chronological by first
commit; numbers are never reused). Legacy slug-named docs were numbered on
2026-12-12; content preserved as written, statuses normalized.

| # | Title | Status |
|---|---|---|
| [001](001-delegate-auth-to-miranda-auth.md) | Delegate auth to miranda-auth behind four interfaces | implemented 2026-12-12; pending retention-cleanup sign-off |
| [002](002-encryption.md) | Data encryption (keyring) | implemented 2026-08-12; keyring moved to miranda-auth |
| [003](003-file-staging-refactor.md) | Рефакторинг передачи файлов во внешние MCP-сервисы | реализовано |
| [004](004-medical-card-session-injection.md) | Автоматическая подстановка sessionId в medical.ask | реализовано |
| [005](005-view-refactoring-plan.md) | Channel-adapter formatting + lit-html chat.js migration | implemented |
| [006](006-gemini-context-caching.md) | Кэширование контекста для Gemini (CachedContent) | предложено, не реализовано (код в miranda-llm) |
| [007](007-lazy-mcp-tool-loading.md) | Ленивая загрузка MCP-тулов (load_tool_group) | реализовано 2026-08-14, обновлено 2026-08-18 |
| [008](008-oauth2-layer.md) | Универсальный слой OAuth2-авторизации | реализовано |
| [009](009-system-prompt-caching.md) | Кэшируемый системный промпт: 3 блока + память | реализовано |
| [010](010-reminders-vs-scheduled-tasks.md) | Напоминания как отдельная сущность | реализовано 2026-09-12 |
| [011](011-native-notifications.md) | Нативный канал уведомлений (internal/notify) | реализовано 2026-09-28 |
| [012](012-backup-via-local-staging-and-archive.md) | Бэкап через локальный каталог и архив | реализовано 2026-10-09 |
| [013](013-claude-code-orchestrator.md) | Оркестратор claude_code (headless Claude Code) | прототип реализован 2026-11-08, выключен по умолчанию |
| [014](014-fatsecret-integration-research.md) | FatSecret как второй сервис учёта питания | отложено 2026-11-08 (исследование) |
| [015](015-auth-service.md) | Auth service (miranda-auth), Miranda-side map | implemented 2026-12-12 |

Executed cross-service plans live in `../plans/archive/`; the family-wide
rules are in the workspace `STANDARDS.md`.