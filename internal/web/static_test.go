package web

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestTheAppIsServed(t *testing.T) {
	r := newRig(t)
	w := r.do("GET", "/", nil, nil)
	if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("/ = %d %s", w.Code, w.Header().Get("Content-Type"))
	}
	if cc := w.Header().Get("Cache-Control"); cc != "no-cache" {
		t.Errorf("Cache-Control = %q, want no-cache so an update is never hidden", cc)
	}
	for _, want := range []string{`rel="manifest" href="/manifest.webmanifest"`, `src="/assets/`, `lang="en"`, `<div id="root">`} {
		if !strings.Contains(w.Body.String(), want) {
			t.Errorf("index.html lacks %s", want)
		}
	}
	if w := r.do("GET", "/does-not-exist", nil, nil); w.Code != 404 {
		t.Errorf("unknown path = %d, want 404", w.Code)
	}
	if w := r.do("POST", "/", "{}", nil); w.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST / = %d, want 405", w.Code)
	}
}

func TestTheManifestMakesTheAppInstallable(t *testing.T) {
	r := newRig(t)
	w := r.do("GET", "/manifest.webmanifest", nil, nil)
	if w.Code != 200 {
		t.Fatalf("manifest = %d", w.Code)
	}
	var m struct {
		Name      string `json:"name"`
		ShortName string `json:"short_name"`
		StartURL  string `json:"start_url"`
		Display   string `json:"display"`
		Lang      string `json:"lang"`
		Icons     []struct {
			Src     string `json:"src"`
			Sizes   string `json:"sizes"`
			Type    string `json:"type"`
			Purpose string `json:"purpose"`
		} `json:"icons"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		t.Fatalf("manifest is not valid JSON: %v", err)
	}
	if m.Name != "Sunrise Cash" || m.ShortName != "Sunrise Cash" || m.StartURL != "/" || m.Display != "standalone" || m.Lang != "en" {
		t.Errorf("manifest = %+v", m)
	}
	// Installable on Android needs a 192 and a 512 PNG; a maskable one fills the icon shape.
	var sizes, maskable bool
	for _, ic := range m.Icons {
		got := r.do("GET", ic.Src, nil, nil)
		if got.Code != 200 || got.Body.Len() == 0 {
			t.Errorf("icon %s = %d", ic.Src, got.Code)
		}
		if ic.Type == "image/png" && (ic.Sizes == "192x192" || ic.Sizes == "512x512") {
			sizes = true
		}
		maskable = maskable || ic.Purpose == "maskable"
	}
	if !sizes || !maskable {
		t.Errorf("icons = %+v, want PNG icons and a maskable one", m.Icons)
	}
	// iOS ignores the manifest icons and reads the apple-touch-icon link instead.
	if got := r.do("GET", "/apple-touch-icon.png", nil, nil); got.Code != 200 || got.Body.Len() == 0 {
		t.Errorf("apple-touch-icon = %d", got.Code)
	}
}

func TestTheServiceWorkerNeverStoresTheAPI(t *testing.T) {
	r := newRig(t)
	w := r.do("GET", "/sw.js", nil, nil)
	if w.Code != 200 || w.Header().Get("Service-Worker-Allowed") != "/" || w.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("sw.js = %d, headers %v", w.Code, w.Header())
	}
	src := w.Body.String()
	list := regexp.MustCompile(`SHELL = \[([^\]]*)\]`).FindStringSubmatch(src)
	if list == nil {
		t.Fatal("cannot find the list of cached files in sw.js")
	}
	if strings.Contains(list[1], "/api") {
		t.Errorf("sw.js caches API paths: %s", list[1])
	}
	// Only files in the list are ever answered from the cache.
	if !strings.Contains(src, "if (!SHELL.includes(path)) return") {
		t.Error("sw.js no longer passes everything outside the list to the network")
	}
}

// Every file the page loads is in the service worker's list, so the app opens
// offline; and every file in the list is really served.
func TestTheOfflineListMatchesTheBuild(t *testing.T) {
	r := newRig(t)
	src := r.do("GET", "/sw.js", nil, nil).Body.String()
	list := regexp.MustCompile(`SHELL = (\[[^\]]*\])`).FindStringSubmatch(src)
	if list == nil {
		t.Fatal("cannot find the list of cached files in sw.js")
	}
	var shell []string
	if err := json.Unmarshal([]byte(list[1]), &shell); err != nil {
		t.Fatalf("the list in sw.js is not JSON: %v", err)
	}
	if strings.Contains(src, "__SHELL__") || strings.Contains(src, "__BUILD__") {
		t.Error("sw.js still has a build placeholder: run make web")
	}
	for _, path := range shell {
		if w := r.do("GET", path, nil, nil); w.Code != 200 {
			t.Errorf("%s is in the offline list but answers %d", path, w.Code)
		}
	}
	page := r.do("GET", "/", nil, nil).Body.String()
	for _, ref := range regexp.MustCompile(`(?:src|href)="(/assets/[^"]+)"`).FindAllStringSubmatch(page, -1) {
		if !slices.Contains(shell, ref[1]) {
			t.Errorf("the page loads %s but it is not in the offline list", ref[1])
		}
	}
}

func TestBuiltFilesAreCachedForeverAndThePageIsNot(t *testing.T) {
	r := newRig(t)
	page := r.do("GET", "/", nil, nil).Body.String()
	asset := regexp.MustCompile(`"(/assets/[^"]+\.js)"`).FindStringSubmatch(page)
	if asset == nil {
		t.Fatal("index.html loads no script from /assets")
	}
	if cc := r.do("GET", asset[1], nil, nil).Header().Get("Cache-Control"); !strings.Contains(cc, "immutable") {
		t.Errorf("%s Cache-Control = %q, want immutable", asset[1], cc)
	}
	if cc := r.do("GET", "/", nil, nil).Header().Get("Cache-Control"); cc != "no-cache" {
		t.Errorf("/ Cache-Control = %q, want no-cache", cc)
	}
}

// The page's CSP forbids inline script and style. These checks keep the app
// compatible with it, and keep server text away from raw HTML.
func TestTheAppWorksUnderItsOwnContentSecurityPolicy(t *testing.T) {
	html, err := fs.ReadFile(staticFiles, "static/index.html")
	if err != nil {
		t.Fatal(err)
	}
	// Two external scripts: theme.js, which sets light or dark before the first
	// paint, and the app itself. No inline script.
	scripts := regexp.MustCompile(`<script(\s[^>]*)?>`).FindAllString(string(html), -1)
	if len(scripts) != 2 || !strings.Contains(scripts[0], `src="/theme.js"`) || !strings.Contains(scripts[1], `src="/assets/`) {
		t.Errorf("index.html scripts = %v, want theme.js then the app, both external", scripts)
	}
	if _, err := fs.ReadFile(staticFiles, "static/theme.js"); err != nil {
		t.Errorf("theme.js is not built: %v", err)
	}
	if regexp.MustCompile(`\sstyle\s*=`).MatchString(string(html)) || strings.Contains(string(html), "<style") {
		t.Error("index.html has inline style")
	}
	if regexp.MustCompile(`\son[a-z]+\s*=`).MatchString(string(html)) {
		t.Error("index.html has an inline event handler")
	}
	// The built CSS must not pull anything from another origin.
	entries, _ := fs.ReadDir(staticFiles, "static/assets")
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".css") {
			continue
		}
		css, _ := fs.ReadFile(staticFiles, "static/assets/"+e.Name())
		if regexp.MustCompile(`(?i)@import|url\(\s*["']?(https?:)?//`).Match(css) {
			t.Errorf("%s loads something from another origin", e.Name())
		}
	}
	// Our own source never writes HTML or a <style> element from a string.
	err = filepath.WalkDir("../../web/src", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !(strings.HasSuffix(path, ".tsx") || strings.HasSuffix(path, ".ts")) {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, bad := range []string{"dangerouslySetInnerHTML", "innerHTML", "outerHTML", "insertAdjacentHTML", "document.write", "eval(", "new Function", "<style"} {
			if strings.Contains(string(b), bad) {
				t.Errorf("%s uses %s", path, bad)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
