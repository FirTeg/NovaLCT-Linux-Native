package i18n

import (
	"fmt"
	"os"
	"strings"
	"sync"
)

// Lang identifies a supported UI language.
type Lang string

const (
	LangEN Lang = "en"
	LangRU Lang = "ru"
)

var (
	mu      sync.RWMutex
	current = DetectSystemLang()
)

// Normalize converts arbitrary locale strings (e.g. "ru_RU.UTF-8", "EN") to a supported Lang.
func Normalize(raw string) (Lang, bool) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return "", false
	}
	if strings.HasPrefix(s, "ru") {
		return LangRU, true
	}
	if strings.HasPrefix(s, "en") {
		return LangEN, true
	}
	return "", false
}

// DetectSystemLang resolves the default language from environment variables.
func DetectSystemLang() Lang {
	for _, env := range []string{"NOVALCT_LANG", "LC_ALL", "LC_MESSAGES", "LANG"} {
		if lang, ok := Normalize(os.Getenv(env)); ok {
			return lang
		}
	}
	return LangEN
}

// Current returns the active language.
func Current() Lang {
	mu.RLock()
	defer mu.RUnlock()
	return current
}

// Set switches the active language. Unsupported values default to English.
func Set(lang Lang) Lang {
	norm, ok := Normalize(string(lang))
	if !ok {
		norm = LangEN
	}
	mu.Lock()
	current = norm
	mu.Unlock()
	return norm
}

// Catalog returns the translation map for a language.
func Catalog(lang Lang) map[string]string {
	if lang == LangRU {
		return messagesRU
	}
	return messagesEN
}

// T returns the localized string for key, falling back to English and then the key itself.
func T(key string) string {
	mu.RLock()
	lang := current
	mu.RUnlock()

	if msg, ok := Catalog(lang)[key]; ok && msg != "" {
		return msg
	}
	if msg, ok := messagesEN[key]; ok && msg != "" {
		return msg
	}
	return key
}

// Tf formats a localized format string using fmt.Sprintf.
func Tf(key string, args ...any) string {
	return fmt.Sprintf(T(key), args...)
}
