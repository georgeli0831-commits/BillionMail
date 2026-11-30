# Core packaging candidate

This PR pins the supported Alpine3.24 base by digest and 11 directly requested APK versions. It removes only fail2ban/tests, including compiled test files; runtime modules, commands and original entrypoint remain. This does not lock every transitive repository dependency.

[Packaging receipt](validation/core-packaging-20261130.json) uses a frozen prior amd64 binary. Its core source tree equals reviewed main fc4eaca. The image has the expected x86-64 ELF, all 280 assets and 98 styles, 35+ runtime module imports, retained fail2ban configuration/commands and a no-op synthetic configuration test. No complete private-key block remains; the UI truncated key-placeholder marker is not a key. No daemon, host firewall, production deployment or complete app startup was performed in that scoped test.

This receipt is deliberately not the newer B1/B2 application receipt. Final combined source must be rebuilt and rechecked before deployment. Requested package availability must fail the build rather than silently selecting newer versions.
