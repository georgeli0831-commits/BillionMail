# Public channel contact evidence

This pure package is a proposed shared contract for later import, public-page evidence and customer filtering integration. It currently has no registrations, schema changes, database access, requests, identity creation, network probes or send operations.

## Interface

```go
NormalizePhone(raw string) (string, error)
ParseWhatsAppURL(raw string) (WhatsAppLink, error)
Extract(detail sourcing.CompanyDetail) Result
```

`NormalizePhone` requires an explicit leading `+` and 7–15 ASCII digits, first digit nonzero. ASCII spaces, balanced parentheses and hyphens are formatting only. It never guesses a country code, strips an international trunk prefix or claims number allocation/reachability. National numbers, `00` prefixes, extensions, URLs, Unicode digit lookalikes and multiple numbers are refused.

`ParseWhatsAppURL` accepts only an HTTPS `wa.me` host with a single international digit path. It rejects user information, ports, fragments, escaped paths, extra path segments, alternate hosts and WhatsApp group/catalog/share links. The optional single `text` parameter is parsed only to validate the link; canonical output strips the entire query and contains no prefilled message. No number is obtained from a query parameter. A plain phone never creates a WhatsApp link.

WhatsApp documents international-number links and an optional prefilled message in its [official click-to-chat reference](https://faq.whatsapp.com/5913398998672934/?locale=en_US) (checked 2026-11-30). The package deliberately accepts a narrower subset. Syntax alone does not establish that an account exists.

## Extraction and provenance

Pass only the server-owned `sourcing.Store.GetCompany` detail. This package does not authenticate a client-supplied detail or query the original source.

- Consider only evidence whose exact field is `phone` or `whatsapp_url` and whose label is `fact`.
- Require the evidence's positive company and evidence IDs to match the current company.
- Require a valid public HTTPS `SourceURL` with a nonempty quote containing the exact raw value and a positive retrieval time, or a matching server-owned `detail.ImportBatches` ID with a row in `2..row_count+1`. The batch must belong to the same strategy. File/row provenance can retain a declared/unknown time and no web quote; a file URL is not a claim that we fetched it. The sourcing service remains responsible for the actual company/import-row database relationship.
- A missing or malformed provenance reference appears separately in `unknown`; it cannot satisfy a future contact filter.
- Keep raw values, source URL, quote, retrieval/record time, evidence ID and available import batch/row/source/file/payload hash. Zero timestamps remain unknown; this package does not invent a time or quote.
- Deduplicate by `(kind,canonical)` while keeping all distinct source records. A `phone` and an explicit `whatsapp_url` for the same digits remain two different kinds.
- Process at most 200 evidence records. Mark `truncated` when the input exceeds this bound.

Every contact has `source_status=source_unverified`, `consent_status=consent_unknown` and `platform_verified=false`. An explicit WhatsApp link is evidence that a source published the link, not verified account ownership, an active number, a BSUID, consent, an open 24-hour service window or permission to send. Email consent never changes these fields.

Current scope ends at normalization/extraction and unit tests. U5 HTML extraction, import columns, strict contact filters, UI and MCP integration require a separate change after W1a is frozen.
