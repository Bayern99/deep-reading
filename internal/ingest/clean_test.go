package ingest

import "testing"

func TestHasDownloaderWatermark(t *testing.T) {
	cases := []struct {
		name string
		text string
		want bool
	}{
		{"zlibrary tail", "This article was downloaded by zlibrary from https://example.com/article", true},
		{"downloaded from url", "Downloaded from https://example.com/article", true},
		{"bare oceanofpdf stamp", "OceanofPDF.com", true},
		{"bare chinese stamp", "下载自 OceanofPDF", true},
		{"calibre conversion stamp", "Converted by Calibre 6.2", true},
		{"clean prose naming a tool", "Calibre is an ebook manager the archivist mentioned in passing.", false},
		{"clean prose with a tool link", "Calibre is a popular ebook manager; see https://calibre-ebook.com for details.", false},
		{"clean synthetic prose", "Two basins compared on the same dimensions.", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := HasDownloaderWatermark(tc.text); got != tc.want {
				t.Fatalf("HasDownloaderWatermark(%q) = %v, want %v", tc.text, got, tc.want)
			}
		})
	}
}
