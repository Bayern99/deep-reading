package ingest

import (
	"fmt"
	"strings"

	"golang.org/x/net/html"
)

// epubExplicitCovers resolves only declarative cover signals. Heuristic cover
// titles remain a fallback in triage; OPF guide/metadata and EPUB 3 landmarks
// are authoritative and do not depend on words such as "Recovery".
func epubExplicitCovers(archive *zipArchive, manifest map[string]manifestItem, opf opfDocument, opfDir string) (map[string]bool, map[string]bool, error) {
	chapters := map[string]bool{}
	images := map[string]bool{}
	markManifest := func(item manifestItem) {
		if isXHTMLMediaType(item.MediaType) {
			chapters[item.ZipPath] = true
		} else {
			images[item.ZipPath] = true
		}
	}
	for _, item := range manifest {
		if hasProperty(item.Properties, "cover-image") {
			markManifest(item)
		}
	}
	for _, meta := range opf.Metadata.Metas {
		if !strings.EqualFold(strings.TrimSpace(meta.Name), "cover") {
			continue
		}
		if item, ok := manifest[strings.TrimSpace(meta.Content)]; ok {
			markManifest(item)
		}
	}
	for _, reference := range opf.Guide {
		if !hasProperty(reference.Type, "cover") || strings.TrimSpace(reference.Href) == "" {
			continue
		}
		resolved, err := resolveZipReference(opfDir, reference.Href)
		if err != nil {
			return nil, nil, fmt.Errorf("resolve EPUB cover guide: %w", err)
		}
		chapters[resolved] = true
	}

	for _, item := range manifest {
		if !hasProperty(item.Properties, "nav") {
			continue
		}
		data, err := archive.read(item.ZipPath)
		if err != nil {
			return nil, nil, fmt.Errorf("read EPUB landmarks: %w", err)
		}
		doc, err := html.Parse(strings.NewReader(string(data)))
		if err != nil {
			return nil, nil, fmt.Errorf("parse EPUB landmarks: %w", err)
		}
		baseDir := pathDir(item.ZipPath)
		var walk func(*html.Node, bool) error
		walk = func(node *html.Node, inLandmarks bool) error {
			if node.Type == html.ElementNode {
				switch strings.ToLower(node.Data) {
				case "nav":
					navType := attribute(node, "epub:type")
					if navType == "" {
						navType = attribute(node, "type")
					}
					inLandmarks = inLandmarks || hasProperty(navType, "landmarks")
				case "a":
					if inLandmarks {
						linkType := attribute(node, "epub:type")
						if linkType == "" {
							linkType = attribute(node, "type")
						}
						if hasProperty(linkType, "cover") && attribute(node, "href") != "" {
							resolved, err := resolveZipReference(baseDir, attribute(node, "href"))
							if err != nil {
								return fmt.Errorf("resolve EPUB cover landmark: %w", err)
							}
							chapters[resolved] = true
						}
					}
				}
			}
			for child := node.FirstChild; child != nil; child = child.NextSibling {
				if err := walk(child, inLandmarks); err != nil {
					return err
				}
			}
			return nil
		}
		if err := walk(doc, false); err != nil {
			return nil, nil, err
		}
	}
	return chapters, images, nil
}

func isXHTMLMediaType(mediaType string) bool {
	switch strings.ToLower(strings.TrimSpace(mediaType)) {
	case "application/xhtml+xml", "text/html":
		return true
	default:
		return false
	}
}
