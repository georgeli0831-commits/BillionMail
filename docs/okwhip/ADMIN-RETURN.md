# Original-console return navigation

The owner requested one N2O “邮件开发” entry opening the complete original
Chinese BillionMail console in a new tab, with “返回后台” at its top-left.
This change is based on merged main `1c6f82ab`; separate draft UM acceptance
is not a prerequisite and is not claimed complete.

The original sidebar has one 44px return row above its unchanged logo. Original
menu routes, widths, collapse controls, header, page content and HTML / Drag / AI
authoring remain. Collapsed mode retains the arrow, accessible name and tooltip.
The existing zh/en dictionaries supply the label, with original English fallback.
This is navigation integration, not a new business module.

## Deployment configuration

`BILLIONMAIL_ADMIN_RETURN_URL` is a non-secret build setting. Only a full HTTPS
URL with fixed `/admin/overview` path and no credentials/query/fragment is
accepted. No target is read from query, referrer, opener or browser storage.
Missing/invalid configuration hides the integration link.

Checked-in production assets use the N2O origin already approved in that
project's existing build documentation:

```sh
BILLIONMAIL_ADMIN_RETURN_URL=https://okwhipwholesale.com/admin/overview pnpm build
node build-for-git.js
```

Other deployments must explicitly rebuild with their own HTTPS admin target.
The independent fixture build permits only `http://127.0.0.1:4350/admin/overview`.
Normal builds cannot enable that HTTP exception. No credentials are forwarded;
both applications retain their original independent authentication.

N2O production separately requires `BILLIONMAIL_CONSOLE_URL` pointing at an
actually deployed console. This UI change does not deploy either application.

## Verification

- Node24: 16 frontend tests and 15 Python preview tests passed. Changed Vue/TS/
  build configs passed ESLint. Independent Stage 1/2 review passed.
- Normal build/copy and independent fixture build passed. All 248 files match
  the same normal build by path/SHA256. Production has the approved HTTPS link
  and no local fixture target. [Receipt](../qa/admin-return/billionmail-build-summary.json).
- Existing `tsc --noEmit` still exits 2 with the same seven TSX diagnostics,
  byte-identical to baseline. Original 1100px minimum width is retained;
  this is not a responsive-console pass.
- Actual browser click: N2O single entry opens a new tab with the complete
  original console; its top-left link returns to the real N2O overview.
  Overview, templates, marketing and collapsed return link were checked.
  [Round-trip record](../qa/admin-return/browser-measurements.json). Its three
  N2O viewport results do not imply that BillionMail fits narrow screens.

[Original console](../qa/admin-return/billionmail-final-1280.jpg) ·
[Template modes](../qa/admin-return/billionmail-templates-1280.jpg) ·
[Collapsed sidebar](../qa/admin-return/billionmail-collapsed.jpg).

No real mail, external AI, imports, WhatsApp number or MCP token issuance occurred.
