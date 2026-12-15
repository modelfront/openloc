package testutil

import "bytes"

// PNG is a file the image sniffer accepts as a PNG, different for each seed.
func PNG(seed string) []byte {
	return append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte("png "+seed+" "), 16)...)
}
