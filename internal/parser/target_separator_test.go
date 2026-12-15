package parser

import "testing"

func TestTargetSeparator(t *testing.T) {
	cases := []struct {
		name, before, after, want string
	}{
		{"two Latin sentences", "Open the file.", "Save it.", " "},
		{"a space already there", "Open the file. ", "Save it.", ""},
		{"Japanese after Japanese", "ファイルを開きます。", "保存します。", ""},
		{"Latin right after a Japanese letter", "日本語", "OK", ""},
		{"Thai after Thai", "เปิดไฟล์", "บันทึก", ""},
		{"Latin after the long-vowel mark", "サーバー", "API", ""},
		{"Korean puts spaces between words", "파일을 엽니다.", "저장합니다.", " "},
	}
	for _, c := range cases {
		if got := TargetSeparator(c.before, c.after); got != c.want {
			t.Errorf("%s: TargetSeparator(%q, %q) = %q, want %q", c.name, c.before, c.after, got, c.want)
		}
	}
}
