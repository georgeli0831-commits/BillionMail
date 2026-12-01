import schema from '../../../internal/service/okwhip/sourcingschema/filters.v2.json'

// This is the same versioned document embedded and enforced by Go and exposed
// in MCP tool schemas. The editor consumes its bounds and supported enums.
export const SOURCING_FILTER_SCHEMA = schema
export const FILTER_MAX_TERMS = schema.properties.include_all.maxItems
export const FILTER_TERM_LENGTH = schema.properties.include_all.items.properties.term.maxLength
export const FILTER_COMPANY_TYPES = schema.properties.company_types.items.enum
export const FILTER_PRESENCE = schema.properties.website.enum
export const FILTER_MAX_SHIPMENTS = schema.properties.purchase.properties.min_shipments.maximum
export const FILTER_MAX_COMPLETENESS = schema.properties.min_evidence_completeness.maximum
