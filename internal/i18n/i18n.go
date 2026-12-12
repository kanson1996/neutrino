// Package i18n holds the flat message dictionary shared by the hub, node and
// CLI. English is the default and the fallback; Chinese is a full translation.
// Keys are grouped by product area (hub., node., report., update., cli.).
package i18n

import (
	"fmt"
	"os"
	"strings"
)

const (
	EN = "en"
	ZH = "zh"
)

// Normalize maps a language tag to a supported language. An empty value stays
// empty so callers can distinguish "not specified" from an explicit choice.
// zh, zh-CN, zh_CN and similar become "zh"; everything else becomes "en".
func Normalize(lang string) string {
	lang = strings.ToLower(strings.TrimSpace(lang))
	if lang == "" {
		return ""
	}
	if lang == "zh" || strings.HasPrefix(lang, "zh-") || strings.HasPrefix(lang, "zh_") {
		return ZH
	}
	return EN
}

// T looks up key in lang and interpolates args with fmt.Sprintf. A missing key
// falls back to English and then to the key itself.
func T(lang, key string, args ...any) string {
	l := Normalize(lang)
	if l == "" {
		l = EN
	}
	msg, ok := messages[l][key]
	if !ok && l == ZH {
		msg, ok = messages[EN][key]
	}
	if !ok {
		return key
	}
	if len(args) == 0 {
		return msg
	}
	return fmt.Sprintf(msg, args...)
}

// FromEnv resolves the CLI language from NEUTRINO_LANG, LC_ALL, LC_MESSAGES
// and LANG (in that order). The first non-empty value wins; zh* selects
// Chinese and everything else selects English.
func FromEnv() string {
	for _, name := range []string{"NEUTRINO_LANG", "LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := strings.TrimSpace(os.Getenv(name)); v != "" {
			if Normalize(v) == ZH {
				return ZH
			}
			return EN
		}
	}
	return EN
}

var messages = map[string]map[string]string{
	EN: enMessages,
	ZH: zhMessages,
}
