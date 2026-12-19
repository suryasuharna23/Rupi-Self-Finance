package web

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"regexp"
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
	for _, want := range []string{`<link rel="manifest" href="/manifest.webmanifest">`, `src="/app.js"`, `lang="id"`} {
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
	if m.Name != "Rupi" || m.ShortName != "Rupi" || m.StartURL != "/" || m.Display != "standalone" || m.Lang != "id" {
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
	if !strings.Contains(src, "if (!SHELL.includes(path)) return;") {
		t.Error("sw.js no longer passes everything outside the list to the network")
	}
}

// The page's CSP forbids inline script and style. These checks keep the app
// compatible with it, and keep server text away from innerHTML.
func TestTheAppWorksUnderItsOwnContentSecurityPolicy(t *testing.T) {
	read := func(name string) string {
		b, err := fs.ReadFile(staticFiles, "static/"+name)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	html := read("index.html")
	if m := regexp.MustCompile(`<script(\s[^>]*)?>`).FindAllString(html, -1); len(m) != 1 || !strings.Contains(m[0], "src=") {
		t.Errorf("index.html scripts = %v, want one external script and no inline script", m)
	}
	if regexp.MustCompile(`\sstyle\s*=`).MatchString(html) || strings.Contains(html, "<style") {
		t.Error("index.html has inline style")
	}
	if regexp.MustCompile(`\son[a-z]+\s*=`).MatchString(html) {
		t.Error("index.html has an inline event handler")
	}
	js := read("app.js")
	for _, bad := range []string{"innerHTML", "outerHTML", "insertAdjacentHTML", "document.write", "eval(", "new Function", `setAttribute('style'`, `setAttribute("style"`} {
		if strings.Contains(js, bad) {
			t.Errorf("app.js uses %s", bad)
		}
	}
	if strings.Contains(read("app.css"), "@import") {
		t.Error("app.css imports another origin")
	}
}
