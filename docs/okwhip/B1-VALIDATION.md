# B1 candidate: verified relay TLS

Local source review and synthetic acceptance, not deployment or permission to add real credentials.

The original Chinese SMTP form/edit path keeps selected AUTH and HELO for testing and saving. External Go relay tests and generated Postfix services require trusted certificate chains, configured peer identity/SNI and TLS >=1.2. No skip-verification or plaintext downgrade. Transport names include record IDs; credentials/config inputs reject control characters and new SASL maps use private replacement files.

Go TLS/certificate/authentication cases and three actual Vue form tests pass. Production assets were rebuilt; 280 files and 98 style selectors were checked. The legacy alert connection-test wrapper preserves PLAIN/NONE, matching its actual sender; the relay options path preserves the explicit selected mechanism.

[Actual Postfix receipt](validation/b1-postfix-20261130.json): image 1.6, Postfix3.7.11 amd64, generated production service parameters, 14 cases. Twelve pass. **Two remain FAIL**: LOGIN/587 and PLAIN/465 continue anonymously to MAIL when the verified server omits AUTH. MAIL is always rejected 451 by the synthetic sink; all RCPT/DATA and AUTH-before-TLS counters are zero. The Go connection helper refuses missing AUTH, so full authentication semantics are not equivalent yet. Do not describe B1 as complete or enable real mail.

Matching certificates, unknown CA, expired/wrong-name certificates, absent/rejected STARTTLS, wrong password, unsupported mechanism, verified465 and explicitNONE are recorded separately. [Fixture instructions](../../core/qa/b1-postfix/README.md) intentionally retain an overall failing exit code. No provider endpoints, real credentials or delivered mail were used.

No reliable native mandatory-AUTH control was identified in the reviewed Postfix parameters; that is not a proof that no implementation exists. A separately reviewed resolution/provider admission policy and controlled negative test are still required before delivery. B2 console isolation and final image validation are separate changes.
