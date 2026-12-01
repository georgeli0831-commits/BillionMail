package authz

// Vocabulary management is UI-only. It is deliberately absent from agent
// scopes and all existing remote-readonly/draft/search token presets.
const (
	SourcingLabelsList    Action = "sourcing_labels_list"
	SourcingLabelsSave    Action = "sourcing_labels_save"
	SourcingLabelsArchive Action = "sourcing_labels_archive"
)

func IsTaxonomyAction(action Action) bool {
	return action == SourcingLabelsList || action == SourcingLabelsSave || action == SourcingLabelsArchive
}
