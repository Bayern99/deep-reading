package ingest

import (
	"encoding/xml"
	"fmt"
	"strings"

	"golang.org/x/net/html"
)

// epubTOCEntries prefers EPUB 3 navigation and falls back to EPUB 2 NCX. Each
// entry retains its complete ancestor path so section names are not flattened
// into isolated chapter titles.
func epubTOCEntries(archive *zipArchive, manifest map[string]manifestItem, spineTOC string) (map[string]epubTOCEntry, error) {
	for _, item := range manifest {
		if hasProperty(item.Properties, "nav") {
			data, err := archive.read(item.ZipPath)
			if err != nil {
				return nil, fmt.Errorf("read EPUB navigation document: %w", err)
			}
			return parseNavEntries(data, pathDir(item.ZipPath))
		}
	}
	var ncx *manifestItem
	if item, ok := manifest[spineTOC]; ok && strings.EqualFold(item.MediaType, "application/x-dtbncx+xml") {
		copy := item
		ncx = &copy
	} else {
		for _, item := range manifest {
			if strings.EqualFold(item.MediaType, "application/x-dtbncx+xml") {
				copy := item
				ncx = &copy
				break
			}
		}
	}
	if ncx == nil {
		return map[string]epubTOCEntry{}, nil
	}
	if _, ok := archive.files[ncx.ZipPath]; !ok {
		return map[string]epubTOCEntry{}, nil
	}
	data, err := archive.read(ncx.ZipPath)
	if err != nil {
		return nil, fmt.Errorf("read EPUB NCX: %w", err)
	}
	return parseNCXEntries(data, pathDir(ncx.ZipPath))
}

func pathDir(name string) string {
	if idx := strings.LastIndexByte(name, '/'); idx >= 0 {
		return name[:idx]
	}
	return "."
}

func parseNavEntries(data []byte, baseDir string) (map[string]epubTOCEntry, error) {
	doc, err := html.Parse(strings.NewReader(string(data)))
	if err != nil {
		return nil, fmt.Errorf("parse EPUB navigation: %w", err)
	}
	var toc *html.Node
	var findTOC func(*html.Node)
	findTOC = func(n *html.Node) {
		if toc != nil {
			return
		}
		if n.Type == html.ElementNode && strings.EqualFold(n.Data, "nav") {
			navType := ""
			for _, attr := range n.Attr {
				if strings.EqualFold(attr.Key, "type") || strings.EqualFold(attr.Key, "epub:type") {
					navType = attr.Val
					break
				}
			}
			if hasProperty(navType, "toc") {
				toc = n
				return
			}
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			findTOC(child)
		}
	}
	findTOC(doc)
	entries := make(map[string]epubTOCEntry)
	if toc == nil {
		return entries, nil
	}

	var processList func(*html.Node, []string) error
	processList = func(list *html.Node, ancestors []string) error {
		for li := list.FirstChild; li != nil; li = li.NextSibling {
			if li.Type != html.ElementNode || !strings.EqualFold(li.Data, "li") {
				continue
			}
			label, href := "", ""
			var nested *html.Node
			for child := li.FirstChild; child != nil; child = child.NextSibling {
				if child.Type != html.ElementNode {
					continue
				}
				switch strings.ToLower(child.Data) {
				case "a", "span":
					if label == "" {
						label = cleanInline(nodeText(child))
						if strings.EqualFold(child.Data, "a") {
							href = attribute(child, "href")
						}
					}
				case "ol", "ul":
					if nested == nil {
						nested = child
					}
				}
			}
			if label != "" && href != "" {
				resolved, err := resolveZipReference(baseDir, href)
				if err != nil {
					return err
				}
				existing, ok := entries[resolved]
				// Some periodicals point a section and its first article at the
				// same XHTML file. Prefer the deeper article entry so the parent
				// label becomes sectionPath instead of replacing the article H1.
				if !ok || existing.Title == "" || len(ancestors) > len(existing.SectionPath) {
					entries[resolved] = epubTOCEntry{Title: label, SectionPath: append([]string(nil), ancestors...), HasChildren: nested != nil}
				}
			}
			if nested != nil {
				next := ancestors
				if label != "" {
					next = append(append([]string(nil), ancestors...), label)
				}
				if err := processList(nested, next); err != nil {
					return err
				}
			}
		}
		return nil
	}
	for child := toc.FirstChild; child != nil; child = child.NextSibling {
		if child.Type == html.ElementNode && (strings.EqualFold(child.Data, "ol") || strings.EqualFold(child.Data, "ul")) {
			if err := processList(child, nil); err != nil {
				return nil, err
			}
		}
	}
	return entries, nil
}

func parseNCXEntries(data []byte, baseDir string) (map[string]epubTOCEntry, error) {
	type navPoint struct {
		Label   string `xml:"navLabel>text"`
		Content struct {
			Src string `xml:"src,attr"`
		} `xml:"content"`
		Children []navPoint `xml:"navPoint"`
	}
	var ncx struct {
		NavMap struct {
			Points []navPoint `xml:"navPoint"`
		} `xml:"navMap"`
	}
	if err := xml.Unmarshal(data, &ncx); err != nil {
		return nil, fmt.Errorf("parse EPUB NCX: %w", err)
	}
	entries := make(map[string]epubTOCEntry)
	var addPoints func([]navPoint, []string) error
	addPoints = func(points []navPoint, ancestors []string) error {
		for _, point := range points {
			title := cleanInline(point.Label)
			if title != "" && point.Content.Src != "" {
				resolved, err := resolveZipReference(baseDir, point.Content.Src)
				if err != nil {
					return err
				}
				existing, ok := entries[resolved]
				if !ok || existing.Title == "" || len(ancestors) > len(existing.SectionPath) {
					entries[resolved] = epubTOCEntry{Title: title, SectionPath: append([]string(nil), ancestors...), HasChildren: len(point.Children) > 0}
				}
			}
			next := ancestors
			if title != "" {
				next = append(append([]string(nil), ancestors...), title)
			}
			if err := addPoints(point.Children, next); err != nil {
				return err
			}
		}
		return nil
	}
	if err := addPoints(ncx.NavMap.Points, nil); err != nil {
		return nil, err
	}
	return entries, nil
}
