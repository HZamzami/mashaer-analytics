package templates

import (
	"encoding/json"
	"html"

	"github.com/a-h/templ"

	"github.com/HZamzami/mashaer-analytics/internal/ingest"
	"github.com/HZamzami/mashaer-analytics/internal/models"
)

// PageVM backs the full dashboard and its HTMX partials.
type PageVM struct {
	F          models.Filter
	AutoFence  models.Fences // season-wide automatic thresholds (labels)
	K          models.KPIs
	Opts       models.FilterOptions
	Table      models.TicketPage
	SiteCounts map[string]int // "" = all sites
	Cats       []models.Option
	Meta       map[string]string
	Empty      bool // database has no tickets at all
}

// UploadVM backs the upload result partial.
type UploadVM struct {
	Lang     string
	Workbook *ingest.Report
	Survey   *ingest.SurveyReport
	Errors   []string
}

// ClientConfig is embedded as JSON for the map/chart scripts.
type ClientConfig struct {
	Lang       string                     `json:"lang"`
	Dir        string                     `json:"dir"`
	SiteViews  map[string]models.SiteView `json:"siteViews"`
	Site       string                     `json:"site"`
	Query      string                     `json:"query"`
	Categories []map[string]string        `json:"categories"`
	Strings    map[string]string          `json:"strings"`
}

// clientStrings are the UI strings the JS needs (legends, tooltips, charts).
var clientStrings = []string{
	"min", "min.long", "p1.short", "p3.short", "map.heat", "map.pins", "map.blocks",
	"map.heat.count", "map.heat.p1", "map.heat.delay", "map.blocks.density", "map.blocks.response",
	"map.pins.priority", "map.pins.category", "block.requests", "block.p1", "kpi.response",
	"kpi.resolution", "kpi.escalation", "period.Preparation", "period.Readiness", "period.Operation",
	"treat.Kidana Assets", "treat.External Party", "kpi.kidana", "kpi.external", "chart.table", "chart.chart",
	"drawer.copied", "timeline.clear", "kpi.requests", "kpi.benchmark", "table.response", "table.resolution",
	"lg.low", "lg.high", "lg.faster", "lg.slower", "lg.target", "lg.other", "lg.cluster", "lg.p1share",
	"ch.count", "ch.cum", "ch.actual", "ch.bench", "ch.over", "ch.under", "ch.category", "ch.contractor",
	"ch.phase", "ch.party", "ch.day", "ch.p1", "ch.esc", "ch.vital.sub", "ch.arafah",
	"ch.readiness.start", "ch.operation.start", "ch.other.sub", "ch.arafah.hijri", "hr", "day", "ax.min", "ax.hr", "ax.day", "ch.median", "ch.mean", "ch.withinPct", "ch.half", "ch.avgResp", "ch.avgRes", "seg.response", "seg.resolution", "tt.open", "tt.block", "tt.top",
}

func init() {
	for k, v := range map[string][2]string{
		"lg.low":             {"أقل", "Low"},
		"ch.median":          {"الوسيط", "Median"},
		"ch.mean":            {"المتوسط", "Mean"},
		"ch.withinPct":       {"في حدود المستهدف", "Within target"},
		"ch.half":            {"نصف البلاغات", "Half of requests"},
		"ch.avgResp":         {"متوسط زمن الاستجابة", "Avg response time"},
		"ch.avgRes":          {"متوسط زمن المعالجة", "Avg resolution time"},
		"lg.high":            {"أعلى", "High"},
		"lg.faster":          {"أسرع", "Faster"},
		"lg.slower":          {"أبطأ", "Slower"},
		"lg.target":          {"المستهدف", "Target"},
		"lg.other":           {"أنظمة أخرى", "Other categories"},
		"lg.cluster":         {"تجمّع بلاغات، ولونه بحسب نسبة الطارئة", "Cluster — colour shows P1 share"},
		"lg.p1share":         {"نسبة الطارئة", "P1 share"},
		"ch.count":           {"عدد البلاغات", "Requests"},
		"ch.cum":             {"النسبة التراكمية", "Cumulative share"},
		"ch.actual":          {"الفعلي", "Actual"},
		"ch.bench":           {"معيار التقرير", "Report benchmark"},
		"ch.over":            {"أعلى من المستهدف", "Above target"},
		"ch.under":           {"في حدود المستهدف", "Within target"},
		"ch.category":        {"النظام", "System"},
		"ch.contractor":      {"المقاول", "Contractor"},
		"ch.phase":           {"المرحلة", "Phase"},
		"ch.party":           {"الجهة", "Party"},
		"ch.day":             {"اليوم", "Day"},
		"ch.p1":              {"الطارئة", "P1"},
		"ch.esc":             {"التصعيد", "Escalation"},
		"ch.vital.sub":       {"من البلاغات", "of requests"},
		"ch.arafah":          {"يوم عرفة", "Day of Arafah"},
		"ch.other.sub":       {"و%s في أنظمة أخرى", "+ %s in other systems"},
		"ch.arafah.hijri":    {"9 ذو الحجة", "9 Dhul-Hijjah"},
		"ch.readiness.start": {"15 ذو القعدة", "15 Dhul-Qi'dah"},
		"ch.operation.start": {"7 ذو الحجة", "7 Dhul-Hijjah"},
		"tt.open":            {"اضغط لعرض التفاصيل", "Click for details"},
		"ax.min":             {"دقائق", "Minutes"},
		"ax.hr":              {"ساعات", "Hours"},
		"ax.day":             {"أيام", "Days"},
		"tt.block":           {"مربع", "Block"},
		"tt.top":             {"أكثر الأنظمة", "Top system"},
	} {
		dict[k] = v
	}
}

// Config builds the client config JSON for a page.
func Config(vm PageVM) ClientConfig {
	cats := make([]map[string]string, 0, len(vm.Cats))
	for _, c := range vm.Cats {
		cats = append(cats, map[string]string{"ar": c.AR, "en": c.EN, "label": Pick(vm.F.Lang, c.AR, c.EN)})
	}
	strs := map[string]string{}
	for _, k := range clientStrings {
		strs[k] = T(vm.F.Lang, k)
	}
	return ClientConfig{
		Lang: vm.F.Lang, Dir: Dir(vm.F.Lang), SiteViews: models.SiteViews, Site: vm.F.Site,
		Query: vm.F.Query(), Categories: cats, Strings: strs,
	}
}

// ConfigJSON returns the escaped client config.
func ConfigJSON(vm PageVM) string {
	b, _ := json.Marshal(Config(vm))
	return string(b)
}

// ConfigScript emits the client config as an inert JSON script tag.
// (templ treats <script> bodies as raw text, so the tag is built here;
// json.Marshal escapes <, > and & so the payload cannot close the tag.)
func ConfigScript(vm PageVM) templ.Component {
	return templ.Raw(`<script type="application/json" id="app-config">` + ConfigJSON(vm) + `</script>`)
}

// Icon renders a 1.75-stroke outline icon (Lucide geometry) inline.
func Icon(name, class string) templ.Component {
	p, ok := iconPaths[name]
	if !ok {
		return templ.NopComponent
	}
	return templ.Raw(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true" class="` +
		html.EscapeString(class) + `">` + p + `</svg>`)
}

var iconPaths = map[string]string{
	"search":       `<circle cx="11" cy="11" r="8"/><path d="m21 21-4.3-4.3"/>`,
	"download":     `<path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><path d="m7 10 5 5 5-5"/><path d="M12 15V3"/>`,
	"link":         `<path d="M10 13a5 5 0 0 0 7.54.54l3-3a5 5 0 0 0-7.07-7.07l-1.72 1.71"/><path d="M14 11a5 5 0 0 0-7.54-.54l-3 3a5 5 0 0 0 7.07 7.07l1.71-1.71"/>`,
	"info":         `<circle cx="12" cy="12" r="10"/><path d="M12 16v-4"/><path d="M12 8h.01"/>`,
	"eye":          `<path d="M2.06 12.35a1 1 0 0 1 0-.7 10.75 10.75 0 0 1 19.88 0 1 1 0 0 1 0 .7 10.75 10.75 0 0 1-19.88 0"/><circle cx="12" cy="12" r="3"/>`,
	"x":            `<path d="M18 6 6 18"/><path d="m6 6 12 12"/>`,
	"upload":       `<path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><path d="m17 8-5-5-5 5"/><path d="M12 3v12"/>`,
	"moon":         `<path d="M12 3a6 6 0 0 0 9 9 9 9 0 1 1-9-9Z"/>`,
	"sun":          `<circle cx="12" cy="12" r="4"/><path d="M12 2v2"/><path d="M12 20v2"/><path d="m4.93 4.93 1.41 1.41"/><path d="m17.66 17.66 1.41 1.41"/><path d="M2 12h2"/><path d="M20 12h2"/><path d="m6.34 17.66-1.41 1.41"/><path d="m19.07 4.93-1.41 1.41"/>`,
	"languages":    `<path d="m5 8 6 6"/><path d="m4 14 6-6 2-3"/><path d="M2 5h12"/><path d="M7 2h1"/><path d="m22 22-5-10-5 10"/><path d="M14 18h6"/>`,
	"rotate":       `<path d="M3 12a9 9 0 1 0 9-9 9.75 9.75 0 0 0-6.74 2.74L3 8"/><path d="M3 3v5h5"/>`,
	"layers":       `<path d="m12.83 2.18a2 2 0 0 0-1.66 0L2.6 6.08a1 1 0 0 0 0 1.83l8.58 3.91a2 2 0 0 0 1.66 0l8.58-3.9a1 1 0 0 0 0-1.83Z"/><path d="m22 17.65-9.17 4.16a2 2 0 0 1-1.66 0L2 17.65"/><path d="m22 12.65-9.17 4.16a2 2 0 0 1-1.66 0L2 12.65"/>`,
	"pin":          `<path d="M20 10c0 4.99-5.54 10.19-7.4 11.79a1 1 0 0 1-1.2 0C9.54 20.19 4 14.99 4 10a8 8 0 0 1 16 0"/><circle cx="12" cy="10" r="3"/>`,
	"clock":        `<circle cx="12" cy="12" r="10"/><path d="M12 6v6l4 2"/>`,
	"alert":        `<path d="m21.73 18-8-14a2 2 0 0 0-3.48 0l-8 14A2 2 0 0 0 4 21h16a2 2 0 0 0 1.73-3"/><path d="M12 9v4"/><path d="M12 17h.01"/>`,
	"check":        `<path d="M20 6 9 17l-5-5"/>`,
	"copy":         `<rect width="14" height="14" x="8" y="8" rx="2" ry="2"/><path d="M4 16c-1.1 0-2-.9-2-2V4c0-1.1.9-2 2-2h10c1.1 0 2 .9 2 2"/>`,
	"table":        `<path d="M12 3v18"/><rect width="18" height="18" x="3" y="3" rx="2"/><path d="M3 9h18"/><path d="M3 15h18"/>`,
	"chart":        `<path d="M3 3v16a2 2 0 0 0 2 2h16"/><path d="M7 16h8"/><path d="M7 11h12"/><path d="M7 6h3"/>`,
	"chevron-up":   `<path d="m18 15-6-6-6 6"/>`,
	"chevron-down": `<path d="m6 9 6 6 6-6"/>`,
	"arrow-start":  `<path d="m15 18-6-6 6-6"/>`,
	"arrow-end":    `<path d="m9 18 6-6-6-6"/>`,
	"user":         `<path d="M19 21v-2a4 4 0 0 0-4-4H9a4 4 0 0 0-4 4v2"/><circle cx="12" cy="7" r="4"/>`,
	"building":     `<rect width="16" height="20" x="4" y="2" rx="2" ry="2"/><path d="M9 22v-4h6v4"/><path d="M8 6h.01"/><path d="M16 6h.01"/><path d="M12 6h.01"/><path d="M12 10h.01"/><path d="M12 14h.01"/><path d="M16 10h.01"/><path d="M16 14h.01"/><path d="M8 10h.01"/><path d="M8 14h.01"/>`,
	"message":      `<path d="M7.9 20A9 9 0 1 0 4 16.1L2 22Z"/>`,
	"star":         `<path d="M11.52 2.3a.53.53 0 0 1 .95 0l2.31 4.68a2.12 2.12 0 0 0 1.6 1.16l5.16.76a.53.53 0 0 1 .3.9l-3.74 3.64a2.12 2.12 0 0 0-.61 1.88l.88 5.14a.53.53 0 0 1-.77.56l-4.62-2.43a2.12 2.12 0 0 0-1.97 0L6.4 21.01a.53.53 0 0 1-.77-.56l.88-5.13a2.12 2.12 0 0 0-.61-1.88L2.16 9.8a.53.53 0 0 1 .3-.9l5.16-.76a2.12 2.12 0 0 0 1.6-1.16z"/>`,
	"crosshair":    `<circle cx="12" cy="12" r="10"/><path d="M22 12h-4"/><path d="M6 12H2"/><path d="M12 6V2"/><path d="M12 22v-4"/>`,
	"file":         `<path d="M15 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7Z"/><path d="M14 2v4a2 2 0 0 0 2 2h4"/>`,
	"filter":       `<path d="M10 20a1 1 0 0 0 .55.9l2 1A1 1 0 0 0 14 21v-7a2 2 0 0 1 .52-1.34L21.74 4.67A1 1 0 0 0 21 3H3a1 1 0 0 0-.74 1.67l7.22 7.99A2 2 0 0 1 10 14z"/>`,
}
