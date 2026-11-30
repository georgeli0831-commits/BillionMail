# SMTP credential map permissions

Local follow-up to merged PRs20–22. No credentials from a real provider, host changes, mail daemon or SMTP session.

## Reproduced defect

Actual pinned Postfix3.7.11: fresh `sasl_passwd.db` and `sasl_passwd_primary.db` inherit0600, but an existing0644 index remains0644 after postmap even with source0600 and umask077. The original eight-case receipt retains four FAIL results. A private source file or process umask is not proof that a preexisting index is private.

## Fix and checks

Both source files and their indexes are checked/secured before decryption or credential replacement. NOFOLLOW/CLOEXEC/NONBLOCK, regular-file/fstat/path-identity checks and descriptor chmod0600 reject symlinks and special files. Atomic source replacements and all primary placeholder/comment writers use the same private writer. Both postmap paths verify source/index existence and private modes afterward; any precondition, native command or postcondition error prevents reload. Command result bodies are not logged.

[Before/after native receipt](validation/smtp-map-permissions-20261130.json): both filenames under umasks022/077, fresh and deliberately old0644 indexes. After the fix all eight cases end source/db0600; four symlink cases refuse and preserve target hashes/modes. Actual source helpers are hash-checked and compiled into the disconnected fixture with only package declarations adapted. Native postmap runs, while reload is only a successful-completion callback. All owned containers/files are removed. Pure filesystem/mock tests independently cover unsafe files and command/postcondition failures preventing reload; race and vet pass.

The configuration directory is maintained by trusted root services. Target mounts/ownership and actual reload still require deployment acceptance. The two missing-AUTH transport failures remain a separate real-mail gate; this patch does not enable delivery or change SMTP routing, TLS, console isolation or the UI. Backup restoration compatibility and host bridge isolation are separately recorded in the deployment runbook.


Final full-source [Go regression receipt](validation/smtp-map-go-20261130.json): build/vet pass;754 test pass events/44 tested packages,17 special capture/UI fixtures explicitly skipped. No frontend source or packaged asset is changed by this follow-up; its184 frontend checks remain the unchanged baseline, and the new image is verified separately.


## Final image and console

[Fixed-source image receipt](validation/smtp-map-image-20261130.json): commit9d78c426, core tree396f7d8e53d8ce43b8b71efaa5aa69b33b05a0a3, linux/amd64 image `billionmail-core@sha256:a7fbab40d5f2d0c7a83133314f7a6f221012eb01342e8cf95e709d1b14b7dd23`, matching ELF SHA256 `cd3111516b0790a285bc53680bbccbed692f660d88df48d5293b28a1dadfdede`. The original Dockerfile and all280 assets/98 style checks are unchanged;35 runtime imports, synthetic fail2ban config and image indicator scan pass.

[Actual new-image console receipt](validation/smtp-map-console-20261130.json): the unchanged published driver verifies fresh PG/Redis, four healthy services, real verified/pinned HTTPS login, original static assets, nine unavailable routes without egress-attempt increments, startup refusals and guard-stop isolation. Ten ownership mocks pass, and all owned resources/private env are removed. Image build/packaging and actual console acceptance are separate receipts. Images remain local; no production deployment or mail service is started.
