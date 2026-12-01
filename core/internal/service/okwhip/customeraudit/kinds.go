package customeraudit

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/sourcingsearch"

	"github.com/gogf/gf/v2/database/gdb"
)

// Kinds, in scan order.
const (
	KindCompany        = "company"
	KindProspect       = "prospect"
	KindCompanyContact = "company_contact"
	KindContact        = "contact"
	KindWhatsApp       = "whatsapp_identity"
)

var AllKinds = []string{KindCompany, KindProspect, KindCompanyContact, KindContact, KindWhatsApp}

// Scope selects what a run reviews. Empty filters with all kinds is "full".
type Scope struct {
	Kinds         []string `json:"kinds"`
	StrategyID    int64    `json:"strategy_id,omitempty"`
	ImportBatchID int64    `json:"import_batch_id,omitempty"`
	CompanyStatus string   `json:"company_status,omitempty"`
	GroupID       int64    `json:"group_id,omitempty"`
	CreatedFrom   int64    `json:"created_from,omitempty"`
	CreatedTo     int64    `json:"created_to,omitempty"`
	// Recorded reuses the D4 conditions on a company's own recorded fields
	// (country, state, company type code or manual label, industry, size band,
	// purchase products, HS codes) with the search's own comparison. Only companies that match
	// are in scope; a missing field is not a match and is counted, not added.
	Recorded *sourcingsearch.RecordedFilters `json:"recorded,omitempty"`
	// ImportMembers is set by the server when the multi-source import table
	// exists: a batch then also matches companies linked through it.
	ImportMembers bool `json:"import_members,omitempty"`
}

var ErrInvalid = errors.New("审查范围或参数无效")

func (s Scope) normalized() (Scope, error) {
	seen := map[string]bool{}
	kinds := []string{}
	for _, kind := range AllKinds {
		for _, wanted := range s.Kinds {
			if wanted == kind && !seen[kind] {
				seen[kind] = true
				kinds = append(kinds, kind)
			}
		}
	}
	if len(kinds) == 0 || len(kinds) != len(s.Kinds) {
		return Scope{}, ErrInvalid
	}
	if s.StrategyID < 0 || s.ImportBatchID < 0 || s.GroupID < 0 || s.CreatedFrom < 0 || s.CreatedTo < 0 || s.CreatedFrom > maxTime || s.CreatedTo > maxTime || (s.CreatedTo > 0 && s.CreatedTo < s.CreatedFrom) {
		return Scope{}, ErrInvalid
	}
	if s.CompanyStatus != "" && !oneOf(s.CompanyStatus, "candidate", "review", "excluded", "approved") {
		return Scope{}, ErrInvalid
	}
	if s.Recorded != nil {
		r := *s.Recorded
		if !validRecorded(r) {
			return Scope{}, ErrInvalid
		}
		if r.Empty() {
			s.Recorded = nil
		} else {
			s.Recorded = &r
		}
	}
	s.Kinds = kinds
	s.ImportMembers = false // decided by the server, never by the request
	return s, nil
}

// Full reports whether the scope covers every kind with no filter.
func (s Scope) Full() bool {
	return len(s.Kinds) == len(AllKinds) && s.StrategyID == 0 && s.ImportBatchID == 0 && s.CompanyStatus == "" && s.GroupID == 0 && s.CreatedFrom == 0 && s.CreatedTo == 0 && s.Recorded == nil
}

// maxTime bounds created ranges: bm_contacts.create_time is a 32-bit INTEGER.
const maxTime = 2147483647

// hasFilter reports whether any filter narrows the scope; MCP runs need one.
func (s Scope) hasFilter() bool {
	return s.StrategyID > 0 || s.ImportBatchID > 0 || s.CompanyStatus != "" || s.GroupID > 0 || s.CreatedFrom > 0 || s.CreatedTo > 0 || s.Recorded != nil
}

// validRecorded applies the D4 strategy filter validation to the reused
// fields, so the audit accepts exactly what a strategy accepts.
func validRecorded(r sourcingsearch.RecordedFilters) bool {
	nonNil := func(v []string) []string {
		if v == nil {
			return []string{}
		}
		return v
	}
	f := sourcing.Filters{SchemaVersion: 2, Website: "any", PublicEmail: "any", IncludeAll: []sourcing.Keyword{}, IncludeAny: []sourcing.Keyword{},
		Exclude: []sourcing.Keyword{}, States: nonNil(r.States), SizeBands: nonNil(r.SizeBands), Countries: nonNil(r.Countries), CompanyTypes: nonNil(r.CompanyTypes),
		CompanyTypeLabels: nonNil(r.CompanyTypeLabels), Industries: nonNil(r.Industries),
		Purchase: sourcing.PurchaseFilters{Products: nonNil(r.Products), HSCodes: nonNil(r.HSCodes)}}
	return sourcing.ValidateFilters(f) == nil
}

type kindDef struct {
	table   string
	columns string
	created string
}

var kindDefs = map[string]kindDef{
	KindCompany: {"okwhip_sourcing_companies", "id,version,strategy_id,strategy_version,name,normalized_name,domain,country,state,entity_role,data,status,exclusion_reason,prospect_id,import_batch_id,updated_at," +
		companyRelatedColumns, "created_at"},
	KindProspect:       {"okwhip_sourcing_prospects", "id,company_id,contact_id,group_id,original_contact_id,email,email_source_url,stage,updated_at," + companyOf, "created_at"},
	KindCompanyContact: {"okwhip_sourcing_contacts", "id,company_id,email,data,updated_at," + companyOf, "created_at"},
	KindContact:        {"bm_contacts", "id,email,group_id,active,status,attribs,last_active_at,task_id", "create_time"},
	KindWhatsApp:       {"okwhip_whatsapp_identities", "id,version,company_id,account_ref,user_id,phone,display_name,notes,consent_status,consent_source,blocked,block_reason,updated_at," + companyOf, "created_at"},
}

// companyRelatedColumns summarize what hangs off a company so that its
// fingerprint, and so the compare-and-set before an archive, also changes when
// a contact or evidence row is added, edited or removed without a company
// version bump. The table is always aliased t.
const companyRelatedColumns = `(SELECT COALESCE(string_agg(lower(trim(rc.email))||'='||md5(rc.data::text)||'@'||rc.updated_at, ',' ORDER BY lower(trim(rc.email)), rc.id),'')
 FROM okwhip_sourcing_contacts rc WHERE rc.company_id=t.id) AS related_contacts,
 (SELECT count(*)||':'||COALESCE(max(re.id),0)||':'||COALESCE(max(re.updated_at),0)||':'||COALESCE(md5(string_agg(md5(re.data::text), ',' ORDER BY re.id)),'')
 FROM okwhip_sourcing_evidence re WHERE re.company_id=t.id) AS related_evidence,
 (SELECT count(*) FROM okwhip_sourcing_evidence re WHERE re.company_id=t.id AND COALESCE(re.data->>'source_url','')=''
 AND COALESCE(re.data->>'import_batch_id','0') IN ('','0')/*evidence_links*/) AS evidence_without_source,
 (SELECT sv.config->'filters' FROM okwhip_sourcing_strategy_versions sv WHERE sv.strategy_id=t.strategy_id AND sv.version=t.strategy_version) AS strategy_filters,
 (SELECT COALESCE(jsonb_agg(ev ORDER BY (ev->>'id')::bigint),'[]'::jsonb) FROM (SELECT jsonb_build_object('id',re.id,'field',re.data->>'field','value',COALESCE(re.data->>'value',''),
 'label',COALESCE(re.data->>'label',''),'sourced',(re.data->>'label'='fact' AND COALESCE(re.data->>'retrieved_at','0') NOT IN ('','0') AND (COALESCE(re.data->>'source_url','')<>''
 OR (COALESCE(re.data->>'import_batch_id','0') NOT IN ('','0') AND CASE WHEN re.data->>'import_row' ~ '^[0-9]{1,9}$' THEN (re.data->>'import_row')::int ELSE 0 END>=2)/*linked_fact*/))) AS ev
 FROM okwhip_sourcing_evidence re WHERE re.company_id=t.id AND re.data->>'field' IN ('company_type','company_type_label','business_type','industry','category','products','product','hs_codes')
 ORDER BY re.id LIMIT 100) classified) AS classification_evidence`

// columnsFor returns a kind's scan columns. Evidence linked through the
// immutable multi-source table (okwhip_sourcing_import_evidence_sources) is
// sourced even without a legacy import_batch_id; the clause is added only
// when that table exists.
func columnsFor(tx gdb.TX, kind string) (string, error) {
	columns := kindDefs[kind].columns
	if kind != KindCompany {
		return columns, nil
	}
	links, err := tx.GetValue(`SELECT to_regclass('okwhip_sourcing_import_evidence_sources') IS NOT NULL`)
	if err != nil {
		return "", err
	}
	linked, unlinked := "", ""
	if links.Bool() {
		exists := `EXISTS(SELECT 1 FROM okwhip_sourcing_import_evidence_sources l WHERE l.evidence_id=re.id AND l.company_id=re.company_id)`
		linked, unlinked = " OR "+exists, " AND NOT "+exists
	}
	return strings.NewReplacer("/*linked_fact*/", linked, "/*evidence_links*/", unlinked).Replace(columns), nil
}

// companyOf is the owning company's domain and whether it still exists, used
// by the data quality checks of rows that belong to a company.
const companyOf = `(SELECT count(*) FROM okwhip_sourcing_companies oc WHERE oc.id=t.company_id) AS company_exists,
 (SELECT COALESCE(max(oc.domain),'') FROM okwhip_sourcing_companies oc WHERE oc.id=t.company_id) AS company_domain`

// filter returns the WHERE fragment (without the snapshot bound) for a kind,
// or applicable=false when a requested filter does not exist for it. A kind
// that cannot honour the filter is skipped and reported, never widened.
func filter(kind string, s Scope) (where string, args []interface{}, applicable bool) {
	parts := []string{}
	companyFilter := func(column string) {
		sub, subArgs := []string{}, []interface{}{}
		if s.StrategyID > 0 {
			sub, subArgs = append(sub, "strategy_id=?"), append(subArgs, s.StrategyID)
		}
		if s.ImportBatchID > 0 && s.ImportMembers {
			sub, subArgs = append(sub, "(import_batch_id=? OR id IN (SELECT company_id FROM okwhip_sourcing_import_members WHERE batch_id=?))"), append(subArgs, s.ImportBatchID, s.ImportBatchID)
		} else if s.ImportBatchID > 0 {
			sub, subArgs = append(sub, "import_batch_id=?"), append(subArgs, s.ImportBatchID)
		}
		if s.CompanyStatus != "" {
			sub, subArgs = append(sub, "status=?"), append(subArgs, s.CompanyStatus)
		}
		if len(sub) > 0 {
			parts = append(parts, column+" IN (SELECT id FROM okwhip_sourcing_companies WHERE "+strings.Join(sub, " AND ")+")")
			args = append(args, subArgs...)
		}
	}
	switch kind {
	case KindCompany:
		if s.GroupID > 0 {
			return "", nil, false
		}
		companyFilter("id")
	case KindProspect, KindCompanyContact, KindWhatsApp:
		if s.GroupID > 0 {
			if kind != KindProspect {
				return "", nil, false
			}
			parts, args = append(parts, "group_id=?"), append(args, s.GroupID)
		}
		companyFilter("company_id")
	case KindContact:
		if s.StrategyID > 0 || s.ImportBatchID > 0 || s.CompanyStatus != "" || s.Recorded != nil {
			return "", nil, false
		}
		if s.GroupID > 0 {
			parts, args = append(parts, "group_id=?"), append(args, s.GroupID)
		}
	}
	created := kindDefs[kind].created
	if s.CreatedFrom > 0 {
		parts, args = append(parts, created+">=?"), append(args, s.CreatedFrom)
	}
	if s.CreatedTo > 0 {
		parts, args = append(parts, created+"<=?"), append(args, s.CreatedTo)
	}
	if len(parts) == 0 {
		return "TRUE", args, true
	}
	return strings.Join(parts, " AND "), args, true
}

type auditKey struct{ Type, Value string }

// entity is one scanned row: a fingerprint of every compared column (used to
// detect later edits), display fields, and its deterministic keys.
type entity struct {
	Kind        string
	ID          int64
	Fingerprint string
	Summary     map[string]interface{}
	Keys        []auditKey
}

var spaces = regexp.MustCompile(`\s+`)

func normEmail(value string) string { return strings.ToLower(strings.TrimSpace(value)) }

func normText(value string) string {
	return strings.TrimSpace(spaces.ReplaceAllString(strings.ToLower(value), " "))
}

// canonicalJSON sorts keys so equal content always hashes equally.
func canonicalJSON(raw []byte) string {
	if len(raw) == 0 {
		return "null"
	}
	var value interface{}
	if json.Unmarshal(raw, &value) != nil {
		return "invalid:" + hash(string(raw))
	}
	out, _ := json.Marshal(value) // encoding/json sorts map keys
	return string(out)
}

func hash(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x1f")))
	return hex.EncodeToString(sum[:])
}

var nameSuffixes = map[string]bool{"inc": true, "llc": true, "ltd": true, "co": true, "corp": true, "corporation": true, "company": true, "limited": true, "the": true, "group": true, "l.l.c": true}

func nameStem(normalized string) string {
	words := strings.FieldsFunc(normalized, func(r rune) bool { return r == ' ' || r == ',' || r == '.' || r == '&' || r == '-' })
	kept := []string{}
	for _, word := range words {
		if !nameSuffixes[word] {
			kept = append(kept, word)
		}
	}
	return strings.Join(kept, " ")
}

func str(row gdb.Record, name string) string { return row[name].String() }

func toEntity(kind string, row gdb.Record) entity {
	id := row["id"].Int64()
	e := entity{Kind: kind, ID: id, Summary: map[string]interface{}{"id": id}}
	switch kind {
	case KindCompany:
		data := canonicalJSON(row["data"].Bytes())
		fields := []string{str(row, "version"), str(row, "strategy_id"), str(row, "strategy_version"), str(row, "name"), str(row, "normalized_name"), str(row, "domain"),
			str(row, "country"), str(row, "state"), str(row, "entity_role"), data, str(row, "status"), str(row, "exclusion_reason"), str(row, "prospect_id")}
		e.Fingerprint = hash(append(fields, str(row, "updated_at"), str(row, "related_contacts"), str(row, "related_evidence"))...)
		for _, name := range []string{"version", "strategy_id", "strategy_version", "name", "domain", "country", "state", "entity_role", "status", "prospect_id", "import_batch_id"} {
			e.Summary[name] = row[name].Val()
		}
		normalized, domain := normText(str(row, "normalized_name")), strings.ToLower(strings.TrimSpace(str(row, "domain")))
		e.Keys = append(e.Keys, auditKey{"company_exact", hash(str(row, "strategy_id"), str(row, "strategy_version"), normalized, domain,
			normText(str(row, "country")), normText(str(row, "state")), str(row, "entity_role"), data, str(row, "status"), str(row, "exclusion_reason"))})
		if domain != "" {
			e.Keys = append(e.Keys, auditKey{"company_identity", str(row, "strategy_id") + "|" + normalized + "|" + domain}, auditKey{"company_domain", domain})
		}
		if normalized != "" {
			e.Keys = append(e.Keys, auditKey{"company_name_state", normalized + "|" + normText(str(row, "country")) + "|" + normText(str(row, "state"))})
			if stem := nameStem(normalized); stem != "" && stem != normalized {
				e.Keys = append(e.Keys, auditKey{"company_name_stem", stem + "|" + normText(str(row, "country"))})
			}
		}
	case KindProspect:
		e.Fingerprint = hash(str(row, "company_id"), str(row, "contact_id"), str(row, "group_id"), str(row, "original_contact_id"), str(row, "email"), str(row, "email_source_url"), str(row, "stage"), str(row, "updated_at"))
		for _, name := range []string{"company_id", "group_id", "email", "stage", "email_source_url"} {
			e.Summary[name] = row[name].Val()
		}
		if email := normEmail(str(row, "email")); email != "" {
			e.Keys = append(e.Keys, auditKey{"prospect_email", email})
		}
	case KindCompanyContact:
		data := canonicalJSON(row["data"].Bytes())
		e.Fingerprint = hash(str(row, "company_id"), str(row, "email"), data, str(row, "updated_at"))
		for _, name := range []string{"company_id", "email"} {
			e.Summary[name] = row[name].Val()
		}
		if email := normEmail(str(row, "email")); email != "" {
			e.Keys = append(e.Keys, auditKey{"company_contact_exact", hash(str(row, "company_id"), email, data)}, auditKey{"company_contact_email", email})
		}
	case KindContact:
		attribs := canonicalJSON(row["attribs"].Bytes())
		e.Fingerprint = hash(str(row, "email"), str(row, "group_id"), str(row, "active"), str(row, "status"), attribs, str(row, "last_active_at"), str(row, "task_id"))
		for _, name := range []string{"email", "group_id", "active", "status"} {
			e.Summary[name] = row[name].Val()
		}
		if email := normEmail(str(row, "email")); email != "" {
			e.Keys = append(e.Keys, auditKey{"contact_exact", hash(str(row, "group_id"), email, str(row, "active"), str(row, "status"), attribs)}, auditKey{"contact_email", email})
		}
	case KindWhatsApp:
		e.Fingerprint = hash(str(row, "version"), str(row, "company_id"), str(row, "account_ref"), str(row, "user_id"), str(row, "phone"), str(row, "display_name"), str(row, "notes"),
			str(row, "consent_status"), str(row, "consent_source"), str(row, "blocked"), str(row, "block_reason"), str(row, "updated_at"))
		for _, name := range []string{"company_id", "account_ref", "phone", "display_name", "consent_status", "blocked"} {
			e.Summary[name] = row[name].Val()
		}
		if phone := strings.TrimSpace(str(row, "phone")); phone != "" {
			e.Keys = append(e.Keys, auditKey{"whatsapp_phone", phone})
		}
		if user := strings.TrimSpace(str(row, "user_id")); user != "" {
			e.Keys = append(e.Keys, auditKey{"whatsapp_user", user})
		}
	}
	sort.Slice(e.Keys, func(i, j int) bool { return e.Keys[i].Type < e.Keys[j].Type })
	return e
}

// exactKeyTypes may produce auto-eligible findings; identity keys produce
// conflicts when the exact keys differ; everything else is review only.
var exactKeyTypes = map[string]bool{"company_exact": true, "company_contact_exact": true, "contact_exact": true}

func oneOf(value string, options ...string) bool {
	for _, option := range options {
		if value == option {
			return true
		}
	}
	return false
}

func itoa(v int64) string { return strconv.FormatInt(v, 10) }
