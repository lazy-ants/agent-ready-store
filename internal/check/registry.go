package check

// registry lists the checks in the order they appear in reports.
func registry() []Check {
	return []Check{
		RobotsTxt,
		AIAccess,
		AITrainingPolicy,
		Sitemap,
		LLMSTxt,
		ProductData,
		PageMetadata,
		Policies,
		Transport,
		CatalogHints,
		PlatformInfo,
	}
}
