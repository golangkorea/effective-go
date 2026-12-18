package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseSummary(t *testing.T) {
	chapters, err := parseSummary(filepath.Join("..", "..", "SUMMARY.md"), "/effective-go")
	if err != nil {
		t.Fatalf("parseSummary failed: %v", err)
	}
	if len(chapters) != 16 {
		t.Fatalf("expected 16 chapters, got %d", len(chapters))
	}
	if chapters[0].File != "introduction.md" || chapters[0].URL != "/effective-go/" {
		t.Fatalf("unexpected first chapter: %+v", chapters[0])
	}
	if chapters[len(chapters)-1].File != "a_web_server.md" || chapters[len(chapters)-1].URL != "/effective-go/a_web_server/" {
		t.Fatalf("unexpected last chapter: %+v", chapters[len(chapters)-1])
	}
}

func TestSlugifyHeadingUnicode(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"다중 반환 값(Multiple return values)", "다중-반환-값multiple-return-values"},
		{"포인터 vs. 값", "포인터-vs-값"},
		{"`new`를 사용하는 메모리 할당", "new를-사용하는-메모리-할당"},
	}
	for _, tc := range cases {
		got := slugifyHeading(tc.in)
		if got != tc.want {
			t.Errorf("slugifyHeading(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestBuildSite(t *testing.T) {
	outDir := t.TempDir()
	cfg := Config{
		SrcDir:  filepath.Join("..", ".."),
		OutDir:  outDir,
		BaseURL: "/effective-go",
	}
	if err := Build(cfg); err != nil {
		t.Fatalf("Build failed: %v", err)
	}

	required := []string{
		"index.html",
		"introduction/index.html",
		"control_structures/index.html",
		"data/index.html",
		"concurrency/index.html",
		"all/index.html",
		"glossary/index.html",
		"about/index.html",
		"404.html",
		".nojekyll",
		"search-index.json",
		"assets/style.css",
		"assets/chroma.css",
		"assets/app.js",
	}
	for _, rel := range required {
		p := filepath.Join(outDir, rel)
		info, err := os.Stat(p)
		if err != nil {
			t.Errorf("missing generated file %s: %v", rel, err)
			continue
		}
		if rel != ".nojekyll" && info.Size() == 0 {
			t.Errorf("generated file %s is empty", rel)
		}
	}

	// Verify index.html uses baseURL and contains no legacy golang.org / godoc.org links.
	indexBytes, err := os.ReadFile(filepath.Join(outDir, "index.html"))
	if err != nil {
		t.Fatalf("read index.html: %v", err)
	}
	indexHTML := string(indexBytes)
	if !strings.Contains(indexHTML, `href="/effective-go/assets/style.css"`) {
		t.Errorf("index.html missing base-url asset path")
	}
	if strings.Contains(indexHTML, "golang.org") || strings.Contains(indexHTML, "godoc.org") {
		t.Errorf("index.html contains legacy golang.org/godoc.org link")
	}

	// Verify search-index.json parses cleanly and has entries.
	idxBytes, err := os.ReadFile(filepath.Join(outDir, "search-index.json"))
	if err != nil {
		t.Fatalf("read search-index.json: %v", err)
	}
	var entries []SearchEntry
	if err := json.Unmarshal(idxBytes, &entries); err != nil {
		t.Fatalf("unmarshal search-index.json: %v", err)
	}
	if len(entries) < 20 {
		t.Errorf("expected >= 20 search entries, got %d", len(entries))
	}

	// Verify dark theme chroma CSS was generated.
	chromaBytes, err := os.ReadFile(filepath.Join(outDir, "assets", "chroma.css"))
	if err != nil {
		t.Fatalf("read chroma.css: %v", err)
	}
	if !strings.Contains(string(chromaBytes), `[data-theme="dark"] .chroma span { color: inherit;`) {
		t.Errorf("chroma.css missing dark theme span reset rule")
	}
}
