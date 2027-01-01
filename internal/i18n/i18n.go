// SPDX-License-Identifier: MPL-2.0

package i18n

import (
	"embed"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"sort"
	"strings"
	"sync/atomic"
)

//go:embed locales/*.json
var localeFS embed.FS

var supportedLocales = []string{"en", "es", "de", "ja"}

// Catalog holds an immutable loaded translation table for one locale.
type Catalog struct {
	code     string
	messages map[string]string
}

var (
	catalogs map[string]*Catalog
	active   atomic.Pointer[Catalog]
)

func init() {
	catalogs = make(map[string]*Catalog, len(supportedLocales))
	for _, code := range supportedLocales {
		raw, err := localeFS.ReadFile("locales/" + code + ".json")
		if err != nil {
			panic(fmt.Sprintf("i18n: read embedded locale %q: %v", code, err))
		}
		var msgs map[string]string
		if err := json.Unmarshal(raw, &msgs); err != nil {
			panic(fmt.Sprintf("i18n: decode embedded locale %q: %v", code, err))
		}
		catalogs[code] = &Catalog{code: code, messages: msgs}
	}
	active.Store(catalogs["en"])
}

// Supported returns a copy of the supported desktop UI locale codes.
func Supported() []string {
	return slices.Clone(supportedLocales)
}

// Locale returns the currently active locale code (defaulting to "en").
func Locale() string {
	if c := active.Load(); c != nil {
		return c.code
	}
	return "en"
}

// SetLocale resolves tag to the closest supported locale (or "en") and
// activates it for subsequent T/Tf/Plural calls.
func SetLocale(tag string) string {
	code := Match([]string{tag})
	active.Store(catalogs[code])
	return code
}

// InitSystemLocale selects the active desktop UI locale from MICDROP_LANG (if
// set), else preferred (if supplied), else the operating system's preferred
// language list. Tests leave the default "en" active unless they explicitly
// call SetLocale or InitSystemLocale.
func InitSystemLocale(preferred ...string) string {
	if override := strings.TrimSpace(os.Getenv("MICDROP_LANG")); override != "" {
		return SetLocale(override)
	}
	langs := preferred
	if len(langs) == 0 {
		langs = systemPreferredLanguages()
	}
	code := Match(langs)
	active.Store(catalogs[code])
	return code
}

// Match selects the best supported locale for an ordered BCP-47 or POSIX
// language preference list, falling back to "en".
func Match(tags []string) string {
	for _, raw := range tags {
		tag := normalizeTag(raw)
		if tag == "" {
			continue
		}
		if tag == "c" || tag == "posix" {
			return "en"
		}
		for candidate := tag; candidate != ""; {
			if _, ok := catalogs[candidate]; ok {
				return candidate
			}
			idx := strings.LastIndexByte(candidate, '-')
			if idx <= 0 {
				break
			}
			candidate = candidate[:idx]
		}
	}
	return "en"
}

func normalizeTag(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if i := strings.IndexAny(s, ".@"); i >= 0 {
		s = s[:i]
	}
	s = strings.ReplaceAll(s, "_", "-")
	return strings.ToLower(strings.Trim(s, "-"))
}

// T looks up key in the active locale, falling back to English and then key.
func T(key string) string {
	if c := active.Load(); c != nil {
		if v, ok := c.messages[key]; ok {
			return v
		}
	}
	if en := catalogs["en"]; en != nil {
		if v, ok := en.messages[key]; ok {
			return v
		}
	}
	return key
}

// Tf looks up key and replaces named placeholders {name} with alternating
// name, value pairs.
func Tf(key string, args ...string) string {
	text := T(key)
	if len(args) < 2 {
		return text
	}
	pairs := make([]string, 0, len(args))
	for i := 0; i+1 < len(args); i += 2 {
		pairs = append(pairs, "{"+args[i]+"}", args[i+1])
	}
	return strings.NewReplacer(pairs...).Replace(text)
}

// Plural selects key+".one" when count == 1 and key+".other" otherwise, then
// replaces named placeholders.
func Plural(key string, count int, args ...string) string {
	suffix := ".other"
	if count == 1 {
		suffix = ".one"
	}
	return Tf(key+suffix, args...)
}

// CatalogMap returns a shallow copy of the translation map for a supported
// locale (intended for verification tests).
func CatalogMap(code string) (map[string]string, bool) {
	c, ok := catalogs[code]
	if !ok {
		return nil, false
	}
	out := make(map[string]string, len(c.messages))
	for k, v := range c.messages {
		out[k] = v
	}
	return out, true
}

// CatalogKeys returns the sorted keys of a supported locale.
func CatalogKeys(code string) ([]string, bool) {
	c, ok := catalogs[code]
	if !ok {
		return nil, false
	}
	keys := make([]string, 0, len(c.messages))
	for k := range c.messages {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys, true
}

// StripWin32Mnemonic removes a Win32 accelerator from a control caption while
// preserving escaped literal ampersands ("&&"). Both Latin inline mnemonics
// ("&Audio") and CJK parenthesized mnemonics ("音声(&A)" or "Audio (&A)") are
// removed cleanly so no dangling "(A)" remains when hidden or locked.
func StripWin32Mnemonic(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		// Check for optional ASCII space + "(&X)" where X is ASCII alphanumeric.
		if i+4 <= len(s) && s[i] == '(' && s[i+1] == '&' && isASCIIAlphaNum(s[i+2]) && s[i+3] == ')' {
			i += 4
			continue
		}
		if i+5 <= len(s) && s[i] == ' ' && s[i+1] == '(' && s[i+2] == '&' && isASCIIAlphaNum(s[i+3]) && s[i+4] == ')' {
			i += 5
			continue
		}
		if s[i] == '&' {
			if i+1 < len(s) && s[i+1] == '&' {
				b.WriteString("&&")
				i += 2
				continue
			}
			i++
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

// EscapeWin32Ampersand escapes literal '&' characters as '&&' for Win32
// controls that parse prefix mnemonics.
func EscapeWin32Ampersand(s string) string {
	return strings.ReplaceAll(s, "&", "&&")
}

// Win32Mnemonic extracts the lowercase ASCII mnemonic letter from a Win32
// caption (ignoring escaped "&&"), or 0 if none is present.
func Win32Mnemonic(s string) byte {
	for i := 0; i < len(s); i++ {
		if s[i] != '&' {
			continue
		}
		if i+1 < len(s) && s[i+1] == '&' {
			i++
			continue
		}
		if i+1 < len(s) && isASCIIAlphaNum(s[i+1]) {
			c := s[i+1]
			if c >= 'A' && c <= 'Z' {
				c += 'a' - 'A'
			}
			return c
		}
	}
	return 0
}

func isASCIIAlphaNum(c byte) bool {
	return (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')
}

// parsePOSIXLocales implements GNU gettext / GLib locale environment precedence:
// LC_ALL > LC_MESSAGES > LANG, with colon-separated LANGUAGE prepended unless
// the effective locale is C or POSIX.
func parsePOSIXLocales(getenv func(string) string) []string {
	effective := ""
	for _, name := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := strings.TrimSpace(getenv(name)); v != "" {
			effective = v
			break
		}
	}
	norm := normalizeTag(effective)
	if norm == "c" || norm == "posix" {
		return []string{"en"}
	}
	var out []string
	if list := strings.TrimSpace(getenv("LANGUAGE")); list != "" {
		for _, item := range strings.Split(list, ":") {
			if item = strings.TrimSpace(item); item != "" {
				out = append(out, item)
			}
		}
	}
	if effective != "" {
		out = append(out, effective)
	}
	return out
}
