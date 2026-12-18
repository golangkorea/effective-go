package main

import (
	"bytes"
	"embed"
	"encoding/json"
	"flag"
	"fmt"
	"html/template"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"

	chromahtml "github.com/alecthomas/chroma/v2/formatters/html"
	"github.com/alecthomas/chroma/v2/styles"
	"github.com/yuin/goldmark"
	highlighting "github.com/yuin/goldmark-highlighting/v2"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
)

//go:embed templates/* static/*
var embeddedFS embed.FS

// TOCItem represents a heading entry in the page table of contents.
type TOCItem struct {
	Level int
	ID    string
	Text  string
}

// SearchEntry represents one searchable section in search-index.json.
type SearchEntry struct {
	Title   string `json:"title"`
	Chapter string `json:"chapter"`
	Section string `json:"section"`
	URL     string `json:"url"`
	Excerpt string `json:"excerpt"`
}

// Chapter holds parsed metadata and rendered content for a Markdown document.
type Chapter struct {
	Index         int
	File          string
	Slug          string
	Title         string
	URL           string
	OrigTitle     string
	OrigURL       string
	Translator    string
	BodyHTML      template.HTML
	TOC           []TOCItem
	SearchEntries []SearchEntry
}

// NavItem represents a sidebar or pagination navigation link.
type NavItem struct {
	Title  string
	URL    string
	Active bool
	TOC    []TOCItem
}

// PageData is passed to layout.html for every generated HTML page.
type PageData struct {
	SiteTitle     string
	Title         string
	PageTitle     string
	Description   string
	BaseURL       string
	OrigTitle     string
	OrigURL       string
	Translator    string
	Content       template.HTML
	TOC           []TOCItem
	NavChapters   []NavItem
	ExtraNav      []NavItem
	Prev          *NavItem
	Next          *NavItem
	SourceEditURL string
	IsAll         bool
	IsNotFound    bool
}

// Config controls site generation input, output, and URL prefix.
type Config struct {
	SrcDir  string
	OutDir  string
	BaseURL string
}

type unicodeIDs struct {
	used map[string]int
}

func newUnicodeIDs() *unicodeIDs {
	return &unicodeIDs{used: make(map[string]int)}
}

func slugifyHeading(s string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		switch {
		case unicode.Is(unicode.Hangul, r) || unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
			prevDash = false
		case r == '-' || r == '_':
			if !prevDash && b.Len() > 0 {
				b.WriteRune(r)
				prevDash = r == '-'
			}
		case unicode.IsSpace(r):
			if !prevDash && b.Len() > 0 {
				b.WriteByte('-')
				prevDash = true
			}
		}
	}
	slug := strings.Trim(b.String(), "-")
	if slug == "" {
		return "section"
	}
	return slug
}

func (u *unicodeIDs) Generate(value []byte, kind ast.NodeKind) []byte {
	base := slugifyHeading(string(value))
	if count, exists := u.used[base]; !exists {
		u.used[base] = 1
		return []byte(base)
	} else {
		for {
			candidate := fmt.Sprintf("%s-%d", base, count)
			count++
			if _, taken := u.used[candidate]; !taken {
				u.used[base] = count
				u.used[candidate] = 1
				return []byte(candidate)
			}
		}
	}
}

func (u *unicodeIDs) Put(value []byte) {
	u.used[string(value)] = 1
}

var (
	summaryLinkRe  = regexp.MustCompile(`^\*\s+\[([^\]]+)\]\(([^)]+)\)\s*$`)
	mdLinkRe       = regexp.MustCompile(`\[([^\]]+)\]\(([^)]*)\)`)
	internalHrefRe = regexp.MustCompile(`href="([a-zA-Z0-9_.-]+\.md)(#[^"]*)?"`)
	whitespaceRe   = regexp.MustCompile(`\s+`)
)

func normalizeBaseURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "/" {
		return ""
	}
	trimmed = "/" + strings.Trim(trimmed, "/")
	return trimmed
}

func fileSlug(filename string) string {
	switch filename {
	case "introduction.md":
		return ""
	case "GLOSSARY.md":
		return "glossary"
	case "README.md":
		return "about"
	default:
		return strings.TrimSuffix(filename, ".md")
	}
}

func pageURL(baseURL, slug string) string {
	if slug == "" {
		if baseURL == "" {
			return "/"
		}
		return baseURL + "/"
	}
	return baseURL + "/" + slug + "/"
}

func parseSummary(path, baseURL string) ([]Chapter, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var chapters []Chapter
	for _, line := range strings.Split(string(raw), "\n") {
		m := summaryLinkRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		title := strings.TrimSpace(m[1])
		target := strings.TrimSpace(m[2])
		file := strings.Split(target, "#")[0]
		if file == "README.md" || !strings.HasSuffix(file, ".md") {
			continue
		}
		slug := fileSlug(file)
		chapters = append(chapters, Chapter{
			Index: len(chapters),
			File:  file,
			Slug:  slug,
			Title: title,
			URL:   pageURL(baseURL, slug),
		})
	}
	if len(chapters) == 0 {
		return nil, fmt.Errorf("no chapters found in %s", path)
	}
	return chapters, nil
}

func extractMetadata(raw string) (h1Title, origTitle, origURL, translator, body string) {
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	i := 0
	for i < len(lines) {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "" {
			i++
			continue
		}
		if strings.HasPrefix(trimmed, "# ") && h1Title == "" {
			h1Title = strings.TrimSpace(strings.TrimPrefix(trimmed, "# "))
			i++
			continue
		}
		if strings.HasPrefix(trimmed, "*") && strings.Contains(trimmed, "원문") {
			if m := mdLinkRe.FindStringSubmatch(trimmed); m != nil {
				origTitle = strings.TrimSpace(m[1])
				origURL = strings.TrimSpace(m[2])
			}
			i++
			continue
		}
		if strings.HasPrefix(trimmed, "*") && strings.Contains(trimmed, "번역자") {
			if idx := strings.Index(trimmed, ":"); idx >= 0 {
				translator = strings.TrimSpace(trimmed[idx+1:])
			}
			i++
			continue
		}
		break
	}
	body = strings.Join(lines[i:], "\n")
	return h1Title, origTitle, origURL, translator, body
}

func newMarkdownEngine() goldmark.Markdown {
	return goldmark.New(
		goldmark.WithExtensions(
			extension.GFM,
			highlighting.NewHighlighting(
				highlighting.WithFormatOptions(
					chromahtml.WithClasses(true),
				),
			),
		),
		goldmark.WithParserOptions(
			parser.WithAutoHeadingID(),
		),
		goldmark.WithRendererOptions(
			html.WithUnsafe(),
		),
	)
}

func nodePlainText(n ast.Node, src []byte) string {
	var b strings.Builder
	_ = ast.Walk(n, func(cur ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch v := cur.(type) {
		case *ast.Text:
			b.Write(v.Segment.Value(src))
			if v.SoftLineBreak() || v.HardLineBreak() {
				b.WriteByte(' ')
			}
		case *ast.CodeSpan:
			b.Write(v.Text(src))
			return ast.WalkSkipChildren, nil
		}
		return ast.WalkContinue, nil
	})
	return strings.TrimSpace(whitespaceRe.ReplaceAllString(b.String(), " "))
}

func truncateRunes(s string, maxRunes int) string {
	s = strings.TrimSpace(whitespaceRe.ReplaceAllString(s, " "))
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return strings.TrimSpace(string(runes[:maxRunes])) + "..."
}

func rewriteInternalLinks(rendered, baseURL string) string {
	return internalHrefRe.ReplaceAllStringFunc(rendered, func(match string) string {
		sub := internalHrefRe.FindStringSubmatch(match)
		if sub == nil {
			return match
		}
		slug := fileSlug(sub[1])
		target := pageURL(baseURL, slug)
		if sub[2] != "" {
			target += sub[2]
		}
		return fmt.Sprintf(`href="%s"`, target)
	})
}

func renderChapter(md goldmark.Markdown, ch *Chapter, srcPath, baseURL string) error {
	rawBytes, err := os.ReadFile(srcPath)
	if err != nil {
		return err
	}
	h1, origTitle, origURL, translator, body := extractMetadata(string(rawBytes))
	if h1 != "" {
		ch.Title = h1
	}
	ch.OrigTitle = origTitle
	ch.OrigURL = origURL
	ch.Translator = translator

	src := []byte(body)
	ctx := parser.NewContext(parser.WithIDs(newUnicodeIDs()))
	doc := md.Parser().Parse(text.NewReader(src), parser.WithContext(ctx))

	var toc []TOCItem
	var searchEntries []SearchEntry

	currentSection := ""
	currentURL := ch.URL
	var currentBuf strings.Builder

	flushSection := func() {
		excerpt := truncateRunes(currentBuf.String(), 220)
		if excerpt == "" && currentSection == "" {
			return
		}
		title := ch.Title
		if currentSection != "" {
			title = ch.Title + " - " + currentSection
		}
		searchEntries = append(searchEntries, SearchEntry{
			Title:   title,
			Chapter: ch.Title,
			Section: currentSection,
			URL:     currentURL,
			Excerpt: excerpt,
		})
		currentBuf.Reset()
	}

	for child := doc.FirstChild(); child != nil; child = child.NextSibling() {
		if h, ok := child.(*ast.Heading); ok && (h.Level == 2 || h.Level == 3) {
			flushSection()
			headingText := nodePlainText(h, src)
			idAttr, _ := h.AttributeString("id")
			idStr := ""
			if b, ok := idAttr.([]byte); ok {
				idStr = string(b)
			}
			toc = append(toc, TOCItem{
				Level: h.Level,
				ID:    idStr,
				Text:  headingText,
			})
			currentSection = headingText
			if idStr != "" {
				currentURL = ch.URL + "#" + idStr
			} else {
				currentURL = ch.URL
			}
			continue
		}
		if _, isCode := child.(*ast.FencedCodeBlock); isCode {
			continue
		}
		if _, isCode := child.(*ast.CodeBlock); isCode {
			continue
		}
		txt := nodePlainText(child, src)
		if txt != "" {
			if currentBuf.Len() > 0 {
				currentBuf.WriteByte(' ')
			}
			currentBuf.WriteString(txt)
		}
	}
	flushSection()

	var htmlBuf bytes.Buffer
	if err := md.Renderer().Render(&htmlBuf, src, doc); err != nil {
		return err
	}
	rendered := rewriteInternalLinks(htmlBuf.String(), baseURL)
	ch.BodyHTML = template.HTML(rendered)
	ch.TOC = toc
	ch.SearchEntries = searchEntries
	return nil
}

func generateChromaCSS() (string, error) {
	formatter := chromahtml.New(chromahtml.WithClasses(true), chromahtml.WithAllClasses(true))
	lightStyle := styles.Get("github")
	if lightStyle == nil {
		lightStyle = styles.Fallback
	}
	darkStyle := styles.Get("github-dark")
	if darkStyle == nil {
		darkStyle = styles.Get("onedark")
	}

	var lightBuf bytes.Buffer
	if err := formatter.WriteCSS(&lightBuf, lightStyle); err != nil {
		return "", err
	}

	var darkBuf bytes.Buffer
	if err := formatter.WriteCSS(&darkBuf, darkStyle); err != nil {
		return "", err
	}

	var out strings.Builder
	out.WriteString("/* Syntax highlighting generated by Chroma */\n")
	out.WriteString(lightBuf.String())
	out.WriteString("\n/* Dark theme rules */\n")
	out.WriteString(`[data-theme="dark"] .chroma span { color: inherit; background-color: transparent; }` + "\n")

	// Scope dark rules under [data-theme="dark"] and system dark preference when not explicitly light.
	darkLines := strings.Split(darkBuf.String(), "\n")
	var explicitDark, mediaDark strings.Builder
	mediaDark.WriteString(`  :root:not([data-theme="light"]) .chroma span { color: inherit; background-color: transparent; }` + "\n")
	for _, line := range darkLines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "/*") {
			if end := strings.Index(trimmed, "*/"); end >= 0 {
				trimmed = strings.TrimSpace(trimmed[end+2:])
			}
			if trimmed == "" {
				continue
			}
		}
		if idx := strings.Index(trimmed, "{"); idx > 0 && !strings.HasPrefix(trimmed, "@") {
			sel := strings.TrimSpace(trimmed[:idx])
			rest := trimmed[idx:]
			sel = strings.ReplaceAll(sel, ".chroma.dark", ".chroma")
			sel = strings.ReplaceAll(sel, ".bg", ".chroma")
			parts := strings.Split(sel, ",")
			var expParts, medParts []string
			for _, p := range parts {
				p = strings.TrimSpace(p)
				if p == ".chroma" {
					expParts = append(expParts, `[data-theme="dark"] .chroma`)
					medParts = append(medParts, `:root:not([data-theme="light"]) .chroma`)
				} else {
					pNoChroma := strings.TrimSpace(strings.TrimPrefix(p, ".chroma"))
					expParts = append(expParts, `[data-theme="dark"] .chroma `+pNoChroma)
					medParts = append(medParts, `:root:not([data-theme="light"]) .chroma `+pNoChroma)
				}
			}
			explicitDark.WriteString(strings.Join(expParts, ", ") + " " + rest + "\n")
			mediaDark.WriteString("  " + strings.Join(medParts, ", ") + " " + rest + "\n")
		} else {
			explicitDark.WriteString(trimmed + "\n")
			mediaDark.WriteString("  " + trimmed + "\n")
		}
	}
	out.WriteString(explicitDark.String())
	out.WriteString("\n@media (prefers-color-scheme: dark) {\n")
	out.WriteString(mediaDark.String())
	out.WriteString("}\n")
	return out.String(), nil
}

func writeFileEnsureDir(path string, content []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, content, 0o644)
}

// Build generates the full static site into cfg.OutDir.
func Build(cfg Config) error {
	baseURL := normalizeBaseURL(cfg.BaseURL)
	summaryPath := filepath.Join(cfg.SrcDir, "SUMMARY.md")
	chapters, err := parseSummary(summaryPath, baseURL)
	if err != nil {
		return err
	}

	md := newMarkdownEngine()
	for i := range chapters {
		srcPath := filepath.Join(cfg.SrcDir, chapters[i].File)
		if err := renderChapter(md, &chapters[i], srcPath, baseURL); err != nil {
			return fmt.Errorf("render %s: %w", chapters[i].File, err)
		}
	}

	glossary := Chapter{File: "GLOSSARY.md", Slug: "glossary", Title: "용어집 (Glossary)", URL: pageURL(baseURL, "glossary")}
	if err := renderChapter(md, &glossary, filepath.Join(cfg.SrcDir, "GLOSSARY.md"), baseURL); err != nil {
		return fmt.Errorf("render GLOSSARY.md: %w", err)
	}

	about := Chapter{File: "README.md", Slug: "about", Title: "효과적인 Go 프로그래밍 안내", URL: pageURL(baseURL, "about")}
	if err := renderChapter(md, &about, filepath.Join(cfg.SrcDir, "README.md"), baseURL); err != nil {
		return fmt.Errorf("render README.md: %w", err)
	}

	tmplBytes, err := embeddedFS.ReadFile("templates/layout.html")
	if err != nil {
		return err
	}
	tmpl, err := template.New("layout.html").Parse(string(tmplBytes))
	if err != nil {
		return err
	}

	if err := os.RemoveAll(cfg.OutDir); err != nil {
		return err
	}
	if err := os.MkdirAll(cfg.OutDir, 0o755); err != nil {
		return err
	}

	// Copy static assets and write Chroma CSS.
	for _, asset := range []string{"style.css", "app.js"} {
		data, err := embeddedFS.ReadFile("static/" + asset)
		if err != nil {
			return err
		}
		if err := writeFileEnsureDir(filepath.Join(cfg.OutDir, "assets", asset), data); err != nil {
			return err
		}
	}
	chromaCSS, err := generateChromaCSS()
	if err != nil {
		return err
	}
	if err := writeFileEnsureDir(filepath.Join(cfg.OutDir, "assets", "chroma.css"), []byte(chromaCSS)); err != nil {
		return err
	}

	// Write .nojekyll for GitHub Pages.
	if err := writeFileEnsureDir(filepath.Join(cfg.OutDir, ".nojekyll"), []byte("")); err != nil {
		return err
	}

	buildNav := func(activeSlug string) ([]NavItem, []NavItem) {
		nav := make([]NavItem, 0, len(chapters))
		for _, ch := range chapters {
			active := ch.Slug == activeSlug
			item := NavItem{
				Title:  ch.Title,
				URL:    ch.URL,
				Active: active,
			}
			if active {
				item.TOC = ch.TOC
			}
			nav = append(nav, item)
		}
		extra := []NavItem{
			{Title: "전체 한 페이지로 보기", URL: pageURL(baseURL, "all"), Active: activeSlug == "all"},
			{Title: "용어집", URL: pageURL(baseURL, "glossary"), Active: activeSlug == "glossary"},
			{Title: "기여 및 안내", URL: pageURL(baseURL, "about"), Active: activeSlug == "about"},
		}
		return nav, extra
	}

	renderPage := func(outPath string, data PageData) error {
		var buf bytes.Buffer
		if err := tmpl.Execute(&buf, data); err != nil {
			return err
		}
		return writeFileEnsureDir(outPath, buf.Bytes())
	}

	const siteTitle = "효과적인 Go 프로그래밍"
	const repoBlobBase = "https://github.com/golangkorea/effective-go/blob/main/"

	// Emit each chapter page.
	for i, ch := range chapters {
		nav, extra := buildNav(ch.Slug)
		var prev, next *NavItem
		if i > 0 {
			prev = &NavItem{Title: chapters[i-1].Title, URL: chapters[i-1].URL}
		}
		if i+1 < len(chapters) {
			next = &NavItem{Title: chapters[i+1].Title, URL: chapters[i+1].URL}
		}
		pageTitle := ch.Title + " · " + siteTitle
		if ch.Slug == "" {
			pageTitle = siteTitle + " — Effective Go 한국어 번역"
		}
		desc := "Effective Go 한국어 번역 문서 (Go 1.26 기준) - " + ch.Title
		data := PageData{
			SiteTitle:     siteTitle,
			Title:         ch.Title,
			PageTitle:     pageTitle,
			Description:   desc,
			BaseURL:       baseURL,
			OrigTitle:     ch.OrigTitle,
			OrigURL:       ch.OrigURL,
			Translator:    ch.Translator,
			Content:       ch.BodyHTML,
			TOC:           ch.TOC,
			NavChapters:   nav,
			ExtraNav:      extra,
			Prev:          prev,
			Next:          next,
			SourceEditURL: repoBlobBase + ch.File,
		}
		if ch.Slug == "" {
			if err := renderPage(filepath.Join(cfg.OutDir, "index.html"), data); err != nil {
				return err
			}
			// Also emit /introduction/index.html for direct chapter URL access.
			if err := renderPage(filepath.Join(cfg.OutDir, "introduction", "index.html"), data); err != nil {
				return err
			}
		} else {
			if err := renderPage(filepath.Join(cfg.OutDir, ch.Slug, "index.html"), data); err != nil {
				return err
			}
		}
	}

	// Emit /glossary/ and /about/.
	for _, extraCh := range []Chapter{glossary, about} {
		nav, extra := buildNav(extraCh.Slug)
		data := PageData{
			SiteTitle:     siteTitle,
			Title:         extraCh.Title,
			PageTitle:     extraCh.Title + " · " + siteTitle,
			Description:   "Effective Go 한국어 번역 - " + extraCh.Title,
			BaseURL:       baseURL,
			OrigTitle:     extraCh.OrigTitle,
			OrigURL:       extraCh.OrigURL,
			Translator:    extraCh.Translator,
			Content:       extraCh.BodyHTML,
			TOC:           extraCh.TOC,
			NavChapters:   nav,
			ExtraNav:      extra,
			SourceEditURL: repoBlobBase + extraCh.File,
		}
		if err := renderPage(filepath.Join(cfg.OutDir, extraCh.Slug, "index.html"), data); err != nil {
			return err
		}
	}

	// Emit /all/ single-page view.
	var allBuf strings.Builder
	var allTOC []TOCItem
	for i, ch := range chapters {
		chID := "chapter-" + ch.Slug
		if ch.Slug == "" {
			chID = "chapter-introduction"
		}
		allTOC = append(allTOC, TOCItem{Level: 2, ID: chID, Text: ch.Title})
		if i > 0 {
			allBuf.WriteString("\n<hr class=\"chapter-divider\">\n")
		}
		allBuf.WriteString(fmt.Sprintf("<section class=\"all-chapter\" id=\"%s\">\n", chID))
		allBuf.WriteString(fmt.Sprintf("<h2 class=\"all-chapter-title\"><a href=\"%s\">%s</a></h2>\n", ch.URL, template.HTMLEscapeString(ch.Title)))
		if ch.OrigURL != "" || ch.Translator != "" {
			allBuf.WriteString("<p class=\"all-chapter-meta\">")
			if ch.OrigURL != "" {
				allBuf.WriteString(fmt.Sprintf(`원문: <a href="%s" target="_blank" rel="noopener noreferrer">%s</a>`, template.HTMLEscapeString(ch.OrigURL), template.HTMLEscapeString(ch.OrigTitle)))
			}
			if ch.OrigURL != "" && ch.Translator != "" {
				allBuf.WriteString(" · ")
			}
			if ch.Translator != "" {
				allBuf.WriteString("번역자: " + template.HTMLEscapeString(ch.Translator))
			}
			allBuf.WriteString("</p>\n")
		}
		allBuf.WriteString(string(ch.BodyHTML))
		allBuf.WriteString("\n</section>\n")
	}
	navAll, extraAll := buildNav("all")
	if err := renderPage(filepath.Join(cfg.OutDir, "all", "index.html"), PageData{
		SiteTitle:     siteTitle,
		Title:         "전체 한 페이지로 보기",
		PageTitle:     "전체 보기 · " + siteTitle,
		Description:   "Effective Go 한국어 번역 전체 16개 챕터 모아보기",
		BaseURL:       baseURL,
		Content:       template.HTML(allBuf.String()),
		TOC:           allTOC,
		NavChapters:   navAll,
		ExtraNav:      extraAll,
		SourceEditURL: repoBlobBase + "SUMMARY.md",
		IsAll:         true,
	}); err != nil {
		return err
	}

	// Emit 404.html.
	nav404, extra404 := buildNav("")
	notFoundContent := fmt.Sprintf(
		`<p>요청하신 페이지를 찾을 수 없습니다. 주소가 변경되었거나 잘못된 경로입니다.</p><p><a class="btn-primary" href="%s">첫 페이지(소개)로 돌아가기</a></p>`,
		pageURL(baseURL, ""),
	)
	if err := renderPage(filepath.Join(cfg.OutDir, "404.html"), PageData{
		SiteTitle:   siteTitle,
		Title:       "페이지를 찾을 수 없습니다",
		PageTitle:   "404 · " + siteTitle,
		Description: "요청하신 페이지를 찾을 수 없습니다.",
		BaseURL:     baseURL,
		Content:     template.HTML(notFoundContent),
		NavChapters: nav404,
		ExtraNav:    extra404,
		IsNotFound:  true,
	}); err != nil {
		return err
	}

	// Emit search-index.json.
	var searchIndex []SearchEntry
	for _, ch := range chapters {
		searchIndex = append(searchIndex, ch.SearchEntries...)
	}
	searchIndex = append(searchIndex, glossary.SearchEntries...)
	searchIndex = append(searchIndex, about.SearchEntries...)
	idxBytes, err := json.Marshal(searchIndex)
	if err != nil {
		return err
	}
	if err := writeFileEnsureDir(filepath.Join(cfg.OutDir, "search-index.json"), idxBytes); err != nil {
		return err
	}

	return nil
}

func serveDir(outDir, baseURL, addr string) error {
	fsHandler := http.FileServer(http.Dir(outDir))
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if baseURL != "" {
			if r.URL.Path == "/" {
				http.Redirect(w, r, baseURL+"/", http.StatusFound)
				return
			}
			if strings.HasPrefix(r.URL.Path, baseURL+"/") || r.URL.Path == baseURL {
				r2 := r.Clone(r.Context())
				r2.URL.Path = strings.TrimPrefix(r.URL.Path, baseURL)
				if r2.URL.Path == "" {
					r2.URL.Path = "/"
				}
				fsHandler.ServeHTTP(w, r2)
				return
			}
		}
		fsHandler.ServeHTTP(w, r)
	})
	log.Printf("Serving %s on http://%s%s/", outDir, addr, baseURL)
	return http.ListenAndServe(addr, handler)
}

func main() {
	srcDir := flag.String("src", ".", "source markdown directory")
	outDir := flag.String("out", "dist", "output static site directory")
	baseURL := flag.String("base-url", "", "base URL path prefix (e.g. /effective-go)")
	serveAddr := flag.String("serve", "", "optional host:port to serve generated site")
	flag.Parse()

	cfg := Config{
		SrcDir:  *srcDir,
		OutDir:  *outDir,
		BaseURL: normalizeBaseURL(*baseURL),
	}
	if err := Build(cfg); err != nil {
		log.Fatalf("build failed: %v", err)
	}
	fmt.Printf("Built static site into %s (base-url=%q)\n", cfg.OutDir, cfg.BaseURL)

	if *serveAddr != "" {
		if err := serveDir(cfg.OutDir, cfg.BaseURL, *serveAddr); err != nil && err != io.EOF {
			log.Fatalf("serve failed: %v", err)
		}
	}
}
