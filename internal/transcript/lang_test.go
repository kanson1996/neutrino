package transcript

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/kanson1996/neutrino/internal/i18n"
)

func TestFallbackTitleLanguage(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(ProjectsDir(root), "-work-demo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	id := "aaaaaaaa-0000-4000-8000-000000000001"
	path := filepath.Join(dir, id+".jsonl")
	// An empty transcript has no title to derive, so the fallback is used.
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	wantEN := i18n.T(i18n.EN, "transcript.fallback_title", shortID(id))
	wantZH := i18n.T(i18n.ZH, "transcript.fallback_title", shortID(id))

	metas, err := ScanSessionsLang(root, i18n.EN)
	if err != nil || len(metas) != 1 || metas[0].Title != wantEN {
		t.Fatalf("English scan = %+v, %v", metas, err)
	}
	metas, err = ScanSessionsLang(root, i18n.ZH)
	if err != nil || len(metas) != 1 || metas[0].Title != wantZH {
		t.Fatalf("Chinese scan = %+v, %v", metas, err)
	}

	parsed, err := ParseFileLang(path, i18n.EN)
	if err != nil || parsed.Meta.Title != wantEN {
		t.Fatalf("English parse = %+v, %v", parsed, err)
	}

	cache := NewCache(4)
	sess, err := cache.Session(path)
	if err != nil || sess.Meta.Title != wantEN {
		t.Fatalf("default cache title = %+v, %v", sess, err)
	}
	cache.SetLang(i18n.ZH)
	sess, err = cache.Session(path)
	if err != nil || sess.Meta.Title != wantZH {
		t.Fatalf("Chinese cache title = %+v, %v", sess, err)
	}
	cache.SetLang(i18n.EN)
	sess, err = cache.Session(path)
	if err != nil || sess.Meta.Title != wantEN {
		t.Fatalf("English cache title after switch = %+v, %v", sess, err)
	}
	// Switching language must not require reparsing the transcript.
	if parses := cache.Parses(path); parses != 1 {
		t.Fatalf("full parses = %d, want 1", parses)
	}
}
