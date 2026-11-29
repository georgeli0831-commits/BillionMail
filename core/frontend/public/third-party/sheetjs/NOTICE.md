# SheetJS Community Edition 0.20.3

Original vendor: SheetJS LLC, https://sheetjs.com/ . Official fixed release tarball:
https://cdn.sheetjs.com/xlsx-0.20.3/xlsx-0.20.3.tgz

Licensed under Apache-2.0. The accompanying LICENSE and DIST-LICENSE are copied
verbatim from the release package. The full browser build (including legacy XLS
and code pages) is bundled locally in a parsing Web Worker; no runtime CDN is used.

The pnpm lock records release integrity:
`sha512-oLDq3jw7AcLqKWH2AhCpVTZl8mf6X2YReP+Neh0SJUzV/BdZYjth94tG5toiMB1PPrYtxOCfaoUCkvtuH+3AJA==`.

This version includes the published fixes for CVE-2023-30533 (0.19.3) and
CVE-2024-22363 (0.20.2); it is not a guarantee against every parser issue.

The worker/file/ZIP/row/column/time limits reduce risk, but SheetJS whole-file
parsing does not provide a strict browser-memory ceiling. Synthetic BIFF8 XLS and
a damaged XLS fixture are exercised by `node --test qa/sourcing-parser.test.mjs`.
