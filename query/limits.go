package query

// NormalizeLimits fills unset limit values with the base defaults.
func NormalizeLimits(limits Limits) Limits {
	defaults := DefaultLimits()
	if limits.MaxLimit > 0 {
		defaults.MaxLimit = limits.MaxLimit
	}
	if limits.MaxOffset > 0 {
		defaults.MaxOffset = limits.MaxOffset
	}
	if limits.MaxIncludeDepth > 0 {
		defaults.MaxIncludeDepth = limits.MaxIncludeDepth
	}
	if limits.MaxIncludeCount > 0 {
		defaults.MaxIncludeCount = limits.MaxIncludeCount
	}
	if limits.MaxSelectFields > 0 {
		defaults.MaxSelectFields = limits.MaxSelectFields
	}
	if limits.MaxSortFields > 0 {
		defaults.MaxSortFields = limits.MaxSortFields
	}
	if limits.MaxFilterConditions > 0 {
		defaults.MaxFilterConditions = limits.MaxFilterConditions
	}
	if limits.MaxFilterDepth > 0 {
		defaults.MaxFilterDepth = limits.MaxFilterDepth
	}
	if limits.MaxInValues > 0 {
		defaults.MaxInValues = limits.MaxInValues
	}
	if limits.MaxCost > 0 {
		defaults.MaxCost = limits.MaxCost
	}
	return defaults
}
