// Package ingest converts Markdown and EPUB inputs into deepread document bundles.
package ingest

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"deepread/internal/bundle"
)

const (
	DefaultMaxTotalBytes int64 = 64 << 20
	DefaultMaxFileBytes  int64 = 16 << 20
	DefaultMaxEntries    int   = 2000

	// CurrentCleanRulesVersion and CurrentIngestVersion are persisted in
	// book.json so exports never silently reuse an older cleaning pipeline.
	CurrentCleanRulesVersion = 1
	CurrentIngestVersion     = 1
)

var (
	ErrUnsupportedFormat = errors.New("unsupported input format")
	ErrUnsafeArchive     = errors.New("unsafe archive or path")
	ErrArchiveLimit      = errors.New("archive exceeds safety limit")
)

// Options bounds the amount of input that an ingest operation may decompress.
// Non-positive values select the corresponding defaults.
type Options struct {
	MaxTotalBytes int64
	MaxFileBytes  int64
	MaxEntries    int

	// Reading contract recorded in every produced bundle manifest.
	SourceLang string
	TargetLang string
	Mode       string // original | translated | bilingual
}

// SourceImage records every source image occurrence before asset deduplication.
// Path is the canonical path inside the EPUB, not a machine-specific filename.
type SourceImage struct {
	Occurrence int    `json:"occurrence"`
	Path       string `json:"path"`
	SHA256     string `json:"sha256"`
	Caption    string `json:"caption,omitempty"`
}

// ChapterInfo describes one independently bundled EPUB chapter.
type ChapterInfo struct {
	Index        int           `json:"index"`
	StableID     string        `json:"stableId,omitempty"`
	Slug         string        `json:"slug"`
	Title        string        `json:"title"`
	Section      string        `json:"section,omitempty"`
	SectionPath  []string      `json:"sectionPath,omitempty"`
	Role         string        `json:"role,omitempty"`
	RoleReason   string        `json:"roleReason,omitempty"`
	WordCount    int           `json:"wordCount"`
	ImageCount   int           `json:"imageCount"`
	TableCount   int           `json:"tableCount"`
	SourceImages []SourceImage `json:"sourceImages,omitempty"`
	BundleID     string        `json:"bundleId"`
	DocPath      string        `json:"docPath"`
}

// Result describes the document or book produced by Ingest.
type Result struct {
	Kind              string               `json:"kind"`
	Title             string               `json:"title"`
	Author            string               `json:"author,omitempty"`
	OutDir            string               `json:"outDir"`
	DocPath           string               `json:"docPath,omitempty"`
	IndexPath         string               `json:"indexPath,omitempty"`
	BookJSON          string               `json:"bookJson,omitempty"`
	BundleID          string               `json:"bundleId,omitempty"`
	ImageCount        int                  `json:"imageCount"`
	IngestVersion     int                  `json:"ingestVersion"`
	CleanRulesVersion int                  `json:"cleanRulesVersion"`
	InputDigest       string               `json:"inputDigest"`
	Reader            *bundle.ReaderConfig `json:"reader,omitempty"`
	Chapters          []ChapterInfo        `json:"chapters,omitempty"`
}

// BookMetadata is the persisted shape of book.json for EPUB bundles. It is an
// alias of Result because book.json is written from the ingest Result.
type BookMetadata = Result

// readerConfig returns the validated reading contract, or nil when none was
// requested. Language tags are expected to be canonical already.
func (o Options) readerConfig() *bundle.ReaderConfig {
	if o.SourceLang == "" && o.TargetLang == "" && o.Mode == "" {
		return nil
	}
	return &bundle.ReaderConfig{SourceLang: o.SourceLang, TargetLang: o.TargetLang, Mode: o.Mode}
}

// validateReadingContract canonicalizes language tags and rejects unknown
// modes BEFORE any staging directory is created.
func (o Options) validateReadingContract() (Options, error) {
	if strings.TrimSpace(o.SourceLang) != "" {
		canon, err := bundle.CanonicalLang(o.SourceLang)
		if err != nil {
			return o, err
		}
		o.SourceLang = canon
	}
	if strings.TrimSpace(o.TargetLang) != "" {
		canon, err := bundle.CanonicalLang(o.TargetLang)
		if err != nil {
			return o, err
		}
		o.TargetLang = canon
	}
	mode := strings.TrimSpace(o.Mode)
	if err := bundle.ValidateReadMode(mode); err != nil {
		return o, err
	}
	o.Mode = mode
	return o, nil
}

// Ingest imports a local Markdown or EPUB file. Format support is deliberately
// limited to those two formats; no external converters or network fetches are used.
func Ingest(srcPath, outDir string, opts Options) (Result, error) {
	opts = opts.withDefaults()
	validated, err := opts.validateReadingContract()
	if err != nil {
		return Result{}, err
	}
	opts = validated
	switch strings.ToLower(filepath.Ext(srcPath)) {
	case ".md", ".markdown":
		return ingestMarkdown(srcPath, outDir, opts)
	case ".epub":
		return ingestEPUB(srcPath, outDir, opts)
	default:
		return Result{}, fmt.Errorf("%w: %q", ErrUnsupportedFormat, filepath.Ext(srcPath))
	}
}

func inputFileSHA256(path string) (string, error) {
	file, err := openRegularFile(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func (o Options) withDefaults() Options {
	if o.MaxTotalBytes <= 0 {
		o.MaxTotalBytes = DefaultMaxTotalBytes
	}
	if o.MaxFileBytes <= 0 {
		o.MaxFileBytes = DefaultMaxFileBytes
	}
	if o.MaxEntries <= 0 {
		o.MaxEntries = DefaultMaxEntries
	}
	return o
}

// rasterImageExtension sniffs the actual payload rather than trusting its name.
func rasterImageExtension(data []byte) (string, bool) {
	switch {
	case len(data) >= 8 && bytes.Equal(data[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}):
		return ".png", true
	case len(data) >= 3 && bytes.Equal(data[:3], []byte{0xff, 0xd8, 0xff}):
		return ".jpg", true
	case len(data) >= 6 && (string(data[:6]) == "GIF87a" || string(data[:6]) == "GIF89a"):
		return ".gif", true
	case len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		return ".webp", true
	case len(data) >= 12 && string(data[4:8]) == "ftyp":
		brand := string(data[8:12])
		if brand == "avif" || brand == "avis" {
			return ".avif", true
		}
	}
	return "", false
}
