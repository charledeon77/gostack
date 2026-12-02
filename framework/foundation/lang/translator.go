/*
Transios — GoStack Localization & Translation Subsystem.

Naming Metaphor: Why Transios?
The GoStack Localization Subsystem was named Transios (from Latin "Transitio" and "Translate")
because it serves as a universal translator, enabling applications to smoothly transition across
different human languages, dialects, currencies, and cultural formats. Transios embeds core dictionaries
directly into the application binary while welcoming custom override dictionaries from disk.

Purpose:
Transios provides a thread-safe, embedded localization and string translation engine.
*/
package lang

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"

	"github.com/charledeon77/gostack-framework/framework/contract"
	"golang.org/x/text/feature/plural"
	"golang.org/x/text/language"
)


//go:embed core_translations/*.json
var coreFs embed.FS

// FileTranslator loads translation dictionaries from core embed files
// and merges custom user translations from a specified local directory.
type FileTranslator struct {
	mu            sync.RWMutex
	dict          map[string]map[string]string // locale -> key -> value
	customDir     string
	defaultLocale string
}

var _ contract.Translator = (*FileTranslator)(nil)

// NewTranslator constructs and loads a FileTranslator instance from an optional disk directory.
// Both core dictionaries and any configured customDir are fail-closed: missing
// directories, invalid locale filenames, or malformed JSON files return an error.
func NewTranslator(customDir string) (*FileTranslator, error) {
	if customDir == "" {
		return NewTranslatorFS(nil, "")
	}
	if _, err := os.Stat(customDir); err != nil {
		return nil, fmt.Errorf("transios: failed reading translations directory %q: %w", customDir, err)
	}
	return NewTranslatorFS(os.DirFS(customDir), ".")
}

// NewTranslatorFS constructs and loads a FileTranslator instance using an fs.FS
// (such as embed.FS or os.DirFS) for custom translation files under dir.
// If customFS is nil, only the embedded core dictionaries are loaded.
func NewTranslatorFS(customFS fs.FS, dir string) (*FileTranslator, error) {
	t := &FileTranslator{
		dict:          make(map[string]map[string]string),
		defaultLocale: "en",
	}
	if err := t.loadCore(); err != nil {
		return nil, fmt.Errorf("transios: failed loading core translations: %w", err)
	}
	if customFS != nil {
		if dir == "" {
			dir = "."
		}
		if err := t.loadCustomFS(customFS, dir); err != nil {
			return nil, err
		}
	}
	return t, nil
}

// MustNewTranslator constructs a FileTranslator or panics if core translations fail to load.
func MustNewTranslator(customDir string) *FileTranslator {
	t, err := NewTranslator(customDir)
	if err != nil {
		panic(err)
	}
	return t
}

// SetDefaultLocale configures the fallback locale used when a key is missing
// in the requested locale (defaults to "en").
func (t *FileTranslator) SetDefaultLocale(locale string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if locale != "" {
		t.defaultLocale = locale
	}
}

// DefaultLocale returns the configured fallback locale.
func (t *FileTranslator) DefaultLocale() string {
	t.mu.RLock()
	defer t.mu.RUnlock()
	if t.defaultLocale == "" {
		return "en"
	}
	return t.defaultLocale
}

// loadCore parses the core embedded translation dictionaries.
func (t *FileTranslator) loadCore() error {
	files, err := coreFs.ReadDir("core_translations")
	if err != nil {
		return err
	}
	for _, f := range files {
		if f.IsDir() || !strings.HasSuffix(f.Name(), ".json") {
			continue
		}
		locale := strings.TrimSuffix(f.Name(), ".json")
		data, err := coreFs.ReadFile("core_translations/" + f.Name())
		if err != nil {
			return err
		}
		var m map[string]string
		if err := json.Unmarshal(data, &m); err != nil {
			return fmt.Errorf("transios: failed parsing core translation for %s: %w", locale, err)
		}
		t.dict[locale] = m
	}
	return nil
}

// loadCustomFS reads and merges custom JSON translations from fsys under dir.
func (t *FileTranslator) loadCustomFS(fsys fs.FS, dir string) error {
	files, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return fmt.Errorf("transios: failed reading translations directory %q: %w", dir, err)
	}
	for _, f := range files {
		if f.IsDir() || !strings.HasSuffix(f.Name(), ".json") {
			continue
		}
		locale := strings.TrimSuffix(f.Name(), ".json")
		if err := validateLocaleFilename(f.Name(), locale); err != nil {
			return err
		}
		filePath := f.Name()
		if dir != "." {
			filePath = path.Join(dir, f.Name())
		}
		data, err := fs.ReadFile(fsys, filePath)
		if err != nil {
			return fmt.Errorf("transios: failed reading custom translation %s: %w", f.Name(), err)
		}
		var m map[string]string
		if err := json.Unmarshal(data, &m); err != nil {
			var syntaxErr *json.SyntaxError
			if errors.As(err, &syntaxErr) {
				offset := int(syntaxErr.Offset)
				if offset > len(data) {
					offset = len(data)
				}
				line := 1 + bytes.Count(data[:offset], []byte("\n"))
				return fmt.Errorf("transios: failed parsing custom translation %s at line %d: %w", f.Name(), line, err)
			}
			return fmt.Errorf("transios: failed parsing custom translation %s: %w", f.Name(), err)
		}
		t.mu.Lock()
		if _, exists := t.dict[locale]; !exists {
			t.dict[locale] = make(map[string]string)
		}
		for k, v := range m {
			t.dict[locale][k] = v
		}
		t.mu.Unlock()
	}
	return nil
}

func validateLocaleFilename(filename, locale string) error {
	if strings.Contains(locale, "_") {
		suggested := strings.ReplaceAll(locale, "_", "-")
		return fmt.Errorf("transios: invalid locale filename %q — use %s.json", filename, suggested)
	}
	if _, err := language.Parse(locale); err != nil {
		return fmt.Errorf("transios: invalid locale filename %q: %w", filename, err)
	}
	return nil
}

// Trans resolves a localized string key in a given target locale, interpolating placeholders.
func (t *FileTranslator) Trans(locale string, key string, replace map[string]string) string {
	val, found := t.lookupRaw(locale, key)
	if !found {
		if os.Getenv("APP_ENV") != "production" {
			fmt.Printf("[Transios Warning] Missing translation key: %q for locale: %q\n", key, locale)
		}
		return key
	}
	return applyPlaceholders(val, replace)
}

func (t *FileTranslator) lookupRaw(locale, key string) (string, bool) {
	t.mu.RLock()
	defer t.mu.RUnlock()

	fallback := t.defaultLocale
	if fallback == "" {
		fallback = "en"
	}

	if localeMap, exists := t.dict[locale]; exists {
		if val, ok := localeMap[key]; ok {
			return val, true
		}
	}
	if locale != fallback {
		if fbMap, exists := t.dict[fallback]; exists {
			if val, ok := fbMap[key]; ok {
				return val, true
			}
		}
	}
	return "", false
}

func applyPlaceholders(val string, replace map[string]string) string {
	for k, v := range replace {
		val = strings.ReplaceAll(val, ":"+k, v)
		val = strings.ReplaceAll(val, "{{"+k+"}}", v)
		val = strings.ReplaceAll(val, "{{ "+k+" }}", v)
	}
	return val
}

// TransChoice resolves a pluralized translation key based on a numeric count.
//
// It supports:
//  1. CLDR category suffix keys (e.g., "files.one", "files.few", "files.many", "files.other")
//     using Unicode CLDR plural rules for the target locale via golang.org/x/text/feature/plural.
//  2. Pipe-separated forms (e.g., "apple|apples", or CLDR-ordered segments).
//  3. Extended pipe syntax with explicit count-range guards:
//     "{0}no apples|{1}one apple|[2,*]many apples"
func (t *FileTranslator) TransChoice(locale string, key string, count int, replace map[string]string) string {
	chosen, ok := t.lookupCLDRSuffix(locale, key, count)
	if !ok {
		raw, found := t.lookupRaw(locale, key)
		if !found {
			if os.Getenv("APP_ENV") != "production" {
				fmt.Printf("[Transios Warning] Missing translation key: %q for locale: %q\n", key, locale)
			}
			return key
		}
		chosen = choosePlural(locale, raw, count)
	}

	merged := map[string]string{"count": strconv.Itoa(count)}
	for k, v := range replace {
		merged[k] = v
	}
	return applyPlaceholders(chosen, merged)
}

func (t *FileTranslator) lookupCLDRSuffix(locale, key string, count int) (string, bool) {
	cat := pluralCategoryName(cldrPluralForm(locale, count))
	if val, ok := t.lookupRaw(locale, key+"."+cat); ok {
		return val, true
	}
	if cat != "other" {
		if val, ok := t.lookupRaw(locale, key+".other"); ok {
			return val, true
		}
	}
	return "", false
}

func cldrPluralForm(locale string, count int) plural.Form {
	absCount := count
	if absCount < 0 {
		absCount = -absCount
	}
	tag := language.Make(locale)
	// CLDR 32 in x/text/feature/plural omits Nigerian Pidgin (pcm), which uses
	// one (0, 1) and other (2+) in modern CLDR.
	if base, _ := tag.Base(); base.String() == "pcm" {
		if absCount == 0 || absCount == 1 {
			return plural.One
		}
		return plural.Other
	}
	return plural.Cardinal.MatchPlural(tag, absCount, 0, 0, 0, 0)
}

func pluralCategoryName(form plural.Form) string {
	switch form {
	case plural.Zero:
		return "zero"
	case plural.One:
		return "one"
	case plural.Two:
		return "two"
	case plural.Few:
		return "few"
	case plural.Many:
		return "many"
	default:
		return "other"
	}
}

// choosePlural selects the correct plural form from a pipe-separated string using
// explicit range guards ({n} / [a,b]) when present, or CLDR plural categories otherwise.
func choosePlural(locale, raw string, count int) string {
	parts := strings.Split(raw, "|")
	if len(parts) == 1 {
		return raw
	}

	// Check for extended syntax ({n}... / [a,b]...) in any segment
	hasGuards := false
	for _, p := range parts {
		trimmed := strings.TrimSpace(p)
		if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
			hasGuards = true
			break
		}
	}

	if !hasGuards {
		form := cldrPluralForm(locale, count)
		idx := cldrPipeIndex(form, len(parts))
		return strings.TrimSpace(parts[idx])
	}

	// Extended: find first matching guard
	for _, p := range parts {
		trimmed := strings.TrimSpace(p)
		if strings.HasPrefix(trimmed, "{") {
			end := strings.Index(trimmed, "}")
			if end == -1 {
				continue
			}
			guardStr := trimmed[1:end]
			n, err := strconv.Atoi(guardStr)
			if err == nil && n == count {
				return strings.TrimSpace(trimmed[end+1:])
			}
		} else if strings.HasPrefix(trimmed, "[") {
			end := strings.Index(trimmed, "]")
			if end == -1 {
				continue
			}
			rangeParts := strings.Split(trimmed[1:end], ",")
			if len(rangeParts) == 2 {
				low, err1 := strconv.Atoi(strings.TrimSpace(rangeParts[0]))
				highStr := strings.TrimSpace(rangeParts[1])
				if err1 != nil {
					continue
				}
				if highStr == "*" {
					if count >= low {
						return strings.TrimSpace(trimmed[end+1:])
					}
				} else {
					high, err2 := strconv.Atoi(highStr)
					if err2 == nil && count >= low && count <= high {
						return strings.TrimSpace(trimmed[end+1:])
					}
				}
			}
		}
	}

	// Fallback: last segment
	return strings.TrimSpace(parts[len(parts)-1])
}

func cldrPipeIndex(form plural.Form, numParts int) int {
	if numParts <= 1 {
		return 0
	}
	if numParts == 2 {
		if form == plural.One {
			return 0
		}
		return 1
	}
	if numParts == 6 {
		switch form {
		case plural.Zero:
			return 0
		case plural.One:
			return 1
		case plural.Two:
			return 2
		case plural.Few:
			return 3
		case plural.Many:
			return 4
		default:
			return 5
		}
	}
	// 3 or 4 segments (e.g. Slavic: one | few | many [| other])
	switch form {
	case plural.One:
		return 0
	case plural.Few:
		return 1
	case plural.Many:
		if numParts >= 3 {
			return 2
		}
	}
	return numParts - 1
}

