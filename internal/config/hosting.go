package config

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// HostingInstance is another hosted instance the sign-in page links to.
type HostingInstance struct {
	Region string `json:"region"`
	URL    string `json:"url"`
}

var hostingRegionCode = regexp.MustCompile(`^[a-z0-9-]{2,12}$`)

const hostingRegionRule = "2 to 12 lower-case letters, digits or hyphens"

// HostingInstances parses HOSTING_OTHER_INSTANCES, in the order given, and
// checks HOSTING_REGION with it. Never nil without an error.
func (c Config) HostingInstances() ([]HostingInstance, error) {
	if c.HostingRegion != "" && !hostingRegionCode.MatchString(c.HostingRegion) {
		return nil, errors.New("HOSTING_REGION must be empty or " + hostingRegionRule)
	}
	out := []HostingInstance{}
	if strings.TrimSpace(c.HostingOtherInstances) == "" {
		return out, nil
	}
	for _, entry := range strings.Split(c.HostingOtherInstances, ",") {
		code, link, _ := strings.Cut(entry, "=")
		code, link = strings.ToLower(strings.TrimSpace(code)), strings.TrimSpace(link)
		if !hostingRegionCode.MatchString(code) || !httpURL(link) {
			return nil, fmt.Errorf("HOSTING_OTHER_INSTANCES: %q must be code=url, the code %s, the url http:// or https://", entry, hostingRegionRule)
		}
		out = append(out, HostingInstance{Region: code, URL: link})
	}
	return out, nil
}
