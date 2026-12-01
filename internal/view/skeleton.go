package view

import (
	"strings"

	"deepread/internal/openuilang"
)

// The module skeleton is the ordered set of structural media a module uses. It
// deliberately ignores headings, prose, captions, badges, and layout wrappers:
// two modules share a skeleton when they present the reader with the same
// explanatory instruments, which is what the monotony and cross-chapter
// collision checks are about.
var skeletonIgnored = map[string]bool{
	"Col": true, "Row": true, "Box": true, "Form": true, "Source": true,
	"Title": true, "Text": true, "Markdown": true, "Caption": true,
	"Badge": true, "Label": true, "Divider": true, "Spacer": true, "Icon": true,
}

// ModuleSkeleton returns the ordered, de-duplicated structural component kinds
// of one module subtree. An empty result means the module carries no structural
// medium (prose only).
func ModuleSkeleton(element *openuilang.Element) []string {
	if element == nil {
		return nil
	}
	var kinds []string
	seen := map[string]bool{}
	var walk func(value any)
	walk = func(value any) {
		switch typed := value.(type) {
		case []any:
			for _, item := range typed {
				walk(item)
			}
		case *openuilang.Object:
			if typed != nil {
				for _, key := range typed.Keys {
					walk(typed.Values[key])
				}
			}
		case *openuilang.Element:
			if typed == nil {
				return
			}
			if typed.Type == "Source" {
				return
			}
			if !skeletonIgnored[typed.Type] && !seen[typed.Type] {
				seen[typed.Type] = true
				kinds = append(kinds, typed.Type)
			}
			if typed.Props != nil {
				for _, key := range typed.Props.Keys {
					walk(typed.Props.Values[key])
				}
			}
		}
	}
	walk(element.Props.Values["children"])
	return kinds
}

// SkeletonKey renders a module skeleton as a stable `+`-joined key.
func SkeletonKey(kinds []string) string {
	return strings.Join(kinds, "+")
}

// ChapterSkeleton renders every source module's skeleton key in order.
func ChapterSkeleton(result ValidationResult) []string {
	out := make([]string, 0, len(result.Modules))
	for _, module := range result.Modules {
		out = append(out, module.Skeleton)
	}
	return out
}

// compositeSkeleton reports whether a repeated skeleton combines at least two
// distinct structural media. A repeated single medium (three small-multiple
// charts, three tables of different subjects) is legitimate; a repeated
// multi-medium recipe is the cliché the registry's CX-27-02 pins.
func compositeSkeleton(skeleton string) bool {
	return strings.Count(skeleton, "+") >= 1
}
