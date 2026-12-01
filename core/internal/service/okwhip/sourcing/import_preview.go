package sourcing

import (
	"billionmail-core/internal/service/okwhip/suppression"
	"context"
	"strings"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

func importStrategyTx(tx gdb.TX, input ImportInput) (Strategy, error) {
	strategy, err := strategyTx(tx, input.StrategyID, input.StrategyVersion)
	if err != nil {
		return strategy, err
	}
	if len(input.Rows) > strategy.Config.MaxCompanies {
		return strategy, invalid("import exceeds strategy company cap")
	}
	for _, source := range strategy.Config.AllowedSources {
		if source == input.SourceKind {
			return strategy, nil
		}
	}
	return strategy, invalid("source is not allowed by this strategy")
}

func domainSuppressedTx(tx gdb.TX, domain string) (bool, error) {
	if domain == "" {
		return false, nil
	}
	row, err := tx.GetOne(`SELECT id FROM okwhip_suppressions WHERE kind='domain' AND (value=? OR right(?,length(value)+1)='.'||value) LIMIT 1`, domain, domain)
	return !row.IsEmpty(), err
}

func rowSuppressedTx(ctx context.Context, tx gdb.TX, row parsedImportRow) (bool, error) {
	blocked, err := domainSuppressedTx(tx, row.Company.Domain)
	if err != nil || row.Contact == nil {
		return blocked, err
	}
	err = suppression.CheckTx(ctx, tx, row.Contact.Email)
	if suppression.IsSuppressed(err) {
		return true, nil
	}
	return blocked, err
}

func previewDuplicatesTx(tx gdb.TX, parsed []parsedImportRow, preview *ImportPreview) error {
	seenDomains := map[string]int{}
	seenNames := map[string]int{}
	for _, entry := range parsed {
		company := entry.Company
		nameKey := normalizedName(company.Name) + "\x00" + strings.ToLower(company.State)
		if previous := seenDomains[company.Domain]; company.Domain != "" && previous > 0 && len(preview.DuplicateSuggestions) < 100 {
			preview.DuplicateSuggestions = append(preview.DuplicateSuggestions, DuplicateSuggestion{Row: entry.Number, OtherRow: previous, Reason: "same_domain"})
		} else if previous := seenNames[nameKey]; company.State != "" && previous > 0 && len(preview.DuplicateSuggestions) < 100 {
			preview.DuplicateSuggestions = append(preview.DuplicateSuggestions, DuplicateSuggestion{Row: entry.Number, OtherRow: previous, Reason: "same_normalized_name_and_state"})
		}
		seenDomains[company.Domain], seenNames[nameKey] = entry.Number, entry.Number
		if len(preview.DuplicateSuggestions) >= 100 {
			preview.DuplicateSuggestionsTruncated = true
			continue
		}
		rows, err := tx.GetAll(`SELECT id,domain FROM okwhip_sourcing_companies WHERE (?<>'' AND domain=?) OR (?<>'' AND normalized_name=? AND lower(state)=lower(?)) ORDER BY id LIMIT 20`, company.Domain, company.Domain, company.State, normalizedName(company.Name), company.State)
		if err != nil {
			return err
		}
		for _, row := range rows {
			if len(preview.DuplicateSuggestions) >= 100 {
				preview.DuplicateSuggestionsTruncated = true
				break
			}
			reason := "same_normalized_name_and_state"
			if company.Domain != "" && row["domain"].String() == company.Domain {
				reason = "same_domain"
			}
			preview.DuplicateSuggestions = append(preview.DuplicateSuggestions, DuplicateSuggestion{Row: entry.Number, CompanyID: row["id"].Int64(), Reason: reason})
		}
	}
	return nil
}

func (s *Store) PreviewImport(ctx context.Context, input ImportInput, actor Actor) (ImportPreview, error) {
	if err := s.ready(); err != nil {
		return ImportPreview{}, err
	}
	parsed, preview, err := validateImport(input, actor)
	if err != nil {
		return preview, err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	err = s.DB.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		if err := suppression.AcquireTx(ctx, tx); err != nil {
			return err
		}
		if _, err := importStrategyTx(tx, input); err != nil {
			return err
		}
		for _, row := range parsed {
			blocked, err := rowSuppressedTx(ctx, tx, row)
			if err != nil {
				return err
			}
			if blocked {
				preview.SuppressedRows = append(preview.SuppressedRows, row.Number)
			}
		}
		if err := previewImportActionsTx(tx, input.StrategyID, input.StrategyVersion, parsed, &preview); err != nil {
			return err
		}
		return previewDuplicatesTx(tx, parsed, &preview)
	})
	return preview, err
}
