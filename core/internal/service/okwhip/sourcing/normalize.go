package sourcing

func emptySlice[T any](values []T) []T {
	if values == nil {
		return []T{}
	}
	return values
}

func normalizeConfig(config StrategyConfig) StrategyConfig {
	config.Products = emptySlice(config.Products)
	config.BuyerRoles = emptySlice(config.BuyerRoles)
	config.Exclusions = emptySlice(config.Exclusions)
	config.AllowedSources = emptySlice(config.AllowedSources)
	config.RequiredFields = emptySlice(config.RequiredFields)
	filters := &config.Filters
	filters.IncludeAll = emptySlice(filters.IncludeAll)
	filters.IncludeAny = emptySlice(filters.IncludeAny)
	filters.Exclude = emptySlice(filters.Exclude)
	filters.Countries = emptySlice(filters.Countries)
	filters.States = emptySlice(filters.States)
	filters.CompanyTypes = emptySlice(filters.CompanyTypes)
	filters.Industries = emptySlice(filters.Industries)
	filters.SizeBands = emptySlice(filters.SizeBands)
	filters.Purchase.Products = emptySlice(filters.Purchase.Products)
	filters.Purchase.HSCodes = emptySlice(filters.Purchase.HSCodes)
	return config
}
