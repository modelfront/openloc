package about

// Info is what the About page shows about this instance of the app.
type Info struct {
	// Version is the server's VERSION, the commit hash it was built from.
	Version string `json:"version"`
	// ReleaseVersion is RELEASE_VERSION (v0.2.0); empty when unset.
	ReleaseVersion string `json:"release_version"`
	// SDKLevel is extsdk.Level: an integration built with a higher level
	// needs a newer OpenLoc.
	SDKLevel int `json:"sdk_level"`
	// HostName is who runs this instance (HOST_NAME); empty for self-hosted.
	HostName string `json:"host_name"`
	// HostURL links HostName; empty for no link.
	HostURL string `json:"host_url"`
	// AppStoreConnected: the server has a Store connection.
	AppStoreConnected bool `json:"app_store_connected"`
	// AppStoreURL is the store's address while connected, else empty.
	AppStoreURL string `json:"app_store_url"`
	// TrackerConnected: members may report issues to the tracker now.
	TrackerConnected bool `json:"tracker_connected"`
	// TrackerURL is the tracker's address while connected, else empty.
	TrackerURL string `json:"tracker_url"`
}
