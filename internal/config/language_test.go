package config

import (
	"os"
	"testing"
)

func TestSystemLanguage(t *testing.T) {
	for _, c := range []struct {
		env  map[string]string
		want string
	}{
		{map[string]string{"LANG": "fr_FR.UTF-8"}, "fr"},
		{map[string]string{"LANG": "en_US.UTF-8"}, "en"},
		{map[string]string{"LANG": "fr"}, "fr"},
		{map[string]string{"LANG": "fr_BE@euro"}, "fr"},
		{map[string]string{"LANG": "de_DE.UTF-8"}, "en"}, // not translated
		{map[string]string{"LANG": "en_US.UTF-8", "LC_MESSAGES": "fr_FR.UTF-8"}, "fr"},
		{map[string]string{"LANG": "fr_FR.UTF-8", "LC_ALL": "C.UTF-8", "LANGUAGE": "fr"}, "en"},
		{map[string]string{"LANG": "en_US.UTF-8", "LANGUAGE": "de:fr:en"}, "fr"},
		{map[string]string{"LANG": "_"}, "en"},
		{nil, "en"},
	} {
		if got := SystemLanguage(func(name string) string { return c.env[name] }); got != c.want {
			t.Errorf("%v: %q, want %q", c.env, got, c.want)
		}
	}
}

// The choice is there the next time, and the rest of the file does not move.
func TestSetLanguage(t *testing.T) {
	content := "# my own notes\n" + v2Base
	path := writeConfig(t, content)
	if got := ReadLanguage(path); got != "" {
		t.Errorf("before any choice: %q", got)
	}
	if err := SetLanguage(path, "fr"); err != nil {
		t.Fatal(err)
	}
	if got := ReadLanguage(path); got != "fr" {
		t.Errorf("language = %q, want fr", got)
	}
	if err := SetSongName(path, "Blues"); err != nil || ReadLanguage(path) != "fr" {
		t.Errorf("lost by another change: %q, %v", ReadLanguage(path), err)
	}
	if err := SetLanguage(path, "xx"); err == nil || ReadLanguage(path) != "fr" {
		t.Errorf("unknown language: %v, now %q", err, ReadLanguage(path))
	}
	if err := SetSongName(path, ""); err != nil {
		t.Fatal(err)
	}
	if err := SetLanguage(path, ""); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != content {
		t.Errorf("the file has changed: %v\n%s", err, got)
	}
}
