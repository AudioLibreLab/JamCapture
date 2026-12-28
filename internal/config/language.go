package config

import (
	"fmt"
	"slices"
	"strings"
)

// Language is a language of the web pages.
type Language struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

// Languages are the languages of the web pages: English is in the pages, each
// other one is in web/static/lang-<code>.js.
var Languages = []Language{{"en", "English"}, {"fr", "Français"}}

func knownLanguage(code string) bool {
	return slices.ContainsFunc(Languages, func(l Language) bool { return l.Code == code })
}

// SystemLanguage returns the language of the operating system when the pages
// have it, else English. getenv is os.Getenv.
func SystemLanguage(getenv func(string) string) string {
	locale := ""
	for _, name := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if locale = getenv(name); locale != "" {
			break
		}
	}
	code := func(locale string) string {
		if end := strings.IndexAny(locale, "_.@-"); end >= 0 { // fr_FR.UTF-8
			locale = locale[:end]
		}
		return strings.ToLower(locale)
	}
	if locale == "" || code(locale) == "c" || code(locale) == "posix" {
		return "en"
	}
	// LANGUAGE lists the languages by preference, as for the other programs.
	for _, wanted := range append(strings.Split(getenv("LANGUAGE"), ":"), locale) {
		if wanted != "" && knownLanguage(code(wanted)) {
			return code(wanted)
		}
	}
	return "en"
}

// ReadLanguage returns the language chosen in Settings, "" for the one of the
// operating system.
func ReadLanguage(file string) string {
	if file == "" {
		return ""
	}
	root, err := ValidateConfigurationFormat(file)
	if err != nil || !knownLanguage(root.Language) {
		return ""
	}
	return root.Language
}

// SetLanguage saves the language of the pages, "" for the one of the operating
// system.
func SetLanguage(file, code string) error {
	if code != "" && !knownLanguage(code) {
		return fmt.Errorf("unknown language: %q", code)
	}
	return setRootValue(file, "language", code, func(root *RootConfig) { root.Language = code })
}
