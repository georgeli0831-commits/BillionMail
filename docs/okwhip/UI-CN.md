# U0: original BillionMail Chinese console

This downstream baseline keeps the v4.9 Vue/Naive UI console, original sidebar,
routes, tables, settings and the Drag / AI / HTML authoring modes. No original
module is removed or replaced by another dashboard. Customer development, new
AI research, multilingual email variants and MCP takeover are later tasks.

## Behavior

- A console without a saved language starts in Chinese. An explicit existing
  language choice is preserved. Browser Accept-Language no longer writes a
  global database preference during a read.
- API-key single/batch send, and BM1-enabled `send_many`, retain the historical
  English fallback when no explicit language is saved/specified. Console/JWT
  requests default to Chinese. This preserves the existing external API bytes.
- Frontend startup remembers a supported local choice; failed/blocked browser
  storage falls back safely. All original five language choices remain. German
  and Turkish retain the original English frontend fallback.
- Complete the Chinese catalogue and localize remaining editor, AI settings,
  domain, mailbox, API, pagination, modal and relative-time presentation labels.
  Editor block types/names, authored HTML, serialized JSON and model/provider
  identifiers keep their original values. WangEditor and Monaco use their
  existing Chinese support; no dependency is added.
- Keep the original 200px sidebar (64px collapsed), 48px header and navigation.
  A header source-code link exposes this downstream fork for network users.
- Give the shared modal close control an explicit 28px hit area and inline SVG,
  so it remains visible and clickable when an icon-font utility has no size.
- Rebuild the checked-in production assets in `core/public/dist`; the original
  image therefore includes the translated console rather than old assets.

## Visual evidence

The screenshots below are the actual original frontend running against the
strict local synthetic fixture described in [UI-CN-PREVIEW.md](UI-CN-PREVIEW.md).
They demonstrate presentation and navigation, not successful mail/AI/save calls.
The before screenshots use the same fixture with unmodified `c74a0216` source.

| View | Before | Chinese baseline |
| --- | --- | --- |
| Overview | [1280](../qa/ui-cn/before/overview-1280.jpg) | [1280](../qa/ui-cn/overview-1280.jpg) |
| AI settings | [1280](../qa/ui-cn/before/ai-settings-1280.jpg) | [1280](../qa/ui-cn/ai-settings-1280.jpg) |
| AI provider dialog | [1280](../qa/ui-cn/before/ai-provider-dialog-1280.jpg) | [1280](../qa/ui-cn/ai-provider-dialog-1280.jpg) |
| Templates | [1280](../qa/ui-cn/before/templates-1280.jpg) | [1280](../qa/ui-cn/templates-1280.jpg) |
| Block editor | [1280](../qa/ui-cn/before/block-editor-1280.jpg) | [1280](../qa/ui-cn/block-editor-1280.jpg) |

All ten original navigation pages have desktop and real 375px captures in
[the QA directory](../qa/ui-cn). See [UI-CN-VALIDATION.md](UI-CN-VALIDATION.md)
for checks and limits.

## Known limits

The original application has a minimum width of 1100px. At a real 375px viewport
it still scrolls horizontally; this is **not a responsive acceptance pass**.
Claude agreed to track small-screen improvements separately as U0.1, preserving
the original layout and showing before/after evidence.

The original TypeScript and full-repository lint scripts have baseline failures;
this change does not claim to resolve them. Some native library close buttons
retain the library's English accessible label, while the visible controls and
the shared application modal close label are translated. Existing email body
text (including unsubscribe/footer copy) is user content and is not silently
translated by a UI-language change.
