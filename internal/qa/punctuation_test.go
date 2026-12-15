package qa

import (
	"context"
	"testing"
)

// punctuationMessage runs the punctuation rule the way the QA service does,
// languages included, and returns its finding's message ("" for none).
func punctuationMessage(t *testing.T, source, target, sourceLang, targetLang string) string {
	t.Helper()
	issues := CheckAllWithParams(context.Background(), CheckAllParams{
		Source:         source,
		Target:         target,
		SourceLanguage: sourceLang,
		TargetLanguage: targetLang,
		Rules:          map[string]string{"punctuation": "error"},
	})
	for _, is := range issues {
		if is.CheckType == "punctuation" {
			if is.Severity != "error" {
				t.Fatalf("severity = %q, want the rule's %q", is.Severity, "error")
			}
			return is.Message
		}
	}
	return ""
}

func TestPunctuation_SameMarkInAnotherScriptIsNoFinding(t *testing.T) {
	cases := []struct {
		name, source, target, sourceLang, targetLang string
	}{
		{"latin full stop", "Hello world.", "Hola mundo.", "en", "es"},
		{"ja full stop", "Save the file.", "ファイルを保存します。", "en", "ja"},
		{"ja half-width full stop", "Done.", "完了｡", "en", "ja-JP"},
		{"ja full-width latin dot", "Version 2.", "バージョン２．", "en", "ja"},
		{"zh question mark", "Are you sure?", "你确定吗？", "en", "zh-CN"},
		{"zh exclamation mark", "Warning!", "警告！", "en", "zh-Hans"},
		{"ja colon", "Note:", "注意：", "en", "ja"},
		{"zh semicolon", "First item;", "第一项；", "en", "zh"},
		{"ja source, latin target", "保存しました。", "Saved.", "ja", "en"},
		{"ellipsis character for three dots", "Wait...", "Espera…", "en", "es"},
		{"three dots for ellipsis character", "Wait…", "Espera...", "en", "es"},
		{"zh double ellipsis", "Loading...", "加载中……", "en", "zh"},
		{"armenian full stop", "Hello.", "Բարեւ։", "en", "hy"},
		{"armenian full stop ends a question", "Who is he?", "Ո՞վ է նա։", "en", "hy"},
		{"armenian full stop ends an exclamation", "How beautiful!", "Ինչ գեղեցի՜կ է։", "en", "hy"},
		{"armenian source question", "Ո՞վ է նա։", "Who is he?", "hy", "en"},
		{"ja full stop ends a question", "What is this?", "これは何ですか。", "en", "ja"},
		{"ja full stop ends an exclamation", "Thank you!", "ありがとうございます。", "en", "ja"},
		{"ja half-width full stop ends a question", "Is it done?", "完了しましたか｡", "en", "ja-JP"},
		{"ja source question", "これは何ですか。", "What is this?", "ja", "en"},
		{"hindi danda", "Hello.", "नमस्ते।", "en", "hi"},
		{"bengali danda", "Thank you.", "ধন্যবাদ।", "en", "bn"},
		{"double danda", "End of verse.", "श्लोकः॥", "en", "sa"},
		{"amharic full stop", "Thank you.", "አመሰግናለሁ።", "en", "am"},
		{"amharic question mark", "How are you?", "እንዴት ነህ፧", "en", "am"},
		{"amharic semicolon", "First item;", "የመጀመሪያው ንጥል፤", "en", "am"},
		{"amharic colon", "Note:", "ማስታወሻ፥", "en", "am"},
		{"amharic preface colon", "Note:", "ማስታወሻ፦", "en", "am"},
		{"khmer full stop", "Thank you.", "អរគុណ។", "en", "km"},
		{"khmer end of section", "The end.", "ចប់៕", "en", "km"},
		{"khmer colon", "Note:", "ចំណាំ៖", "en", "km"},
		{"burmese full stop", "Thank you.", "ကျေးဇူးတင်ပါတယ်။", "en", "my"},
		{"burmese full stop ends a question", "How are you?", "နေကောင်းလား။", "en", "my"},
		{"burmese source question", "နေကောင်းလား။", "How are you?", "my", "en"},
		{"arabic question mark", "Are you sure?", "هل أنت متأكد؟", "en", "ar"},
		{"arabic semicolon", "First item;", "البند الأول؛", "en", "ar"},
		{"urdu full stop", "Thank you.", "شکریہ۔", "en", "ur"},
		{"greek target ; is a question mark", "What is it?", "Τι είναι;", "en", "el"},
		{"greek source ; is a question mark", "Τι είναι;", "What is it?", "el-GR", "en"},
		{"greek question mark character", "What is it?", "Τι είναι\u037e", "en", "el"},
		{"thai drops the full stop", "Hello.", "สวัสดี", "en", "th"},
		{"thai drops the exclamation mark", "Great!", "ยอดเยี่ยม", "en", "th-TH"},
		{"thai drops the question mark", "Ready?", "พร้อมไหม", "en", "th"},
		{"lao drops the full stop", "Thank you.", "ຂອບໃຈ", "en", "lo"},
		{"thai source has no full stop", "สวัสดี", "Hello.", "th", "en"},
		{"thai source has no question mark", "พร้อมไหม", "Ready?", "th-TH", "en"},
		{"lao source has no full stop", "ຂອບໃຈ", "Thank you.", "lo", "en"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if msg := punctuationMessage(t, tc.source, tc.target, tc.sourceLang, tc.targetLang); msg != "" {
				t.Fatalf("want no finding, got %q", msg)
			}
		})
	}
}

func TestPunctuation_DifferentMarkIsStillAFinding(t *testing.T) {
	cases := []struct {
		name, source, target, sourceLang, targetLang, want string
	}{
		{"latin missing full stop", "Hello world.", "Hola mundo", "en", "es",
			`Punctuation mismatch — missing trailing "."`},
		{"ja missing full stop", "Save the file.", "ファイルを保存します", "en", "ja",
			`Punctuation mismatch — missing trailing "."`},
		{"ja exclamation for full stop", "Hello.", "こんにちは！", "en", "ja",
			`Punctuation mismatch — trailing punctuation: source "." vs target "！"`},
		{"ja added full stop", "Hello", "こんにちは。", "en", "ja",
			`Punctuation mismatch — unexpected trailing "。"`},
		{"zh question mark for full stop", "Saved.", "已保存？", "en", "zh",
			`Punctuation mismatch — trailing punctuation: source "." vs target "？"`},
		{"zh full stop does not end a question", "Are you sure?", "你确定吗。", "en", "zh",
			`Punctuation mismatch — trailing punctuation: source "?" vs target "。"`},
		{"ja full stop is not a colon", "Note:", "注意。", "en", "ja",
			`Punctuation mismatch — trailing punctuation: source ":" vs target "。"`},
		{"danda does not end a question", "Are you OK?", "क्या आप ठीक हैं।", "en", "hi",
			`Punctuation mismatch — trailing punctuation: source "?" vs target "।"`},
		{"amharic full stop is not a question mark", "How are you?", "እንዴት ነህ።", "en", "am",
			`Punctuation mismatch — trailing punctuation: source "?" vs target "።"`},
		{"burmese full stop is not a colon", "Note:", "မှတ်ချက်။", "en", "my",
			`Punctuation mismatch — trailing punctuation: source ":" vs target "။"`},
		{"ja question mark for full stop", "Saved.", "保存しました？", "en", "ja",
			`Punctuation mismatch — trailing punctuation: source "." vs target "？"`},
		{"ellipsis for full stop", "Wait.", "Espera…", "en", "es",
			`Punctuation mismatch — trailing punctuation: source "." vs target "…"`},
		// The message names the last character as written: a finding's
		// message is its ignore key, so "..." reads ".".
		{"three dots dropped", "Wait...", "Espera", "en", "es",
			`Punctuation mismatch — missing trailing "."`},
		{"three dots added", "Wait", "Espera...", "en", "es",
			`Punctuation mismatch — unexpected trailing "."`},
		{"greek ; added", "What", "Τι;", "en", "el",
			`Punctuation mismatch — unexpected trailing ";"`},
		{"three dots for exclamation mark", "Wait...", "Espera!", "en", "es",
			`Punctuation mismatch — trailing punctuation: source "." vs target "!"`},
		// One character, two meanings: the message says which is which.
		{"three dots for full stop", "Loading...", "Chargement.", "en", "fr",
			`Punctuation mismatch — trailing punctuation: source "..." vs target "."`},
		{"full stop for three dots", "Wait.", "Espera...", "en", "es",
			`Punctuation mismatch — trailing punctuation: source "." vs target "..."`},
		{"semicolon into greek", "Use these options;", "Χρησιμοποιήστε αυτές τις επιλογές;", "en", "el",
			`Punctuation mismatch — trailing punctuation: source ";" vs target "; (Greek question mark)"`},
		// A mark that looks like another, or a CJK mark against three dots,
		// is named by what it means.
		{"three dots for a ja full stop", "Loading...", "読み込み中。", "en", "ja",
			`Punctuation mismatch — trailing punctuation: source "..." vs target "。"`},
		{"ja full stop for three dots", "読み込み中。", "Loading...", "ja", "en",
			`Punctuation mismatch — trailing punctuation: source "。" vs target "..."`},
		{"semicolon for the greek question mark character", "Use these options;", "Χρησιμοποιήστε αυτές τις επιλογές\u037e", "en", "el",
			`Punctuation mismatch — trailing punctuation: source ";" vs target "; (Greek question mark)"`},
		{"armenian full stop is not a colon", "Note:", "Նշում։", "en", "hy",
			`Punctuation mismatch — trailing punctuation: source ":" vs target "։ (Armenian full stop)"`},
		{"armenian full stop dropped", "Ո՞վ է նա։", "Who is he", "hy", "en",
			`Punctuation mismatch — missing trailing "։ (Armenian full stop)"`},
		{"greek question mark character added", "What", "Τι\u037e", "en", "el",
			`Punctuation mismatch — unexpected trailing "; (Greek question mark)"`},
		{"; outside greek stays a semicolon", "What is it?", "Was ist das;", "en", "de",
			`Punctuation mismatch — trailing punctuation: source "?" vs target ";"`},
		{"thai still keeps a colon", "Note:", "หมายเหตุ", "en", "th",
			`Punctuation mismatch — missing trailing ":"`},
		{"thai added full stop", "Hello", "สวัสดี.", "en", "th",
			`Punctuation mismatch — unexpected trailing "."`},
		{"no mark dropped outside thai and lao", "Hello.", "안녕하세요", "en", "ko",
			`Punctuation mismatch — missing trailing "."`},
		{"missing leading bullet", "• Save.", "保存。", "en", "ja",
			`Punctuation mismatch — missing leading "•"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := punctuationMessage(t, tc.source, tc.target, tc.sourceLang, tc.targetLang); got != tc.want {
				t.Fatalf("message = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestPunctuation_QuoteIsNotAnEndMark(t *testing.T) {
	cases := []struct {
		name, source, target, sourceLang, targetLang string
	}{
		{"quote after no mark", "Click Save", "Haga clic en 'Guardar'", "en", "es"},
		{"quotes on both sides", `"Save."`, "「保存。」", "en", "ja"},
		{"curly quotes", "Click ‘Save’", "Klicken Sie auf „Speichern“", "en", "de"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if msg := punctuationMessage(t, tc.source, tc.target, tc.sourceLang, tc.targetLang); msg != "" {
				t.Fatalf("want no finding, got %q", msg)
			}
		})
	}
}
