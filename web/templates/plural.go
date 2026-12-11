package templates

import (
	"math"
	"strings"
)

// Counted nouns. Each Arabic entry lists the five forms in CLDR order:
//
//	one | two | few (n%100 = 3–10) | many (n%100 = 11–99) | other (0, 100, 101, 102…)
//
// «one» and «two» are written without the digit («بلاغ واحد», «بلاغان»), as
// Arabic does. Case matters for the dual and the singular, so a noun that
// follows a preposition or is an object has its own ".gen"/".acc" entry.
// English entries are «one|other».
var nouns = map[string][2]string{
	"n.request":        {"بلاغ واحد|بلاغان|بلاغات|بلاغًا|بلاغ", "request|requests"},
	"n.request.gen":    {"بلاغ واحد|بلاغين|بلاغات|بلاغًا|بلاغ", "request|requests"},
	"n.request.acc":    {"بلاغًا واحدًا|بلاغين|بلاغات|بلاغًا|بلاغ", "request|requests"},
	"n.minute":         {"دقيقة واحدة|دقيقتان|دقائق|دقيقةً|دقيقة", "minute|minutes"},
	"n.hour":           {"ساعة واحدة|ساعتان|ساعات|ساعةً|ساعة", "hour|hours"},
	"n.day":            {"يوم واحد|يومان|أيام|يومًا|يوم", "day|days"},
	"n.day.gen":        {"يوم واحد|يومين|أيام|يومًا|يوم", "day|days"},
	"n.xtime":          {"زمن متطرف واحد|زمنان متطرفان|أزمنة متطرفة|زمنًا متطرفًا|زمن متطرف", "extreme time|extreme times"},
	"n.xtime.acc":      {"زمنًا متطرفًا واحدًا|زمنين متطرفين|أزمنة متطرفة|زمنًا متطرفًا|زمن متطرف", "extreme time|extreme times"},
	"n.xtime.gen":      {"زمن متطرف واحد|زمنين متطرفين|أزمنة متطرفة|زمنًا متطرفًا|زمن متطرف", "extreme time|extreme times"},
	"n.resptime":       {"زمن واحد للاستجابة|زمنان للاستجابة|أزمنة للاستجابة|زمنًا للاستجابة|زمن للاستجابة", "response time|response times"},
	"n.restime":        {"زمن واحد للمعالجة|زمنان للمعالجة|أزمنة للمعالجة|زمنًا للمعالجة|زمن للمعالجة", "resolution time|resolution times"},
	"n.system":         {"نظام واحد|نظامان|أنظمة|نظامًا|نظام", "system|systems"},
	"n.system.gen":     {"نظام واحد|نظامين|أنظمة|نظامًا|نظام", "system|systems"},
	"n.system.has":     {"نظام واحد فيه|نظامان فيهما|أنظمة فيها|نظامًا فيها|نظام فيها", "system makes up|systems make up"},
	"n.block.gen":      {"مربع واحد|مربعين|مربعات|مربعًا|مربع", "block|blocks"},
	"n.contractor.gen": {"مقاول واحد|مقاولَيْن|مقاولين|مقاولًا|مقاول", "contractor|contractors"},
	"n.compare.gen":    {"مقارنة واحدة|مقارنتين|مقارنات|مقارنةً|مقارنة", "comparison|comparisons"},
	"block.p1.of":      {"الطارئة منها:", "P1:"},
	"n.survey":         {"استبيان واحد|استبيانان|استبيانات|استبيانًا|استبيان", "survey|surveys"},
}

func init() {
	for k, v := range nouns {
		dict[k] = v
	}
	clientStrings = append(clientStrings, "n.system.has", "n.request", "block.p1.of")
}

// arForm returns the CLDR plural category index for an Arabic count.
func arForm(n int) int {
	if n < 0 {
		n = -n
	}
	switch m := n % 100; {
	case n == 1:
		return 0
	case n == 2:
		return 1
	case m >= 3 && m <= 10:
		return 2
	case m >= 11:
		return 3
	}
	return 4
}

func nounForms(lang, key string) []string {
	v, ok := nouns[key]
	if !ok {
		return []string{key}
	}
	if lang == "ar" {
		return strings.Split(v[0], "|")
	}
	return strings.Split(v[1], "|")
}

// Noun is the noun form that goes with n.
func Noun(lang string, n int, key string) string {
	f := nounForms(lang, key)
	if lang == "ar" {
		if len(f) != 5 {
			return f[0]
		}
		return f[arForm(n)]
	}
	if n == 1 || len(f) < 2 {
		return f[0]
	}
	return f[1]
}

// ShowDigit: Arabic writes one and two as words alone.
func ShowDigit(lang string, n int) bool {
	return lang != "ar" || (n != 1 && n != 2)
}

// CountText is the count with its noun, as plain text: "7,747 بلاغًا",
// "بلاغان", "1 request".
func CountText(lang string, n int, key string) string {
	if !ShowDigit(lang, n) {
		return Noun(lang, n, key)
	}
	return Int(n) + " " + Noun(lang, n, key)
}

// UnitNoun is the noun under a number shown on its own (a stat box): the
// digit is always visible there, so one and two take the bare noun.
func UnitNoun(lang string, n int, key string) string {
	if lang == "ar" && (n == 1 || n == 2) {
		f := nounForms(lang, key)
		if len(f) == 5 {
			if n == 2 {
				return f[1]
			}
			return f[4]
		}
	}
	return Noun(lang, n, key)
}

// PerDay: "89 بلاغًا يوميًا" / "89 per day".
func PerDay(lang string, avg float64) string {
	if lang != "ar" {
		return Dec(avg, 0) + " per day"
	}
	return CountText(lang, int(math.Round(avg)), "n.request") + " يوميًا"
}

// RoundInt rounds a rate for counting.
func RoundInt(v float64) int { return int(math.Round(v)) }
