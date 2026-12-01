package bundle

// Half-translation purity: Chinese prose that keeps English words separated from
// the Han text by a number and spaces is exactly as unreadable as an adjacent
// English word, so the gate must catch it without rejecting units, short codes,
// acronyms, or an original English quotation.

import "testing"

func TestUnglossedLowercaseLatinCatchesDigitSeparatedEnglish(t *testing.T) {
	cases := []struct {
		text string
		want string
	}{
		{"经审阅的承诺总额为 20 million credits。", "million"},
		{"经审阅的承诺总额为 20\u00a0million credits。", "million"},
		{"经审阅的承诺总额为 20million credits。", "million"},
		{"样本在 2025 recorded revenue。", "recorded"},
		{"这段中文已经完全翻译，没有英文残留。", ""},
		{"约 120 km 的河段在 2026 年 Q3 被封闭。", ""},
		{"使用 AI 模型与 5G 网络进行标注。", ""},
		{"分辨率 500 px，体积 20 mb，时延 5 ms。", ""},
		{"摘要算法为 sha-256，格式为 JSON 与 SVG。", ""},
		{"The plan covers 20 million credits.", ""},
		{"经审阅的承诺总额为 47%。", ""},
		{"黑粉（black mass）的出口限制。", ""},
	}
	for _, tc := range cases {
		if got := UnglossedLowercaseLatin(tc.text); got != tc.want {
			t.Errorf("UnglossedLowercaseLatin(%q) = %q, want %q", tc.text, got, tc.want)
		}
	}
}

func TestUnglossedLowercaseLatinKeepsAdjacentWordDetection(t *testing.T) {
	// The pre-existing adjacency rule still fires: a lowercase English word
	// directly touching Han prose is a half translation even without a digit.
	if got := UnglossedLowercaseLatin("中文，black mass 尚未翻译"); got != "black" {
		t.Fatalf("adjacent English word = %q, want black", got)
	}
	if got := UnglossedLowercaseLatin("采用 mRNA 技术与 500 kg 标准。"); got != "" {
		t.Fatalf("legitimate acronym/unit rejected at %q", got)
	}
}
