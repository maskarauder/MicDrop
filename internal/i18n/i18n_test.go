// SPDX-License-Identifier: MPL-2.0

package i18n

import (
	"regexp"
	"slices"
	"sort"
	"testing"
	"unicode/utf8"
)

var placeholderRE = regexp.MustCompile(`\{[a-zA-Z0-9_]+\}`)

func TestCatalogParityAndPlaceholders(t *testing.T) {
	enMap, ok := CatalogMap("en")
	if !ok || len(enMap) == 0 {
		t.Fatal("missing or empty English catalog")
	}
	enKeys, _ := CatalogKeys("en")
	for _, code := range Supported() {
		msgs, ok := CatalogMap(code)
		if !ok {
			t.Fatalf("missing catalog %q", code)
		}
		keys, _ := CatalogKeys(code)
		if !slices.Equal(keys, enKeys) {
			for _, k := range enKeys {
				if _, exists := msgs[k]; !exists {
					t.Errorf("locale %q missing key %q", code, k)
				}
			}
			for _, k := range keys {
				if _, exists := enMap[k]; !exists {
					t.Errorf("locale %q has extra key %q", code, k)
				}
			}
		}
		for _, k := range enKeys {
			v := msgs[k]
			if v == "" {
				t.Errorf("locale %q key %q is empty", code, k)
			}
			if !utf8.ValidString(v) {
				t.Errorf("locale %q key %q is invalid UTF-8", code, k)
			}
			for _, r := range v {
				if r == 0 || (r < 0x20 && r != '\n' && r != '\t') {
					t.Errorf("locale %q key %q contains control rune %U", code, k, r)
				}
			}
			wantPH := placeholderRE.FindAllString(enMap[k], -1)
			gotPH := placeholderRE.FindAllString(v, -1)
			sort.Strings(wantPH)
			sort.Strings(gotPH)
			if !slices.Equal(wantPH, gotPH) {
				t.Errorf("locale %q key %q placeholders %v != English %v", code, k, gotPH, wantPH)
			}
		}
	}
}

func TestWindowsAccessKeysAcrossLocales(t *testing.T) {
	// Keep the shortcuts in docs/WINDOWS_DESKTOP.md usable in every language.
	// Reserve Alt+X for Exit so a familiar action can never quit the host.
	shortcuts := []struct {
		key  string
		want byte
	}{
		{"tabs.win.audio", 'a'},
		{"tabs.win.connection", 'c'},
		{"tabs.win.phones", 'p'},
		{"tabs.win.options", 'o'},
		{"header.start_host.win", 'h'},
		{"header.stop_host.win", 't'},
		{"header.stay_off.win", 't'},
		{"footer.save.win", 's'},
		{"footer.exit.win", 'x'},
		{"options.check_updates.win", 'u'},
	}
	for _, code := range Supported() {
		msgs, _ := CatalogMap(code)
		for _, shortcut := range shortcuts {
			label := msgs[shortcut.key]
			if got := Win32Mnemonic(label); got != shortcut.want {
				t.Errorf("locale %q key %q (%q) has mnemonic %q, want %q", code, shortcut.key, label, got, shortcut.want)
			}
		}
	}
}

func TestWin32MnemonicsUniquePerPage(t *testing.T) {
	shared := []string{
		"header.start_host.win",
		"header.stop_host.win",
		"tabs.win.audio",
		"tabs.win.connection",
		"tabs.win.phones",
		"tabs.win.options",
		"footer.save.win",
		"footer.logs.win",
		"footer.exit.win",
	}
	pages := map[string][]string{
		"audio": {
			"audio.capture_label.win",
			"audio.mic_label.win",
			"audio.refresh.win",
		},
		"connection": {
			"connection.adapter_label.win",
			"connection.refresh.win",
			"connection.port_label.win",
			"connection.enable_remote.win",
			"connection.import.win",
		},
		"options": {
			"options.log_limit.win",
			"options.check_updates.win",
		},
	}
	for _, code := range Supported() {
		msgs, _ := CatalogMap(code)
		baseUsed := make(map[byte]string)
		for _, k := range shared {
			m := Win32Mnemonic(msgs[k])
			if m == 0 {
				t.Errorf("locale %q key %q missing Win32 mnemonic", code, k)
				continue
			}
			if prev, dup := baseUsed[m]; dup {
				t.Errorf("locale %q shared mnemonic %q collides between %q and %q", code, string(m), prev, k)
			}
			baseUsed[m] = k
		}
		if stay := Win32Mnemonic(msgs["header.stay_off.win"]); stay == 0 {
			t.Errorf("locale %q header.stay_off.win missing mnemonic", code)
		} else if prev, dup := baseUsed[stay]; dup && prev != "header.stop_host.win" {
			t.Errorf("locale %q header.stay_off.win mnemonic %q collides with %q", code, string(stay), prev)
		}
		for page, keys := range pages {
			used := make(map[byte]string, len(baseUsed)+len(keys))
			for k, v := range baseUsed {
				used[k] = v
			}
			for _, k := range keys {
				m := Win32Mnemonic(msgs[k])
				if m == 0 {
					t.Errorf("locale %q page %s key %q missing Win32 mnemonic", code, page, k)
					continue
				}
				if prev, dup := used[m]; dup {
					t.Errorf("locale %q page %s mnemonic %q collides between %q and %q", code, page, string(m), prev, k)
				}
				used[m] = k
			}
		}
	}
}

func TestMatchAndPOSIXPrecedence(t *testing.T) {
	cases := []struct {
		tags []string
		want string
	}{
		{nil, "en"},
		{[]string{"fr-FR"}, "en"},
		{[]string{"es-419"}, "es"},
		{[]string{"es_AR.UTF-8"}, "es"},
		{[]string{"de_AT.UTF-8@euro"}, "de"},
		{[]string{"ja-JP", "en-US"}, "ja"},
		{[]string{"fr-FR", "de-DE"}, "de"},
		{[]string{"C.UTF-8", "de-DE"}, "en"},
		{[]string{"POSIX", "ja-JP"}, "en"},
	}
	for _, tc := range cases {
		if got := Match(tc.tags); got != tc.want {
			t.Errorf("Match(%v) = %q, want %q", tc.tags, got, tc.want)
		}
	}

	env := func(values map[string]string) func(string) string {
		return func(k string) string { return values[k] }
	}
	if got := Match(parsePOSIXLocales(env(map[string]string{"LC_ALL": "C", "LANGUAGE": "de:ja"}))); got != "en" {
		t.Errorf("LC_ALL=C should suppress LANGUAGE, got %q", got)
	}
	if got := Match(parsePOSIXLocales(env(map[string]string{"LANG": "en_US.UTF-8", "LANGUAGE": "fr:de:es"}))); got != "de" {
		t.Errorf("LANGUAGE preference order failed, got %q", got)
	}
	if got := Match(parsePOSIXLocales(env(map[string]string{"LANG": "es_ES.UTF-8", "LC_MESSAGES": "ja_JP.UTF-8"}))); got != "ja" {
		t.Errorf("LC_MESSAGES should beat LANG, got %q", got)
	}
}

func TestStripWin32Mnemonic(t *testing.T) {
	cases := []struct{ in, want string }{
		{"&Desktop audio source", "Desktop audio source"},
		{"Phone &microphone destination", "Phone microphone destination"},
		{"Startup && &notifications", "Startup && notifications"},
		{"デスクトップ音声ソース(&D)", "デスクトップ音声ソース"},
		{"LAN アダプター (&E)", "LAN アダプター"},
		{"No mnemonic", "No mnemonic"},
	}
	for _, tc := range cases {
		if got := StripWin32Mnemonic(tc.in); got != tc.want {
			t.Errorf("StripWin32Mnemonic(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestSetLocaleAndInitOverride(t *testing.T) {
	t.Cleanup(func() { SetLocale("en") })
	if got := Locale(); got != "en" {
		t.Fatalf("default locale = %q, want en", got)
	}
	if got := SetLocale("de-DE"); got != "de" || Locale() != "de" {
		t.Fatalf("SetLocale(de-DE) = %q (active=%q)", got, Locale())
	}
	t.Setenv("MICDROP_LANG", "ja-JP")
	if got := InitSystemLocale("es-ES"); got != "ja" || Locale() != "ja" {
		t.Fatalf("MICDROP_LANG override = %q (active=%q)", got, Locale())
	}
	if got := Plural("header.devices_connected", 1, "count", "1"); got == "" {
		t.Fatal("empty plural string")
	}
}
