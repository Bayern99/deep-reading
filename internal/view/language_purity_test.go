package view

import (
	"errors"
	"testing"

	"deepread/internal/bundle"
)

func TestCanvasHalfTranslationGateCoversQuoteAndListItems(t *testing.T) {
	sources := map[string]SourceRef{"s1": {Heading: "§1 · Capital Surge", Occurrence: 1}}
	validate := func(children string) error {
		statements := `root = Col([m])` + "\n" + `m = Source(["s1"], [Title("语言纯度", "md"), ` + children + `])`
		_, err := ValidateWithOptions("article.md", []byte(sampleDoc), SplitStatementStrings(statements), sources, ValidateOptions{
			Profile: bundle.ProfileCanvas, TargetLang: "zh-CN", Mode: bundle.ReadModeTranslated, StrictEditorial: true,
		})
		return err
	}
	for _, children := range []string{
		`Quote("欧美对华电动车与黑 mass 的出口限制", "合成引文")`,
		`List([ListItem("黑 mass", "未注释混排", "标签")], "none", true)`,
	} {
		err := validate(children)
		var validation *ValidationError
		if !errors.As(err, &validation) || validation.Code != "UNTRANSLATED_GENUI" {
			t.Errorf("half-translated %s got %v", children, err)
		}
	}
	positive := `Quote("黑粉（black mass）限制涉及 WHO、AI、GDP、USD、DNA、COVID-19 与 Evo 2。", "Tesla 与 mRNA 专名")`
	if err := validate(positive); err != nil {
		t.Fatalf("legitimate glosses/proper nouns rejected: %v", err)
	}
}
