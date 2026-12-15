package main

import (
	"context"
	"fmt"
	"log"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/auth"
	"openloc/internal/database"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/ptr"
	"openloc/internal/settings"
	"openloc/internal/terminology"
)

// The word boundary demos: glossary terms in Japanese, Chinese and Thai, used
// in running text without spaces, for checking the editor's term marks, F8,
// the sidebar lookup and QA. One project goes from English into the three
// languages; the other from Japanese into English.
//
// Things to see: ウィンドウ is found inside a sentence with no spaces; the
// forbidden 窓 is flagged in 窓を開いて but not inside 窓口; 计算机 is found
// although the dictionary splits it into two words; the ja→en sidebar lists
// ウィンドウ and ファイル for their sentences.

type wordsegDemoSegment struct {
	source  string
	targets map[string]string // by target language; "" leaves the row empty
}

type wordsegDemo struct {
	project  string
	termBase string
	source   string
	targets  []string
	concepts []terminology.ConceptInput
	segments []wordsegDemoSegment
}

func wordsegDemoTerm(lang, text, status string) terminology.ConceptTermInput {
	return terminology.ConceptTermInput{Language: lang, Text: text, Status: status}
}

var wordsegDemos = []wordsegDemo{
	{
		project:  "Word boundaries demo — English to Japanese, Chinese and Thai",
		termBase: "UI terms (en→ja, zh, th)",
		source:   "en",
		targets:  []string{"ja", "zh", "th"},
		concepts: []terminology.ConceptInput{
			{Terms: []terminology.ConceptTermInput{
				wordsegDemoTerm("en", "window", "approved"),
				wordsegDemoTerm("ja", "ウィンドウ", "approved"), wordsegDemoTerm("ja", "窓", "forbidden"),
				wordsegDemoTerm("zh", "窗口", "approved"), wordsegDemoTerm("th", "หน้าต่าง", "approved"),
			}},
			{Terms: []terminology.ConceptTermInput{
				wordsegDemoTerm("en", "computer", "approved"), wordsegDemoTerm("ja", "コンピューター", "approved"),
				wordsegDemoTerm("zh", "计算机", "approved"), wordsegDemoTerm("th", "คอมพิวเตอร์", "approved"),
			}},
			{Terms: []terminology.ConceptTermInput{
				wordsegDemoTerm("en", "file", "approved"), wordsegDemoTerm("ja", "ファイル", "approved"),
				wordsegDemoTerm("zh", "文件", "approved"), wordsegDemoTerm("th", "ไฟล์", "approved"),
			}},
		},
		segments: []wordsegDemoSegment{
			{"Click here to open a new window.", map[string]string{
				"ja": "ここをクリックして新しいウィンドウを開く。", "zh": "请点击这里打开新窗口。", "th": "คลิกที่นี่เพื่อเปิดหน้าต่างใหม่"}},
			{"Restart your computer.", map[string]string{
				"ja": "コンピューターを再起動してください。", "zh": "请重新启动计算机。", "th": "รีสตาร์ทคอมพิวเตอร์ของคุณ"}},
			{"Save the file before you close the window.", map[string]string{
				"ja": "ウィンドウを閉じる前にファイルを保存してください。", "zh": "关闭窗口前请保存文件。", "th": "บันทึกไฟล์ก่อนปิดหน้าต่าง"}},
			// ja uses the forbidden 窓, zh a different word (窗户); th is empty, for F8.
			{"Open the window.", map[string]string{"ja": "窓を開いてください。", "zh": "打开窗户。", "th": ""}},
			// No term in the source; 窓口 holds 窓 but is another word.
			{"Go to the service counter.", map[string]string{
				"ja": "窓口に行ってください。", "zh": "请前往服务台。", "th": "กรุณาไปที่เคาน์เตอร์บริการ"}},
		},
	},
	{
		project:  "Word boundaries demo — Japanese to English",
		termBase: "UI terms (ja→en)",
		source:   "ja",
		targets:  []string{"en"},
		concepts: []terminology.ConceptInput{
			{Terms: []terminology.ConceptTermInput{wordsegDemoTerm("ja", "ウィンドウ", "approved"), wordsegDemoTerm("en", "window", "approved")}},
			{Terms: []terminology.ConceptTermInput{wordsegDemoTerm("ja", "ファイル", "approved"), wordsegDemoTerm("en", "file", "approved")}},
			{Terms: []terminology.ConceptTermInput{wordsegDemoTerm("ja", "窓口", "approved"), wordsegDemoTerm("en", "service counter", "approved")}},
		},
		segments: []wordsegDemoSegment{
			{"ここをクリックして新しいウィンドウを開く。", map[string]string{"en": "Click here to open a new window."}},
			// The translation lacks the approved "file": QA flags it.
			{"ファイルを保存してください。", map[string]string{"en": "Please save the document."}},
			{"窓口に行ってください。", map[string]string{"en": ""}},
		},
	},
}

// healWordsegDemo creates each word boundary demo in the main org unless a
// project by its name is already there, each in one transaction.
func healWordsegDemo(ctx context.Context, q *db.Queries, pool *pgxpool.Pool, tenantID, userID int64) {
	for _, demo := range wordsegDemos {
		if p, ok := findProjectByName(ctx, q, tenantID, demo.project); ok {
			log.Printf("✓ %s already present (project %d)", demo.project, p.ID)
			continue
		}
		var projectID int64
		err := database.InTx(ctx, pool, func(tx pgx.Tx, _ db.Querier) error {
			id, err := createWordsegDemo(ctx, q.WithTx(tx), tx, tenantID, userID, demo)
			projectID = id
			return err
		})
		if err != nil {
			log.Printf("⚠ %s not created: %v", demo.project, err)
			continue
		}
		log.Printf("✓ %s created (project %d)", demo.project, projectID)
	}
}

func createWordsegDemo(ctx context.Context, q *db.Queries, tx pgx.Tx, tenantID, userID int64, demo wordsegDemo) (int64, error) {
	base, err := q.CreateTermBase(ctx, db.CreateTermBaseParams{
		TenantID: tenantID, Name: demo.termBase, SourceLanguage: demo.source,
		Description: "Terms used in text written without spaces", CreatedBy: auth.UserIDPtr(userID),
	})
	if err != nil {
		return 0, fmt.Errorf("create term base: %w", err)
	}
	for _, ci := range demo.concepts {
		if _, err := terminology.CreateConcept(ctx, q, base, ci, nil); err != nil {
			return 0, fmt.Errorf("create concept: %w", err)
		}
	}
	if err := q.SyncTermBaseTargetLanguages(ctx, base.ID); err != nil {
		return 0, fmt.Errorf("sync term base languages: %w", err)
	}

	qaProfile, err := q.CreateQAProfile(ctx, db.CreateQAProfileParams{
		TenantID: tenantID, Name: demo.project, Description: "Terminology and forbidden terms",
	})
	if err != nil {
		return 0, fmt.Errorf("create QA profile: %w", err)
	}
	for _, checkType := range []string{"terminology", "forbidden_terms"} {
		if _, err := q.UpsertQARule(ctx, db.UpsertQARuleParams{
			ProfileID: qaProfile.ID, CheckType: checkType, Enabled: true, Severity: "error", Config: []byte(`{}`),
		}); err != nil {
			return 0, fmt.Errorf("create QA rule %s: %w", checkType, err)
		}
	}
	profile, err := settings.CreateProfileFor(ctx, q, db.CreateSettingsProfileParams{
		TenantID: tenantID, FuzzyThreshold: 0.75, QaProfileID: ptr.To(qaProfile.ID),
	}, demo.source)
	if err != nil {
		return 0, fmt.Errorf("create settings profile: %w", err)
	}
	for _, target := range demo.targets {
		if _, err := q.CreateSettingsTermAssignment(ctx, db.CreateSettingsTermAssignmentParams{
			SettingsProfileID: profile.ID, TermBaseID: base.ID,
			SourceLanguage: demo.source, TargetLanguage: target, Mode: "read_write", Priority: 1,
		}); err != nil {
			return 0, fmt.Errorf("assign term base for %s: %w", target, err)
		}
	}
	if err := settings.CreateDefaultWorkflowSteps(ctx, q, tenantID, profile.ID); err != nil {
		return 0, fmt.Errorf("create workflow steps: %w", err)
	}
	steps, err := q.ListSettingsWorkflowSteps(ctx, profile.ID)
	if err != nil || len(steps) == 0 {
		return 0, fmt.Errorf("list workflow steps (%d): %v", len(steps), err)
	}
	project, err := q.CreateProject(ctx, db.CreateProjectParams{
		Name: demo.project, SourceLanguage: demo.source, TargetLanguages: demo.targets,
		TenantID: tenantID, SettingsProfileID: profile.ID,
		Status: db.ProjectStatusInProgress, CreatedBy: auth.UserIDPtr(userID),
	})
	if err != nil {
		return 0, fmt.Errorf("create project: %w", err)
	}
	fileID, err := createDemoFile(ctx, q, project.ID, "ui-strings.txt", db.FileFormatTxt,
		fmt.Sprintf("seed/wordseg-demo-%d.txt", project.ID), len(demo.segments))
	if err != nil {
		return 0, err
	}
	words := 0
	for pos, s := range demo.segments {
		segID, wc, err := insertDemoSegment(ctx, tx, fileID, pos, s.source)
		if err != nil {
			return 0, err
		}
		words += wc
		for _, target := range demo.targets {
			tr, err := q.CreateTranslation(ctx, db.CreateTranslationParams{
				SegmentID: segID, TargetLanguage: target, Status: db.TranslationStatusNeedsReview,
			})
			if err != nil {
				return 0, fmt.Errorf("insert %s translation: %w", target, err)
			}
			if text := s.targets[target]; text != "" {
				if _, err := q.UpdateTranslationHuman(ctx, db.UpdateTranslationHumanParams{ID: tr.ID, HumanText: ptr.To(text)}); err != nil {
					return 0, fmt.Errorf("set %s target: %w", target, err)
				}
			}
		}
	}
	for _, target := range demo.targets {
		job, err := q.CreateJob(ctx, db.CreateJobParams{FileID: fileID, TargetLanguage: target, WordCount: int32(words)})
		if err != nil {
			return 0, fmt.Errorf("create %s job: %w", target, err)
		}
		if _, err := startDemoJob(ctx, q, job.ID, steps, userID); err != nil {
			return 0, err
		}
	}
	return project.ID, nil
}
