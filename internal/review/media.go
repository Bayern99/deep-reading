package review

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"deepread/internal/markdown"
)

// Asset is one original raster image the chapter contains, whether it is
// referenced from the prose or shipped in the chapter's assets directory.
type Asset struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256,omitempty"`
	Bytes  int64  `json:"bytes,omitempty"`
	Live   bool   `json:"live"`
}

var markdownImageRE = regexp.MustCompile(`!\[[^\]]*\]\(\s*(<[^>\n]*>|[^)\s]+)`)
var rasterExts = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true, ".avif": true}

// InventoryAssets enumerates every original image a reviewed chapter carries.
// The inventory is the accounting baseline: a record may not silently drop one.
func InventoryAssets(chapterDir string, docBytes []byte) ([]Asset, error) {
	seen := map[string]Asset{}
	content := markdown.StripNotes(string(docBytes))
	for _, match := range markdownImageRE.FindAllStringSubmatch(content, -1) {
		target := strings.TrimSpace(match[1])
		target = strings.TrimPrefix(strings.TrimSuffix(target, ">"), "<")
		cleaned, ok := normalizeAssetPath(target)
		if !ok {
			continue
		}
		seen[cleaned] = Asset{Path: cleaned}
	}
	if chapterDir != "" {
		root := filepath.Join(chapterDir, "assets")
		err := filepath.WalkDir(root, func(current string, entry fs.DirEntry, err error) error {
			if err != nil {
				if os.IsNotExist(err) {
					return nil
				}
				return err
			}
			if entry.IsDir() || !entry.Type().IsRegular() {
				return nil
			}
			if !rasterExts[strings.ToLower(filepath.Ext(entry.Name()))] {
				return nil
			}
			rel, relErr := filepath.Rel(chapterDir, current)
			if relErr != nil {
				return nil
			}
			cleaned := path.Clean(filepath.ToSlash(rel))
			if _, exists := seen[cleaned]; !exists {
				seen[cleaned] = Asset{Path: cleaned}
			}
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("inventory chapter assets: %w", err)
		}
	}
	out := make([]Asset, 0, len(seen))
	for _, asset := range seen {
		if chapterDir != "" {
			absolute := filepath.Join(chapterDir, filepath.FromSlash(asset.Path))
			if info, err := os.Stat(absolute); err == nil && info.Mode().IsRegular() {
				if raw, readErr := os.ReadFile(absolute); readErr == nil {
					sum := sha256.Sum256(raw)
					asset.SHA256 = hex.EncodeToString(sum[:])
					asset.Bytes = info.Size()
					asset.Live = true
				}
			}
		}
		out = append(out, asset)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, nil
}

// normalizeAssetPath rejects remote/absolute destinations and returns the
// chapter-relative slash path of a local raster image.
func normalizeAssetPath(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", false
	}
	lower := strings.ToLower(trimmed)
	for _, prefix := range []string{"http://", "https://", "data:", "file:", "blob:", "mailto:", "#"} {
		if strings.HasPrefix(lower, prefix) {
			return "", false
		}
	}
	if strings.HasPrefix(trimmed, "/") || strings.Contains(trimmed, "\\") {
		return "", false
	}
	cleaned := path.Clean(strings.SplitN(trimmed, "#", 2)[0])
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", false
	}
	return cleaned, true
}

func assetByPath(assets []Asset, target string) (Asset, bool) {
	cleaned, ok := normalizeAssetPath(target)
	if !ok {
		return Asset{}, false
	}
	for _, asset := range assets {
		if asset.Path == cleaned {
			return asset, true
		}
	}
	return Asset{}, false
}
