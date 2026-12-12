# ChatBubble

Message bubbles of the chat thread: user, assistant, typing indicator and error.

## Rules
- User: right-aligned, `color-accent` fill, `color-on-accent` text, `radius-2xl` with the bottom-right corner cut to `radius-md` (the "tail").
- Assistant: left-aligned, 1px `color-border` on `color-surface` at 70%, `color-text`; tail at bottom-left.
- Typing: an assistant bubble holding three 6px `color-text-faint` dots bouncing with staggered delays (−0.3s, −0.15s, 0); an elapsed-time `caption` may follow.
- Error: assistant-side, `color-danger-bg` / `color-danger-border` / `color-danger-text`, leading `alert-circle`, inline Retry link-button.
- Text: `body-relaxed`, `white-space: pre-wrap`; max width 85% on phones, 75% from `sm` up. Thread gap `space-4`, column max width 48rem (max-w-3xl).

## Consumer provides
The message text (plain text, set with `textContent` — never HTML), the role, and for errors a retry handler.

## Don't
Don't add avatars or names to bubbles — side and colour carry the role.
