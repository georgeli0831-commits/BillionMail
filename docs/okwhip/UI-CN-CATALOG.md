# Original Chinese UI: catalogue completion

This change keeps the original BillionMail interface and edits translation
catalogues only. It does not change stored company data, email content, API
behavior, navigation structure, layout or model configuration.

## Completed

- Fill the 16 English keys missing from the original Chinese catalogue:
  contact-import examples/options/validation (11), service restart (1), and
  SMTP provider names (4).
- Translate visible English labels remaining in the Chinese catalogue, including
  Help, MailDomain, catch-all forwarding, brand information and API settings.
- Use Chinese BCC labels while preserving the protocol acronym, and translate
  the copyable mailbox setup instructions without changing addresses, ports or
  interpolation placeholders.
- Add the AI model headings, provider/model confirmation messages and capability
  names requested by the existing view-localization change to English, Chinese
  and Japanese catalogues.
- Add 61 email-editor presentation labels for blocks, layout, alignment, image,
  links, borders and spacing. The view layer translates these labels without
  changing serialized block names/types or the user's authored content.
- Complete the remaining model, domain, mailbox, scan, API and certificate
  presentation labels requested by the localized views. In total, 102 new keys
  are present in each of the three catalogues.
- Preserve BillionMail, model/provider brands, HTML/SMTP/API/DNS identifiers,
  certificate syntax and CSV example literals where they are technical data.

## Verification

All three JSON catalogues parse, with no duplicate object keys. Every English key
now has a Chinese value. There are 1,121 English and 1,132 Chinese leaf values
when array items are counted separately; the extra Chinese values already
existed upstream.
Changed existing strings retain the same interpolation placeholders, including
repeated mailbox-address placeholders. New AI messages have matching placeholders
in all three catalogues. `git diff --check` passes for these files.

The existing Japanese catalogue has unrelated missing keys; this Chinese baseline
does not claim to complete Japanese localization. Catalogue checks also do not
replace an actual Chinese-interface browser walkthrough. Language startup,
localized components and visual verification belong to their respective changes.
