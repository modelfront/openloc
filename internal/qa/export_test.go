package qa

// SetReportPageSize sets the HTML report's page size for a test and returns
// the function that puts it back.
func SetReportPageSize(n int) func() {
	old := reportPageSize
	reportPageSize = n
	return func() { reportPageSize = old }
}
