package job_test

// Each job names the file configuration its file was read with
// (file_configuration), from the snapshot stored at upload: the Files tab
// shows it under the file's name. A file read before configurations existed
// names none. Two files with different names are checked, so a field that
// repeats one value fails.

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

func TestIntegrationJobNamesFileConfiguration(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "JobFileConfig")
	user := testutil.SeedUser(t, q, tenant.ID, "u@job-file-config.test", "pass")
	project := testutil.SeedProject(t, q, tenant.ID, "File configuration jobs", "en", []string{"fr"})

	want := map[int64]string{}
	for i, name := range []string{"Java properties", "Plain text strings", ""} {
		var snapshot []byte
		if name != "" {
			snapshot = []byte(fmt.Sprintf(`{"id": %d, "name": %q, "format": "txt", "builtin": false, "options": {}}`, 100+i, name))
		}
		f, err := q.CreateFile(context.Background(), db.CreateFileParams{
			ProjectID: project.ID, Name: fmt.Sprintf("messages-%d.properties", i), Format: db.FileFormatTxt,
			StoragePath: fmt.Sprintf("test/messages-%d.properties", i), FilterProfile: snapshot,
		})
		if err != nil {
			t.Fatal(err)
		}
		want[testutil.SeedJob(t, q, f.ID, "fr").ID] = name
	}

	type jobBody struct {
		ID                int64   `json:"id"`
		FileConfiguration *string `json:"file_configuration"`
	}
	check := func(t *testing.T, where string, j jobBody) {
		t.Helper()
		got := ""
		if j.FileConfiguration != nil {
			got = *j.FileConfiguration
		}
		if got != want[j.ID] || (want[j.ID] == "") != (j.FileConfiguration == nil) {
			t.Errorf("%s: job %d file_configuration = %v, want %q", where, j.ID, j.FileConfiguration, want[j.ID])
		}
	}

	t.Run("get", func(t *testing.T) {
		for id := range want {
			rec := testutil.DoRequest(t, router, "GET", fmt.Sprintf("/api/jobs/%d", id), nil, user.ID, tenant.ID)
			testutil.AssertStatus(t, rec, http.StatusOK)
			var resp struct {
				Data jobBody `json:"data"`
			}
			testutil.DecodeJSON(t, rec, &resp)
			check(t, "GET /api/jobs/{id}", resp.Data)
		}
	})

	t.Run("list", func(t *testing.T) {
		ids := make([]string, 0, len(want))
		for id := range want {
			ids = append(ids, strconv.FormatInt(id, 10))
		}
		all := fmt.Sprintf("/api/projects/%d/jobs", project.ID)
		// With ids, the project page's poll of running jobs: a query of its own.
		for _, path := range []string{all, all + "?ids=" + strings.Join(ids, ",")} {
			rec := testutil.DoRequest(t, router, "GET", path, nil, user.ID, tenant.ID)
			testutil.AssertStatus(t, rec, http.StatusOK)
			var resp struct {
				Data []jobBody `json:"data"`
			}
			testutil.DecodeJSON(t, rec, &resp)
			if len(resp.Data) != len(want) {
				t.Fatalf("%s: listed %d jobs, want %d", path, len(resp.Data), len(want))
			}
			for _, j := range resp.Data {
				check(t, path, j)
			}
		}
	})
}
