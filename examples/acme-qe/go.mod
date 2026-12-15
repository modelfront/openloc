module example.com/acme-qe

go 1.26.9

require openloc v0.0.0

require github.com/extism/go-pdk v1.1.3 // indirect

// The SDK lives in the OpenLoc source. Point this at your checkout of it.
replace openloc => ../..
