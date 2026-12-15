package file

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

// ListFolders asks S3 for the folders directly under a prefix (a "/"
// delimiter) and follows every page: a prune that stopped at the first page
// would skip the orgs listed after it.
func TestStorage_ListFoldersFollowsEveryPage(t *testing.T) {
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		seen = append(seen, q.Get("delimiter")+"|"+q.Get("prefix")+"|"+q.Get("continuation-token"))
		w.Header().Set("Content-Type", "application/xml")
		page := `<CommonPrefixes><Prefix>log/t/1/</Prefix></CommonPrefixes><CommonPrefixes><Prefix>log/t/2/</Prefix></CommonPrefixes>` +
			`<IsTruncated>true</IsTruncated><NextContinuationToken>next</NextContinuationToken>`
		if q.Get("continuation-token") == "next" {
			page = `<CommonPrefixes><Prefix>log/t/3/</Prefix></CommonPrefixes><IsTruncated>false</IsTruncated>`
		}
		fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?><ListBucketResult><Name>b</Name><Prefix>log/t/</Prefix><Delimiter>/</Delimiter>%s</ListBucketResult>`, page)
	}))
	defer srv.Close()

	got, err := NewStorage(srv.URL, "k", "s", "b").ListFolders(context.Background(), "log/t/")
	if err != nil {
		t.Fatalf("ListFolders: %v", err)
	}
	if want := []string{"log/t/1/", "log/t/2/", "log/t/3/"}; !reflect.DeepEqual(got, want) {
		t.Errorf("folders %v, want %v", got, want)
	}
	if want := []string{"/|log/t/|", "/|log/t/|next"}; !reflect.DeepEqual(seen, want) {
		t.Errorf("requests (delimiter|prefix|token) %v, want %v", seen, want)
	}
}
