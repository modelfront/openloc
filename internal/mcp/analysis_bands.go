package mcp

import "openloc/internal/analysisbands"

// analysisBandsPatch turns a tool's analysis band inputs into the service's
// tri-state: own bands and weights, following the organization again, or
// neither.
func analysisBandsPatch(setup *analysisbands.Setup, followOrg bool) (analysisbands.Patch, error) {
	if followOrg {
		if setup != nil {
			return analysisbands.Patch{}, invalidf("analysis_bands and analysis_bands_follow_org cannot both be set")
		}
		return analysisbands.Patch{Set: true}, nil
	}
	if setup == nil {
		return analysisbands.Patch{}, nil
	}
	if err := setup.Validate(); err != nil {
		return analysisbands.Patch{}, invalidf("%s", err.Error())
	}
	return analysisbands.Patch{Set: true, Setup: setup}, nil
}
