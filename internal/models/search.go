package models

import (
	"strings"
	"unicode"
)

// Extreme-duration handling (Filter.Out / Filter.Fence).
const (
	OutIgnore = "ignore"
	OutOnly   = "only"
)

// FencePresets are the fixed thresholds (minutes) a user can pick instead of
// the automatic statistical fence; FenceKeys keeps them in display order.
var (
	FencePresets = map[string]float64{"4h": 240, "12h": 720, "24h": 1440, "3d": 4320}
	FenceKeys    = []string{"4h", "12h", "24h", "3d"}
)

// Fences are the extreme-duration thresholds in minutes plus how many times
// exceed them across the whole season. Auto = statistical (log-Tukey) fence.
type Fences struct {
	Auto            bool
	RespMin, ResMin float64
	RespN, ResN     int
}

// Exceeds reports whether a duration (seconds) is above the fence (minutes).
func Exceeds(sec *int64, fenceMin float64) bool {
	return sec != nil && fenceMin > 0 && float64(*sec) > fenceMin*60
}

// NormalizeSearch folds text for search: Latin lower-case, Arabic letter
// variants unified (أ إ آ ٱ → ا, ة → ه, ى → ي, ؤ → و, ئ → ي), diacritics
// and tatweel removed, Arabic-Indic digits → ASCII, whitespace collapsed.
// The same function builds tickets.search_norm and normalises queries.
func NormalizeSearch(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	space := false
	for _, r := range s {
		switch {
		case r >= 0x064B && r <= 0x065F, r == 0x0670, r == 0x0640: // harakat, superscript alef, tatweel
			continue
		case r == 'أ' || r == 'إ' || r == 'آ' || r == 'ٱ':
			r = 'ا'
		case r == 'ة':
			r = 'ه'
		case r == 'ى' || r == 'ئ':
			r = 'ي'
		case r == 'ؤ':
			r = 'و'
		case r >= '٠' && r <= '٩':
			r = '0' + (r - '٠')
		case r >= '۰' && r <= '۹':
			r = '0' + (r - '۰')
		}
		if unicode.IsSpace(r) || r == ' ' {
			space = true
			continue
		}
		if space && b.Len() > 0 {
			b.WriteByte(' ')
		}
		space = false
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

// likeEscape escapes LIKE wildcards; queries use ESCAPE '\'.
func likeEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// searchCond: every term must appear in search_norm; a purely numeric query
// also matches the SR number exactly.
func searchCond(q string) (string, []any) {
	terms := strings.Fields(NormalizeSearch(q))
	if len(terms) > 6 {
		terms = terms[:6]
	}
	if len(terms) == 0 {
		return "1 = 1", nil
	}
	var parts []string
	var args []any
	for _, t := range terms {
		parts = append(parts, `search_norm LIKE ? ESCAPE '\'`)
		args = append(args, "%"+likeEscape(t)+"%")
	}
	cond := "(" + strings.Join(parts, " AND ") + ")"
	if len(terms) == 1 && isDigits(terms[0]) {
		cond = "(sr_id = ? OR " + cond + ")"
		args = append([]any{terms[0]}, args...)
	}
	return cond, args
}

func isDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}
