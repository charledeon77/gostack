package lang

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

func TestTranslator_EmbedFallback(t *testing.T) {
	translator, err := NewTranslator("")
	if err != nil {
		t.Fatalf("Failed to initialize translator: %v", err)
	}

	enMsg := translator.Trans("en", "auth.failed", nil)
	if enMsg != "These credentials do not match our records." {
		t.Errorf("Unexpected English translation: %q", enMsg)
	}

	esMsg := translator.Trans("es", "auth.failed", nil)
	if esMsg != "Estas credenciales no coinciden con nuestros registros." {
		t.Errorf("Unexpected Spanish translation: %q", esMsg)
	}

	missingMsg := translator.Trans("xx", "auth.failed", nil)
	if missingMsg != "These credentials do not match our records." {
		t.Errorf("Expected fallback to English for missing locale, got: %q", missingMsg)
	}
}

func TestTranslator_CustomOverrides(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "gostack_lang")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	customEn := `{"auth.failed": "Oops, bad login info!", "custom.key": "Hello {{name}}"}`
	if err := os.WriteFile(filepath.Join(tmpDir, "en.json"), []byte(customEn), 0644); err != nil {
		t.Fatalf("Failed to write custom en.json: %v", err)
	}

	translator, err := NewTranslator(tmpDir)
	if err != nil {
		t.Fatalf("Failed to initialize translator with custom dir: %v", err)
	}

	enMsg := translator.Trans("en", "auth.failed", nil)
	if enMsg != "Oops, bad login info!" {
		t.Errorf("Expected custom English override, got: %q", enMsg)
	}

	interpolated := translator.Trans("en", "custom.key", map[string]string{"name": "Alice"})
	if interpolated != "Hello Alice" {
		t.Errorf("Expected interpolated value, got: %q", interpolated)
	}
}

func TestTranslator_DefaultLocaleFallbackAndMissingKey(t *testing.T) {
	tmpDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(tmpDir, "de.json"), []byte(`{"greeting": "Hallo :name"}`), 0644)
	_ = os.WriteFile(filepath.Join(tmpDir, "fr.json"), []byte(`{"other": "Autre"}`), 0644)

	tr, err := NewTranslator(tmpDir)
	if err != nil {
		t.Fatalf("NewTranslator failed: %v", err)
	}
	tr.SetDefaultLocale("de")

	// Missing in fr -> falls back to configured default locale (de)
	if got := tr.Trans("fr", "greeting", map[string]string{"name": "Lukas"}); got != "Hallo Lukas" {
		t.Errorf("expected fallback to 'de', got %q", got)
	}

	// Missing in both requested and default locale -> returns key itself, never empty
	if got := tr.Trans("fr", "nonexistent.key", nil); got != "nonexistent.key" {
		t.Errorf("expected missing key to return key itself, got %q", got)
	}
}

func TestTranslator_CLDRPlurals(t *testing.T) {
	tmpDir := t.TempDir()

	// English: 2 forms (one, other)
	enJSON := `{"files": ":count file|:count files"}`
	// Russian: CLDR suffix keys (one, few, many, other)
	ruJSON := `{
		"files.one": ":count файл",
		"files.few": ":count файла",
		"files.many": ":count файлов",
		"files.other": ":count файла"
	}`
	// Arabic: 6 forms (zero, one, two, few, many, other)
	arJSON := `{
		"files.zero": "لا ملفات",
		"files.one": "ملف واحد",
		"files.two": "ملفان",
		"files.few": ":count ملفات",
		"files.many": ":count ملفًا",
		"files.other": ":count ملف"
	}`
	// Nigerian Pidgin (pcm): one (0, 1), other (2+)
	pcmJSON := `{"files.one": ":count file", "files.other": ":count files"}`

	_ = os.WriteFile(filepath.Join(tmpDir, "en.json"), []byte(enJSON), 0644)
	_ = os.WriteFile(filepath.Join(tmpDir, "ru.json"), []byte(ruJSON), 0644)
	_ = os.WriteFile(filepath.Join(tmpDir, "ar.json"), []byte(arJSON), 0644)
	_ = os.WriteFile(filepath.Join(tmpDir, "pcm.json"), []byte(pcmJSON), 0644)

	tr, err := NewTranslator(tmpDir)
	if err != nil {
		t.Fatalf("NewTranslator failed: %v", err)
	}

	cases := []struct {
		locale string
		count  int
		want   string
	}{
		// English (2 forms)
		{"en", 0, "0 files"},
		{"en", 1, "1 file"},
		{"en", 2, "2 files"},
		{"en", 5, "5 files"},
		{"en", 11, "11 files"},
		{"en", 100, "100 files"},
		// Russian (3/4 forms)
		{"ru", 0, "0 файлов"},
		{"ru", 1, "1 файл"},
		{"ru", 2, "2 файла"},
		{"ru", 5, "5 файлов"},
		{"ru", 11, "11 файлов"},
		{"ru", 21, "21 файл"},
		{"ru", 100, "100 файлов"},
		// Arabic (6 forms)
		{"ar", 0, "لا ملفات"},
		{"ar", 1, "ملف واحد"},
		{"ar", 2, "ملفان"},
		{"ar", 5, "5 ملفات"},
		{"ar", 11, "11 ملفًا"},
		{"ar", 100, "100 ملف"},
		// Nigerian Pidgin (pcm: 0 and 1 -> one, 2+ -> other)
		{"pcm", 0, "0 file"},
		{"pcm", 1, "1 file"},
		{"pcm", 2, "2 files"},
		{"pcm", 5, "5 files"},
	}

	for _, tc := range cases {
		if got := tr.TransChoice(tc.locale, "files", tc.count, nil); got != tc.want {
			t.Errorf("TransChoice(%q, \"files\", %d) = %q, want %q", tc.locale, tc.count, got, tc.want)
		}
	}
}

func TestTranslator_FailClosedCustomDir(t *testing.T) {
	// 1. Missing directory -> error
	missingDir := filepath.Join(t.TempDir(), "does-not-exist")
	if _, err := NewTranslator(missingDir); err == nil {
		t.Fatal("expected NewTranslator to fail on missing customDir, got nil")
	}

	// 2. Broken JSON -> error naming file and line
	badJSONDir := t.TempDir()
	broken := "{\n  \"a\": \"1\"\n  \"b\": \"2\"\n}"
	if err := os.WriteFile(filepath.Join(badJSONDir, "ru.json"), []byte(broken), 0644); err != nil {
		t.Fatalf("write broken json: %v", err)
	}
	if _, err := NewTranslator(badJSONDir); err == nil || !strings.Contains(err.Error(), "ru.json") || !strings.Contains(err.Error(), "line ") {
		t.Fatalf("expected error naming ru.json and line number, got: %v", err)
	}

	// 3. Underscore locale filename -> error naming pt_BR.json and pt-BR.json
	badNameDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(badNameDir, "pt_BR.json"), []byte(`{"hi":"Oi"}`), 0644); err != nil {
		t.Fatalf("write pt_BR.json: %v", err)
	}
	_, err := NewTranslator(badNameDir)
	if err == nil || !strings.Contains(err.Error(), "pt_BR.json") || !strings.Contains(err.Error(), "pt-BR.json") {
		t.Fatalf("expected error naming pt_BR.json and pt-BR.json, got: %v", err)
	}
}

func TestTranslator_EmbeddedFS(t *testing.T) {
	memFS := fstest.MapFS{
		"locales/en.json": {Data: []byte(`{"auth.failed": "Embedded English override", "mail.sent": "Sent to :to"}`)},
		"locales/fr.json": {Data: []byte(`{"mail.sent": "Envoyé à :to"}`)},
	}

	tr, err := NewTranslatorFS(memFS, "locales")
	if err != nil {
		t.Fatalf("NewTranslatorFS failed: %v", err)
	}
	if got := tr.Trans("en", "auth.failed", nil); got != "Embedded English override" {
		t.Errorf("expected embedded override, got %q", got)
	}
	if got := tr.Trans("fr", "mail.sent", map[string]string{"to": "alice"}); got != "Envoyé à alice" {
		t.Errorf("expected French embedded string, got %q", got)
	}
}
