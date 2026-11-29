package sourcingai

import (
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/suppression"
	"context"
	"fmt"
	"strings"
)

func (s *Store) addFinding(ctx context.Context, j job, detail sourcing.CompanyDetail, finding Finding, index int) (sourcing.CompanyDetail, Finding, error) {
	if finding.Label == "unknown" {
		return detail, finding, nil
	}
	if finding.Field == "phone" || finding.Field == "whatsapp_url" {
		if j.Input.TargetChannel != targetWhatsApp || finding.Label != "fact" || !contactCompanySite(finding.SourceURL, detail.Company.Domain) || finding.RetrievedAt <= 0 || finding.Quote == "" || !strings.Contains(finding.Quote, finding.Value) || !validContactValue(finding.Field, finding.Value) {
			return detail, finding, ErrInvalid
		}
		if err := s.authorizeTarget(ctx, j.Principal, actionStart, j.Input.TargetChannel); err != nil {
			return detail, finding, err
		}
	}
	if finding.Field == "email" {
		normalized, err := suppression.Normalize("email", finding.Value)
		if err != nil || !companySite(finding.SourceURL, detail.Company.Domain) {
			return detail, Finding{Field: "email", Label: "unknown", BasisEvidenceIDs: []int64{}}, nil
		}
		finding.Value = normalized
	}
	store := sourcing.NewStore(s.DB)
	input := sourcing.EvidenceInput{Field: finding.Field, Value: finding.Value, Kind: "web_page", SourceURL: finding.SourceURL, RetrievedAt: finding.RetrievedAt, Excerpt: finding.Quote, Label: finding.Label, BasisEvidenceIDs: []int64{}}
	if finding.Label == "inference" {
		basis := input
		basis.Field = "web_excerpt"
		basis.Value = finding.Quote
		basis.Label = "fact"
		id := sameEvidence(detail, basis)
		if id == 0 {
			updated, err := store.AddEvidence(ctx, detail.Company.ID, detail.Company.Version, basis, s.stepActor(j, detail.Company.ID, fmt.Sprintf("finding_%d_basis", index), basis))
			if err != nil {
				return detail, finding, err
			}
			detail = updated
			id = sameEvidence(detail, basis)
		}
		if id <= 0 {
			return detail, finding, ErrUnavailable
		}
		input.BasisEvidenceIDs = []int64{id}
		finding.BasisEvidenceIDs = []int64{id}
	}
	id := sameEvidence(detail, input)
	if id == 0 {
		updated, err := store.AddEvidence(ctx, detail.Company.ID, detail.Company.Version, input, s.stepActor(j, detail.Company.ID, fmt.Sprintf("finding_%d", index), input))
		if err != nil {
			return detail, finding, err
		}
		detail = updated
		id = sameEvidence(detail, input)
	}
	finding.EvidenceID = id
	if finding.Field == "email" && j.Input.TargetChannel == "" {
		contact := sourcing.ContactInput{Email: finding.Value, EmailSourceURL: finding.SourceURL, EmailSourceKind: "company_site", VerificationStatus: "none"}
		for _, existing := range detail.Contacts {
			if existing.Email == contact.Email {
				if existing.EmailSourceURL != "" || existing.VerificationStatus != "none" {
					return detail, finding, nil
				}
				contact = existing.ContactInput
				contact.EmailSourceURL = finding.SourceURL
				contact.EmailSourceKind = "company_site"
			}
		}
		updated, err := store.AddContact(ctx, detail.Company.ID, detail.Company.Version, contact, s.stepActor(j, detail.Company.ID, fmt.Sprintf("finding_%d_contact", index), contact))
		if err != nil {
			return detail, finding, err
		}
		detail = updated
	}
	return detail, finding, nil
}
