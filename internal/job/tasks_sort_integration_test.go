package job_test

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// sortSeed is one seeded task and the values the Tasks list sorts it by.
type sortSeed struct {
	id                int64
	project           string
	deadline          *time.Time
	words             int32
	translated, total *int32
}

func i32(v int32) *int32 { return &v }

// expectedTaskOrder is the order of seeds for a sort parameter, built from the
// seeds alone: the key in its direction, then the newest job first. A task
// without a deadline is last both ways; one without a segment count sorts
// below 0 %.
func expectedTaskOrder(seeds []sortSeed, param string) []int64 {
	key, desc := strings.TrimPrefix(param, "-"), strings.HasPrefix(param, "-")
	progress := func(s sortSeed) float64 {
		if s.total == nil || *s.total == 0 {
			return -1
		}
		done := int32(0)
		if s.translated != nil {
			done = *s.translated
		}
		return float64(done) / float64(*s.total)
	}
	cmp := func(a, b sortSeed) int {
		switch key {
		case "deadline":
			if a.deadline == nil || b.deadline == nil {
				return 0 // the no-deadline group is placed before cmp runs
			}
			return a.deadline.Compare(*b.deadline)
		case "project":
			return strings.Compare(strings.ToLower(a.project), strings.ToLower(b.project))
		case "words":
			return int(a.words) - int(b.words)
		case "progress":
			pa, pb := progress(a), progress(b)
			switch {
			case pa < pb:
				return -1
			case pa > pb:
				return 1
			}
			return 0
		case "job":
			return int(a.id - b.id)
		}
		panic("unknown key " + key)
	}
	out := slices.Clone(seeds)
	sort.SliceStable(out, func(i, j int) bool {
		if key == "deadline" && (out[i].deadline == nil) != (out[j].deadline == nil) {
			return out[j].deadline == nil // no deadline last both ways
		}
		c := cmp(out[i], out[j])
		if desc {
			c = -c
		}
		if c != 0 {
			return c < 0
		}
		return out[i].id > out[j].id
	})
	ids := make([]int64, len(out))
	for i, s := range out {
		ids[i] = s.id
	}
	return ids
}

// TestTasksSort: every sort key, both ways, gives the order built from the
// seeds, on one page and paged two rows at a time.
func TestTasksSort(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	ctx := context.Background()

	tenant := testutil.SeedTenant(t, q, "SortCorp")
	owner := testutil.SeedUser(t, q, tenant.ID, "owner@test.com", "pass")
	langs := []string{"de", "fr", "it", "es", "pt", "nl", "ja"}
	soon := time.Now().Add(24 * time.Hour).Truncate(time.Microsecond)
	later := soon.Add(time.Hour)

	files := map[string]int64{}
	profiles := map[string]int64{}
	for _, name := range []string{"beta", "Alpha", "Gamma"} {
		p := testutil.SeedProject(t, q, tenant.ID, name, "en", langs)
		files[name] = testutil.SeedFile(t, q, p.ID, name+".txt", db.FileFormatJsonI18n).ID
		profiles[name] = p.SettingsProfileID
	}

	// Ties on every key, so the newest-job tie-breaker is exercised too.
	seeds := []sortSeed{
		{project: "beta", deadline: &soon, words: 500, translated: i32(5), total: i32(10)},
		{project: "Alpha", deadline: nil, words: 120, translated: nil, total: nil},
		{project: "Gamma", deadline: &later, words: 500, translated: i32(10), total: i32(10)},
		{project: "Alpha", deadline: &soon, words: 3000, translated: i32(0), total: i32(40)},
		{project: "beta", deadline: nil, words: 80, translated: i32(1), total: i32(3)},
		{project: "Gamma", deadline: &soon, words: 120, translated: i32(2), total: i32(4)},
		{project: "Alpha", deadline: &later, words: 999, translated: i32(1), total: i32(0)},
	}
	for i := range seeds {
		s := &seeds[i]
		s.id = seedTask(t, pool, q, profiles[s.project], files[s.project], langs[i], owner.ID, "Translation", s.deadline)
		if _, err := pool.Exec(ctx, `UPDATE jobs SET word_count = $1, translated_count = $2, total_count = $3 WHERE id = $4`,
			s.words, s.translated, s.total, s.id); err != nil {
			t.Fatalf("set counts: %v", err)
		}
	}

	params := []string{"", "deadline", "-deadline", "project", "-project", "words", "-words", "progress", "-progress", "job", "-job"}
	for _, param := range params {
		t.Run("sort="+param, func(t *testing.T) {
			want := expectedTaskOrder(seeds, map[string]string{"": "deadline"}[param]+param)
			one := getTasks(t, router, owner.ID, tenant.ID, "owner", url.Values{"sort": {param}, "limit": {"100"}})
			if got := one.jobIDs(); !slices.Equal(got, want) {
				t.Errorf("one page = %v, want %v", got, want)
			}
			var got []int64
			cursor := ""
			for pages := 0; ; pages++ {
				if pages > len(seeds) {
					t.Fatal("pagination did not terminate")
				}
				v := url.Values{"sort": {param}, "limit": {"2"}}
				if cursor != "" {
					v.Set("cursor", cursor)
				}
				page := getTasks(t, router, owner.ID, tenant.ID, "owner", v)
				got = append(got, page.jobIDs()...)
				if !page.HasMore {
					break
				}
				cursor = page.Cursor
			}
			if !slices.Equal(got, want) {
				t.Errorf("paged = %v, want %v", got, want)
			}
		})
	}

	t.Run("bad sorts and foreign cursors are refused", func(t *testing.T) {
		first := getTasks(t, router, owner.ID, tenant.ID, "owner", url.Values{"sort": {"words"}, "limit": {"2"}})
		if first.Cursor == "" {
			t.Fatal("no cursor to reuse")
		}
		for _, qs := range []url.Values{
			{"sort": {"title"}},
			{"sort": {"words,project"}},
			{"sort": {"-"}},
			{"sort": {"words;DROP TABLE jobs"}},
			{"sort": {"-words"}, "cursor": {first.Cursor}},
		} {
			rec := testutil.DoRequestWithRole(t, router, "GET", "/api/tasks?"+qs.Encode(), nil, owner.ID, tenant.ID, "owner")
			testutil.AssertStatus(t, rec, http.StatusBadRequest)
		}
	})
}
