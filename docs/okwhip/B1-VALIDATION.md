# B1 candidate: verified relay TLS

Local source review and synthetic acceptance, not deployment or permission to add real credentials.

The original Chinese SMTP form/edit path keeps selected AUTH and HELO for testing and saving. External Go relay tests and generated Postfix services require trusted certificate chains, configured peer identity/SNI and TLS >=1.2. No skip-verification or plaintext downgrade. Transport names include record IDs; credentials/config inputs reject control characters and new SASL maps use private replacement files.

Go TLS/certificate/authentication cases and three actual Vue form tests pass. Production assets were rebuilt; 280 files and 98 style selectors were checked. The legacy alert connection-test wrapper preserves PLAIN/NONE, matching its actual sender; the relay options path preserves the explicit selected mechanism.

[Actual Postfix receipt](validation/b1-postfix-20261130.json): image 1.6, Postfix3.7.11 amd64, generated production service parameters, 14 cases. Twelve pass. **Two remain FAIL**: LOGIN/587 and PLAIN/465 continue anonymously to MAIL when the verified server omits AUTH. MAIL is always rejected 451 by the synthetic sink; all RCPT/DATA and AUTH-before-TLS counters are zero. The Go connection helper refuses missing AUTH, so full authentication semantics are not equivalent yet. Do not describe B1 as complete or enable real mail.

Matching certificates, unknown CA, expired/wrong-name certificates, absent/rejected STARTTLS, wrong password, unsupported mechanism, verified465 and explicitNONE are recorded separately. [Fixture instructions](../../core/qa/b1-postfix/README.md) intentionally retain an overall failing exit code. No provider endpoints, real credentials or delivered mail were used.

No reliable native mandatory-AUTH control was identified in the reviewed Postfix parameters; that is not a proof that no implementation exists. A separately reviewed resolution/provider admission policy and controlled negative test are still required before delivery. B2 console isolation and final image validation are separate changes.


## Native SASL evidence

[Bounded defaults/source receipt](validation/b1-native-sasl-20261130.json) records the exact cached binary's 11 `smtp_sasl_` defaults, obtained without network access or starting its vendor entrypoint. The [official-mirror 3.7.11 archive](https://postfix.cs.utah.edu/source/official/postfix-3.7.11.tar.gz) SHA256/size matches the [Debian original source descriptor](https://deb.debian.org/debian/pool/main/p/postfix/postfix_3.7.11-0%2Bdeb12u1.dsc). No GPG or bit-for-bit vendor binary reproduction is claimed.

The versioned `src/smtp/smtp_proto.c:837-841` branch calls SASL login only when client SASL is enabled **and** the peer AUTH feature is present, otherwise HELO processing returns success. This explains the observed no-AUTH path to MAIL. A mechanism filter or `noanonymous` SASL mechanism property does not establish mandatory SMTP AUTH. Focused inspection did not identify a native enforcement switch; it is not proof that no native strategy exists. Keep both runtime failures and the real-mail gate.
