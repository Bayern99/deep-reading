package export

import (
	"fmt"
	"io"
	"strings"

	xhtml "golang.org/x/net/html"
)

// validateCitationTargets checks the complete static navigation graph before
// publication. Runtime logical-block resolution is additive; even --no-js must
// retain valid physical targets for every citation and return link.
func validateCitationTargets(rendered string) error {
	ids := map[string]bool{}
	blocks := map[string]bool{}
	type jump struct {
		kind   string
		target string
	}
	var jumps []jump
	tokenizer := xhtml.NewTokenizer(strings.NewReader(rendered))
	for {
		tokenType := tokenizer.Next()
		switch tokenType {
		case xhtml.ErrorToken:
			if err := tokenizer.Err(); err != nil && err != io.EOF {
				return fmt.Errorf("tokenize citation targets: %w", err)
			}
			for _, jump := range jumps {
				switch jump.kind {
				case "block":
					if !blocks[jump.target] {
						return fmt.Errorf("export contains dangling data-jump-block %q", jump.target)
					}
				default:
					if !ids[strings.TrimPrefix(jump.target, "#")] {
						return fmt.Errorf("export contains dangling %s target %q", jump.kind, jump.target)
					}
				}
			}
			return nil
		case xhtml.StartTagToken, xhtml.SelfClosingTagToken:
			token := tokenizer.Token()
			attrs := map[string]string{}
			for _, attr := range token.Attr {
				attrs[attr.Key] = attr.Val
			}
			if id := attrs["id"]; id != "" {
				ids[id] = true
			}
			if blockID := attrs["data-block-id"]; blockID != "" {
				blocks[blockID] = true
			}
			for _, attribute := range []string{"data-jump-target", "data-jump-genui", "data-origin"} {
				if target := attrs[attribute]; target != "" {
					jumps = append(jumps, jump{kind: attribute, target: target})
				}
			}
			if blockID := attrs["data-jump-block"]; blockID != "" {
				jumps = append(jumps, jump{kind: "block", target: blockID})
			}
		}
	}
}
