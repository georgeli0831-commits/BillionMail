# U1 console UI

The original Chinese BillionMail sidebar, layout, language switcher and modules
are preserved. `客户开发 → 禁止联系名单` is appended to the same console. It appears
only when the existing authenticated `GET /api/settings/get_version` returns
`data.okwhip_u1_enabled === true`. Missing, false or invalid values keep it hidden;
an unavailable read hides the menu and gives an honest disabled state on a
direct visit to `/outreach/suppressions`. This flag conveys no user role or
permission. The Go API authorises each operation. An unsuccessful list read
also disables the add control.

The list uses the Go API only, with `q`, `limit=50`, and `offset`. It supports
search, empty/error/loading states and pagination. Adding accepts an email or
domain and a reason; the source is `admin_ui`. Existing entries keep their
original source and timestamp. Removal requires a separate modal and explicit
checkbox confirmation before posting `confirm: true`. Each write intent gets a
UUID; unchanged retries after a transport error reuse that key. Editing the
payload starts a new intent. Closing the modal ends that intent.

There is no D1 import control or MCP removal control. The help explains the Go
send-path coverage, the unsubscribe-confirmation/operator-alert exemptions,
direct Roundcube/external-SMTP exclusions, dispatch rechecking and the inability
to recall mail already handed to SMTP.

Task rows and details show `suppressed_count` independently from success and
failure only when a valid count is supplied (including explicit zero). The
original task columns remain unchanged if the field is absent. The task
analytics read `/api/batch_mail/task/send_count` for the selected date range;
missing/error counts remain unavailable rather than becoming zero. This read
is skipped entirely while U1 is disabled.

Chinese and English copy are supplied. The existing Japanese/German/Turkish
choices use the original English fallback for the new keys; no language is
removed. No package or lockfile changes are needed.

## Synthetic preview only

From `core/frontend`, build with the existing isolated preview configuration:

```sh
pnpm exec rsbuild build --config qa/local-preview/rsbuild.config.ts
python3 qa/local-preview/server.py --u1
```

The existing synthetic login is `preview` / `synthetic-preview`. Omit `--u1` for
the original off state. U1 fixtures allow only exact list/add/check/remove
routes, require the synthetic session token, and accept writes only for
`example.invalid` and its subdomains. Changes exist only in process memory.
Import, sending and every other existing mutation remain denied; no request
is forwarded. A synthetic all-suppressed task shows zero sent/success/failure
and two suppressions with completed progress. These fixtures demonstrate the
UI and do not verify production permissions, dispatch, PostgreSQL or MCP.

```sh
node --test qa/language-preference.test.mjs qa/suppression-state.test.mjs
python3 -m unittest discover -s qa/local-preview -p 'test*.py' -q
pnpm run build
```

Use Node 24 or newer for the direct TypeScript node tests. Actual browser and
real PostgreSQL/HTTP verification belong to the integrating reviewer.
