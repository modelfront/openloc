package trackerapi

import (
	"encoding/base64"
	"encoding/json"
	"flag"
	"os"
	"testing"
	"time"
)

var update = flag.Bool("update", false, "rewrite testdata/contract.json")

// The tracker (its own repository) answers this contract. testdata/contract.json
// pins its wire format: the paths, codes, form fields, messages and every JSON
// name. The tracker keeps an identical file in a test of its own; a change to
// the API changes it in both, or one side's test fails.
func TestContract(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	s, id, option := "x", int64(7), 1
	actor, err := Actor{Org: ActorOrg{ID: 1, Name: "Acme"},
		User: ActorUser{ID: 11, Name: "Ann", Email: "ann@acme.example", Role: "owner"}}.Encode()
	if err != nil {
		t.Fatal(err)
	}
	snapshot := map[string]any{
		"prefix": Prefix,
		"paths": []string{PathStatus, PathIssues, PathIssuesCheck, PathIssuesCount, PathEmbedPasses, PathEvents,
			IssuePath(3), CommentsPath(3), ConfirmPath(3), ReopenPath(3), AnswersPath(3, 5), OrgPath(1), UserPath(11), MemberPath(1, 11)},
		"actor_header": ActorHeader,
		"actor":        actor,
		"roles":        Roles,
		"errors": []string{ErrKeyMissing, ErrKeyInvalid, ErrKeyExpired, ErrRevoked, ErrNotConfigured,
			ErrActorInvalid, ErrInstanceRefused, ErrSessionExpired, ErrTeamRefused},
		"form_fields": []string{FieldKind, FieldSeverity, FieldReportedPriority, FieldAreas, FieldTitle, FieldDescription, FieldContext,
			FieldTrail, FieldRecording, FieldFiles, FieldVerification, FieldVerificationNote,
			FieldVerificationTokenID, FieldBody, FieldReplyTo},
		"limits":        []int{MaxFiles, MaxFileSize},
		"via_assistant": ViaAssistant,
		"query": []string{QueryStatus, QueryKind, QueryArea, QuerySeverity, QueryText, QuerySort, QueryCursor,
			QueryLimit, QueryAfter, QueryPaletteAnchors, QueryView},
		"views":       []string{ViewTeam},
		"messages":    []string{MessageReady, MessageReport, MessageRoute, MessageResize, MessageExpired},
		"themes":      []string{ThemeLight, ThemeDark},
		"event_kinds": []string{EventIssueUpdated, EventIssueResolved},
		"error":       ErrorBody{},
		"status":      Status{},
		"check":       Check{},
		"update":      Update{Kind: &s, Severity: &s, ReportedPriority: &s, Areas: &[]string{s}, Title: &s, Description: &s},
		"page":        Page[IssueView]{Data: []IssueView{}},
		"count":       Count{},
		// Every optional field set, so each wire name is pinned.
		"issue": Data[IssueDetail]{Data: IssueDetail{
			Issue: IssueView{Severity: &s, ReportedPriority: &s, Context: json.RawMessage(`{}`), Attachments: []AttachmentView{{}},
				CreatedAt: at, UpdatedAt: at, ResolvedAt: &at, ConfirmedAt: &at, Assignee: &AssigneeView{},
				DuplicateOf: &IssueRef{Title: s}, ReporterName: s, ReporterEmail: s},
			Comments: []CommentView{{AuthorID: &id, Body: &s, Status: &s, Internal: true, ReplyToID: &id,
				AnswersTo: &id, Questions: &QuestionsView{Intro: s, AnsweredBy: s,
					AnsweredSide: s, AnsweredAt: &at, Extra: s,
					Items: []QuestionView{{Text: s, Options: []string{s}, Answer: &AnswerView{Text: s, Other: true}}}},
				Change: &ChangeView{From: &s, To: &s}, CreatedAt: at, Attachments: []AttachmentView{},
				Edit: &EditView{TitleFrom: &s, TitleTo: &s, DescriptionFrom: &s, DescriptionTo: &s, TextsRemoved: true}}},
		}},
		"embed_pass_request": EmbedPassRequest{IssueID: 1, Theme: ThemeDark, Palette: s, Team: true},
		"embed_pass":         Data[EmbedPass]{Data: EmbedPass{ExpiresAt: at}},
		"events":             Events{Data: []Event{{Payload: json.RawMessage(`{}`), CreatedAt: at}}},
		"event_payload":      EventPayload{CreatedAt: at, Status: s, StatusValue: s, Reason: s},
		"member_role":        MemberRole{},
		"answers":            Answers{Answers: []Answer{{Option: &option}, {Other: s}}, Extra: s},
	}
	got, err := json.MarshalIndent(snapshot, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	if *update {
		if err := os.WriteFile("testdata/contract.json", got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile("testdata/contract.json")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Fatalf("the tracker API changed; change it in the tracker repository too, then run go test -update and copy testdata/contract.json there.\ngot:\n%s", got)
	}
}

// The actor header the tracker reads: unpadded base64url of the JSON.
func TestActorEncode(t *testing.T) {
	a := Actor{Org: ActorOrg{ID: 1, Name: "Acme"}, User: ActorUser{ID: 11, Name: "Ann", Email: "ann@acme.example", Role: "linguist"}}
	enc, err := a.Encode()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := base64.RawURLEncoding.DecodeString(enc)
	if err != nil {
		t.Fatalf("not unpadded base64url: %v", err)
	}
	want := `{"org":{"id":1,"name":"Acme"},"user":{"id":11,"name":"Ann","email":"ann@acme.example","role":"linguist"}}`
	if string(raw) != want {
		t.Fatalf("actor = %s, want %s", raw, want)
	}
}
