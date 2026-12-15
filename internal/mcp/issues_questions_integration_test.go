package mcp_test

import (
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"openloc/pkg/trackerapi"
)

type issueQuestionsOut struct {
	Status  string `json:"status"`
	Entries []struct {
		ID        int64  `json:"id"`
		AnswersTo *int64 `json:"answers_to"`
		Questions *struct {
			Open       bool   `json:"open"`
			AnsweredBy string `json:"answered_by"`
			Extra      string `json:"extra"`
			Items      []struct {
				Text          string   `json:"text"`
				Options       []string `json:"options"`
				Answer        string   `json:"answer"`
				AnswerIsOther bool     `json:"answer_is_other"`
			} `json:"items"`
		} `json:"questions"`
	} `json:"entries"`
}

// The support team's questions with answer options show on the issue with
// the id to answer them by, and are answered once, by whoever may reply:
// each answer the text of an option, as a reply button sends it (runs of
// spaces as one), or the user's own words.
func TestIntegrationMCPIssues_AnswerQuestions(t *testing.T) {
	w := newIssueWorld(t)
	entry := w.fake.Ask(w.own.ID,
		trackerapi.QuestionView{Text: "When is it lost?", Options: []string{"After I ignore a finding", "Every time  I confirm"}},
		trackerapi.QuestionView{Text: "Which file type?", Options: []string{"DOCX", "XLIFF"}})
	answers := func(a ...map[string]any) map[string]any {
		return map[string]any{"issue_id": w.own.ID, "entry_id": entry, "answers": a}
	}
	good := answers(map[string]any{"option": "Every time I confirm"}, map[string]any{"other": "An InDesign file"})
	good["extra"] = "Only in one project."
	sent := func() int { return len(w.fake.CallsTo("POST", trackerapi.AnswersPath(w.own.ID, entry))) }

	linguist := connect(t, w.url, writeToken(t, w.fixture, w.tenantA.ID, w.linguistA.ID))
	var asked issueQuestionsOut
	if isErr, text := callTool(t, linguist, "openloc_get_issue", map[string]any{"issue_id": w.own.ID}, &asked); isErr ||
		len(asked.Entries) != 1 || asked.Entries[0].ID != entry || asked.Entries[0].Questions == nil ||
		!asked.Entries[0].Questions.Open || len(asked.Entries[0].Questions.Items) != 2 ||
		asked.Entries[0].Questions.Items[0].Options[1] != "Every time  I confirm" {
		t.Fatalf("the questions do not show as open with their options: %s", text)
	}

	// A read key, a colleague without the issue and another org answer nothing.
	if isErr, _ := callTool(t, connect(t, w.url, w.tokenLingA), "openloc_answer_issue_questions", good, nil); !isErr {
		t.Error("a read key answered")
	}
	peer := connect(t, w.url, writeToken(t, w.fixture, w.tenantA.ID, w.peer.ID))
	ownerB := connect(t, w.url, writeToken(t, w.fixture, w.bTenant.ID, w.ownerB.ID))
	for name, s := range map[string]*sdk.ClientSession{"a colleague linguist": peer, "another org": ownerB} {
		isErr, text := callTool(t, s, "openloc_answer_issue_questions", good, nil)
		if !isErr {
			t.Errorf("%s answered", name)
			continue
		}
		assertOpaqueNotFound(t, text)
	}

	// Answers that do not fit the questions are refused before the tracker
	// is asked to save anything.
	for name, c := range map[string]struct {
		args map[string]any
		want string
	}{
		"an answer missing":   {answers(map[string]any{"option": "Every time I confirm"}), "one answer per question"},
		"not an option":       {answers(map[string]any{"option": "Sometimes"}, map[string]any{"option": "DOCX"}), `"Sometimes" is not an option`},
		"option and other":    {answers(map[string]any{"option": "Every time I confirm", "other": "x"}, map[string]any{"option": "DOCX"}), "either option or other"},
		"neither":             {answers(map[string]any{}, map[string]any{"option": "DOCX"}), "either option or other"},
		"an entry of replies": {map[string]any{"issue_id": w.own.ID, "entry_id": entry + 7, "answers": good["answers"]}, "asks no questions"},
	} {
		if isErr, text := callTool(t, linguist, "openloc_answer_issue_questions", c.args, nil); !isErr || !strings.Contains(text, c.want) {
			t.Errorf("%s: error %v, %q", name, isErr, text)
		}
	}
	if n := sent(); n != 0 {
		t.Fatalf("refused answers reached the tracker %d times", n)
	}

	var done issueQuestionsOut
	if isErr, text := callTool(t, linguist, "openloc_answer_issue_questions", good, &done); isErr {
		t.Fatalf("answer: %s", text)
	}
	if done.Status != "open" || len(done.Entries) != 2 || done.Entries[1].AnswersTo == nil || *done.Entries[1].AnswersTo != entry {
		t.Fatalf("after the answers: status %q, entries %+v", done.Status, done.Entries)
	}
	q := done.Entries[0].Questions
	if q == nil || q.Open || q.AnsweredBy == "" || q.Extra != "Only in one project." ||
		q.Items[0].Answer != "Every time  I confirm" || q.Items[0].AnswerIsOther ||
		q.Items[1].Answer != "An InDesign file" || !q.Items[1].AnswerIsOther {
		t.Fatalf("the answers read back as %+v", q)
	}

	// Once only.
	if isErr, text := callTool(t, linguist, "openloc_answer_issue_questions", good, nil); !isErr || !strings.Contains(text, "already answered") {
		t.Errorf("a second set of answers: error %v, %q", isErr, text)
	}
	if n := sent(); n != 1 {
		t.Errorf("the tracker got %d sets of answers, want 1", n)
	}
}
