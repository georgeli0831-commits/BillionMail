# Prelaunch safety implementation plan

2026-11-30. Base: reviewed fork `okwhip/main` at `fc4eaca8743c669e7ceaa57284fbcf33ec482e1a`. This is local development, not a deployment record. Product requirements remain in `Product-Spec.md`; B1/B2 acceptance is defined by `DEPLOYMENT-RUNBOOK.md`. Existing original Chinese layouts, editors, navigation, OK Whip branding and first-position WhatsApp remain the product baseline.

## Boundaries

- Do not connect to or change the CloudCone host. Its SSH-only stage is accepted; firewall, updates and reboot await verified console rescue.
- No real credentials, provider calls, customer addresses, external SMTP endpoints or mail delivery. Use isolated synthetic fixtures and explicit local image tags only.
- Preserve original worktree changes and upstream full-stack composition. Console isolation is a separate startup mode, not deletion of product modules.
- Code, local checks, fixed source/image receipts and Claude review are distinct from merge, production enforcement and rollout.

## Tasks and ownership

- [ ] B1: mandatory verified TLS for external relay connection tests and generated Postfix transports; explicit relay hostname/SNI, server-controlled trust, configured auth/HELO consistency, no bypass/downgrade.
  - Own SMTP sender TLS helpers, relay helper/config generation/API, narrowly required original form payload/hydration and focused certificate/config tests.
  - Do not change the internal Postfix submission semantics or unrelated legacy tables. Address transport collisions/input injection where required for safe per-host TLS.
- [x] B2 application boundary: typed, default-denied outbound policy before credential retrieval, connected fast paths, envelope/retry, API acceptance, dispatch and SMTP probing; no new queued sends, and pending work remains pending.
  - Own policy, timers, controller/dispatcher entry points and console initialization. Integrate central sender hooks after B1 ownership releases that file.
- [x] B2 local console isolation: separate console launcher/profile without mail daemons, published SMTP, Docker socket or core NET_ADMIN/NET_RAW; enforce a tested kernel boundary allowing only exact DB/Redis and console response paths, including IPv6 and host-gateway denial.
  - `internal: true` alone is not a zero-send proof. Guard prerequisites must exist before the application starts. Keep original full mail-stack files available; future delivery mode needs independent approval/testing.
  - Future external AI/search HTTPS requires a separately constrained broker/process; unrestricted core TCP443 does not satisfy SMTP isolation.
- [x] Core image packaging: pin a normally supported Alpine base, record package versions, explicitly remove only upstream fail2ban test files and verify retained runtime modules/config. Do not remove fail2ban runtime packages to hide a scanner finding.
- [x] Integration: fresh build/vet/unit and lease-serialized PG regressions, original frontend checks/build for touched UI, isolated SMTP identity/zero-connect counters and actual amd64 image/asset evidence.
- [ ] Independent code review and Claude fixed-commit review; publish separate logical PRs only with appropriate authorization and final-source evidence.

## Required evidence

B1: trusted matching certificate succeeds; unknown CA, expired, wrong hostname, absent/rejected STARTTLS and wrong auth fail. AUTH occurs only after successful identity verification. NONE skips authentication explicitly; LOGIN/PLAIN/CRAM-MD5 do not silently substitute one another. Test connection never issues MAIL/RCPT/DATA. Verify actual generated Postfix behavior in an isolated fixture, not config strings alone.

B2: direct send, existing connected sender, reconnect, template test, API single/batch, campaign resume, original operational paths and automatic relay probe are blocked before connection/credentials use. No successful/suppressed/failed-mail bookkeeping may replace a pending blocked task. Synthetic receiver connection/AUTH/message counters remain zero. Network fixtures cover IPv4/IPv6 arbitrary TCP ports including443, and the host gateway. Existing queued mail cannot run in the console profile; a separate full-stack fixture is required before claiming protection of running Postfix queues/transports, Roundcube or local injection.

Packaging: fixed source/tree, exact Dockerfile delta, base/output digests and architecture, matching ELF binary, packaged asset manifest, runtime/module/config checks. Local artifact and inherited findings are reported accurately; partial checks are not production approval.

## Completion rules

Each task gets a logical commit with tests and independent review. New helper files stay focused; do not refactor unrelated existing large files merely to meet a line-count guideline. Default and preview UI remain intact. Document unperformed production checks explicitly. No server rollout from this phase.


## Local review checkpoint (2026-11-30)

B1 source is implemented, but actual Postfix has12/14 passing cases: both missing-AUTH cases remain FAIL and real delivery remains blocked. The application/kernel boundaries, original frontend184 tests and98 style selectors passed. The combined-source Go suite passed738 tests/44 packages with17 explicitly listed special fixture skips; this is not an assertion that all browser/provider fixtures ran. Local startup exposed shared-namespace host mapping, self-signed IP dependency, false readiness and original relay-index initialization issues; preserve failures and use the final-source acceptance receipt after fixes. PR20 remains draft for the authentication gate; PR21 is packaging-only. No host changes or production rollout are performed here.

Final local evidence: fixed runtime sourcef4d848b9, exact amd64 imagea559eb3a, full Go738/44 plus184 frontend and98styles pass. Actual isolated console, realHTTPS login,9 disabled routes, fresh-index/backup migration and guard-stop nofallback pass. Independent scoped Stage1/2 review closed all concrete findings. B1 real-auth gate remains open; Claude review/merge of B2 and production gates remain separate.
