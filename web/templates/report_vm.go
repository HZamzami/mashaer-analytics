package templates

import (
	"encoding/json"
	"fmt"
	"html"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"

	"github.com/HZamzami/mashaer-analytics/internal/models"
)

// ReportVM backs the printable report (/report, printed to /report.pdf).
type ReportVM struct {
	R         models.Report
	Lang      string
	Generated time.Time
	Scope     []string // active filter labels; empty = all data
	Findings  []string
	Query     string // filter query string (for the map data requests)
	Meta      map[string]string
	// Sections are the pages to print, in order (the cover always comes
	// first). Kicker numbers follow this list so they stay sequential.
	Sections []string
}

// ReportSections is the full, ordered list of optional report pages.
var ReportSections = []string{"summary", "season", "geo", "blocks", "cats", "contractors", "bench", "esc", "channels", "hours", "slow", "method"}

// ParseSections whitelists a comma-separated ?sec= list; empty = all.
func ParseSections(s string) []string {
	if strings.TrimSpace(s) == "" {
		return ReportSections
	}
	want := map[string]bool{}
	for _, k := range strings.Split(s, ",") {
		want[strings.TrimSpace(k)] = true
	}
	var out []string
	for _, k := range ReportSections {
		if want[k] {
			out = append(out, k)
		}
	}
	if len(out) == 0 {
		return ReportSections
	}
	return out
}

// Num is the 1-based position of a section among the printed ones.
func (vm ReportVM) Num(section string) int {
	for i, s := range vm.Sections {
		if s == section {
			return i + 1
		}
	}
	return 0
}

// hasData drops pages that would be empty for this slice.
func hasData(r models.Report, s string) bool {
	if r.KPIs.Total == 0 {
		return s == "summary" || s == "method"
	}
	switch s {
	case "blocks":
		return len(r.Blocks) > 0
	case "contractors":
		return len(r.Contractors) > 0
	case "hours":
		return len(r.Hours.Dates) > 0
	case "slow":
		return len(r.Slowest) > 0
	}
	return true
}

// pickArgs orders two format arguments whose position differs between the
// Arabic (a, b) and English (b, a) sentence.
func pickArgs(lang, a, b string) []any {
	if lang == "en" {
		return []any{b, a}
	}
	return []any{a, b}
}

// ExtremeNote explains, on the method page, how extreme times were treated.
func ExtremeNote(vm ReportVM) string {
	k, l := vm.R.KPIs, vm.Lang
	rule := Pick(l, "حدّ إحصائي (قاعدة توكي على المقياس اللوغاريتمي، محسوب من الموسم كاملًا)", "a statistical threshold (Tukey rule on the log scale, computed from the whole season)")
	if !k.Fence.Auto {
		rule = Pick(l, "حدّ ثابت اختاره المستخدم", "a fixed threshold chosen by the user")
	}
	th := FenceLabelLong(l, k.Fence.RespMin) + Pick(l, " للاستجابة و", " for response and ") + FenceLabelLong(l, k.Fence.ResMin) + Pick(l, " للمعالجة", " for resolution")
	if k.Fence.RespMin == k.Fence.ResMin {
		th = FenceLabelLong(l, k.Fence.RespMin)
	}
	switch k.Out {
	case models.OutIgnore:
		return sprintf(Pick(l, "الأزمنة المتطرفة: استُبعد %s و%s تزيد على %s — %s. وتبقى هذه البلاغات في الأعداد كلها، ولا يُستبعد إلا زمنها من الوسيط والمتوسط ونسبة الالتزام.",
			"Extreme times: %s and %s above %s — %s — were ignored. Those requests still count everywhere; only their times are left out of the median, mean and within-target share."),
			CountText(l, k.ExtremeResp, "n.resptime"), CountText(l, k.ExtremeRes, "n.restime"), th, rule)
	case models.OutOnly:
		return sprintf(Pick(l, "الأزمنة المتطرفة: يقتصر هذا التقرير على البلاغات التي زاد زمن استجابتها أو معالجتها على %s — %s.",
			"Extreme times: this report covers only requests whose response or resolution time exceeded %s — %s."), th, rule)
	}
	return sprintf(Pick(l, "الأزمنة المتطرفة داخلة في الحساب: %s و%s تزيد على %s — %s.",
		"Extreme times are included: %s and %s exceed %s — %s."),
		CountText(l, k.ExtremeResp, "n.resptime"), CountText(l, k.ExtremeRes, "n.restime"), th, rule)
}

// NewReportVM derives everything the template needs from the report.
func NewReportVM(r models.Report, opts models.FilterOptions, meta map[string]string, now time.Time, sections []string) ReportVM {
	f := r.Filter
	vm := ReportVM{R: r, Lang: f.Lang, Generated: now, Meta: meta}
	for _, s := range sections {
		if hasData(r, s) {
			vm.Sections = append(vm.Sections, s)
		}
	}
	q := f.Values()
	q.Del("lang")
	q.Del("page")
	q.Del("sort")
	q.Del("dir")
	vm.Query = q.Encode()
	if f.Site != "" {
		vm.Scope = append(vm.Scope, T(f.Lang, "site")+": "+SiteLabel(f.Lang, f.Site))
	}
	for _, c := range chips(PageVM{F: f, Opts: opts}) {
		vm.Scope = append(vm.Scope, c.Label)
	}
	if f.Out != "" && f.Fence == "" {
		vm.Scope = append(vm.Scope, T(f.Lang, "fence")+": "+T(f.Lang, "fence.auto")+" ("+FencePair(f.Lang, r.KPIs.Fence)+")")
	}
	vm.Findings = findings(vm)
	return vm
}

// ------------------------------------------------------------------ strings

var rpStrings = map[string][2]string{
	"title":          {"تقرير عمليات المشاعر", "Mashaer Operations Report"},
	"subtitle":       {"بلاغات الصيانة والتشغيل · حج 1447هـ", "Maintenance and operations requests · Hajj 1447 AH"},
	"internal":       {"للاستخدام الداخلي", "For internal use"},
	"scope":          {"نطاق التقرير", "Report scope"},
	"scope.all":      {"جميع البيانات — كل المشاعر والمراحل", "All data — every site and phase"},
	"period":         {"فترة البيانات", "Data period"},
	"generated":      {"تاريخ الإعداد", "Prepared"},
	"page":           {"صفحة", "Page"},
	"of":             {"من", "of"},
	"source":         {"المصدر", "Source"},
	"contents":       {"المحتويات", "Contents"},
	"s.summary":      {"الملخص التنفيذي", "Executive summary"},
	"s.season":       {"مسار الموسم", "The season"},
	"s.geo":          {"التوزيع الجغرافي", "Geography"},
	"s.blocks":       {"أكثر المربعات بلاغًا", "Busiest camp blocks"},
	"s.cats":         {"الأنظمة والفئات", "Systems and categories"},
	"s.contractors":  {"أداء المقاولين", "Contractor performance"},
	"s.bench":        {"المقارنة بمعيار التقرير", "Against the report benchmark"},
	"s.esc":          {"التصعيد", "Escalation"},
	"s.channels":     {"القنوات والأولوية", "Channels and priority"},
	"s.hours":        {"توقيت البلاغات", "When requests arrive"},
	"s.slow":         {"أبطأ البلاغات", "Slowest requests"},
	"s.method":       {"المنهجية وجودة البيانات", "Methodology and data quality"},
	"findings":       {"أبرز النتائج", "Key findings"},
	"howto":          {"كيف تُقرأ الأزمنة", "How to read the times"},
	"howto.body":     {"تتفاوت أزمنة الاستجابة والمعالجة تفاوتًا شديدًا: تبقى قلة من البلاغات مفتوحة أيامًا فترفع المتوسط إلى ساعات، ويُنجَز معظمها في دقائق. ولذلك يعتمد التقرير على «الوسيط» (نصف البلاغات أسرع منه) و«نسبة المنجَز في حدود المستهدف» مؤشرَين أساسيَّين، ويذكر المتوسط للاستئناس.", "Response and resolution times are heavily skewed: a few requests stay open for days and pull the mean up to hours, while most are handled in minutes. The report therefore leads with the median (half of requests were faster) and the share handled within target, and quotes the mean for reference."},
	"requests":       {"بلاغ", "requests"},
	"perday":         {"بلاغ يوميًا", "per day"},
	"days":           {"يوم", "days"},
	"within":         {"في حدود المستهدف", "within target"},
	"median":         {"الوسيط", "Median"},
	"mean":           {"المتوسط", "Mean"},
	"target":         {"المستهدف", "Target"},
	"resp":           {"الاستجابة", "Response"},
	"res":            {"المعالجة", "Resolution"},
	"resp.med":       {"وسيط الاستجابة", "Median response"},
	"res.med":        {"وسيط المعالجة", "Median resolution"},
	"resp.within":    {"استجابة في حدود المستهدف", "Response within target"},
	"res.within":     {"معالجة في حدود المستهدف", "Resolution within target"},
	"col.count":      {"البلاغات", "Requests"},
	"col.share":      {"النسبة", "Share"},
	"col.cum":        {"التراكمي", "Cumulative"},
	"col.p1":         {"الطارئة", "P1"},
	"col.p1pct":      {"نسبة الطارئة", "P1 share"},
	"col.esc":        {"التصعيد", "Escalated"},
	"col.top":        {"أبرز نظام", "Top system"},
	"col.site":       {"المشعر", "Site"},
	"col.block":      {"المربع", "Block"},
	"col.zone":       {"المنطقة", "Zone"},
	"col.system":     {"النظام", "System"},
	"col.contractor": {"المقاول", "Contractor"},
	"col.phase":      {"المرحلة", "Phase"},
	"col.party":      {"الجهة", "Party"},
	"col.days":       {"الأيام", "Days"},
	"col.perday":     {"يوميًا", "Per day"},
	"col.actual":     {"الفعلي (متوسط)", "Actual (mean)"},
	"col.bench":      {"المعيار", "Benchmark"},
	"col.delta":      {"الفرق", "Difference"},
	"col.sr":         {"رقم البلاغ", "SR"},
	"col.opened":     {"تاريخ الفتح", "Opened"},
	"col.category":   {"الفئة", "Category"},
	"col.prio":       {"الأولوية", "Priority"},
	"col.source":     {"المصدر", "Source"},
	"col.level":      {"المستوى", "Level"},
	"col.none":       {"بلا تصعيد", "Not escalated"},
	"rank":           {"#", "#"},
	"col.within":     {"في حدود المستهدف", "Within target"},
	"before":         {"قبل", "before"},
	"lvl":            {"المستوى", "Level"},
	"hours.lede":     {"عدد البلاغات في كل ساعة من ساعات اليوم في الأيام الأخيرة من النطاق؛ وكلما اشتد اللون زاد العدد.", "Requests per hour of day over the latest days in scope; darker cells mean more requests."},
	"hours.profile":  {"مجموع كل ساعة", "Total per hour"},
	"slow.lede":      {"أطول البلاغات معالجةً، وليس فيها شيء من البيانات الشخصية.", "The requests that took longest to resolve. No personal data is included."},
	"bench.lede":     {"المعيار من تقرير الموسم، وهو «متوسط»، فيُقارَن هنا بالمتوسط الفعلي للمرحلة والجهة نفسيهما.", "Benchmarks come from the season report and are means, so they are compared here with the actual mean for the same phase and party."},
	"bench.slower":   {"أبطأ", "slower"},
	"bench.faster":   {"أسرع", "faster"},
	"esc.ladder":     {"سلّم التصعيد", "Escalation ladder"},
	"esc.bysite":     {"نسبة التصعيد بحسب المشعر", "Escalation rate by site"},
	"esc.byparty":    {"نسبة التصعيد بحسب جهة المعالجة", "Escalation rate by handling party"},
	"ch.sources":     {"مصادر البلاغات", "Request sources"},
	"ch.priority":    {"توزيع الأولوية", "Priority mix"},
	"ch.party":       {"جهة المعالجة", "Handling party"},
	"geo.lede":       {"توزيع البلاغات على المشاعر الثلاثة، وزمن الاستجابة ونسبة التصعيد في كل مشعر.", "How requests spread across the three sites, with response time and escalation per site."},
	"blocks.lede":    {"أرقام الخريطة توافق ترتيب الجدول.", "Numbers on the map match the table rank."},
	"cats.lede":      {"الأنظمة مرتبةً بحسب عدد البلاغات، ومعها النسبة التراكمية؛ والخط المتقطع عند 80%.", "Systems ranked by requests with the cumulative share; the dashed line marks 80%."},
	"contr.lede":     {"نسبة ما أنجزه كل مقاول من بلاغاته في حدود مستهدف الاستجابة (≤ %s). والشريط الأحمر دليل على أن الوسيط جاوز المستهدف.", "Share of each contractor's requests handled within the response target (≤ %s). A brick bar means the median is over target."},
	"m.defs":         {"تعريفات المؤشرات", "KPI definitions"},
	"m.def.resp":     {"زمن الاستجابة: من فتح البلاغ حتى أول استجابة ميدانية.", "Response time: from the request being opened to the first field response."},
	"m.def.res":      {"زمن المعالجة: من فتح البلاغ حتى إغلاقه محلولًا.", "Resolution time: from the request being opened to its resolution."},
	"m.def.median":   {"الوسيط: القيمة التي يقع نصف البلاغات دونها، ولا يتأثر بالقيم المتطرفة.", "Median: the value half of requests fall under; robust to outliers."},
	"m.def.within":   {"في حدود المستهدف: نسبة ما أُنجز في حدود المستهدف من البلاغات المسجَّل زمنها.", "Within target: share of requests with a recorded time handled within the target."},
	"m.def.esc":      {"التصعيد: كل بلاغ له مستوى تصعيد في الاستجابة أو المعالجة.", "Escalated: a request with any response or resolution escalation level."},
	"m.def.targets":  {"المستهدفات: معيار كدانة من تقرير الموسم للمرحلة المختارة (الاستجابة %s، المعالجة %s).", "Targets: Kidana benchmark from the season report for the selected phase (response %s, resolution %s)."},
	"m.phases":       {"المراحل", "Phases"},
	"m.quality":      {"جودة البيانات", "Data quality"},
	"q.total":        {"مجموع البلاغات في النطاق", "Requests in scope"},
	"q.unmapped":     {"بلا موقع صالح على الخريطة", "Without a valid map location"},
	"q.noresp":       {"بلا زمن استجابة مسجَّل", "No response time recorded"},
	"q.nores":        {"بلا زمن معالجة مسجَّل", "No resolution time recorded"},
	"q.noblock":      {"بلا مربع محدَّد", "No camp block"},
	"q.note":         {"البلاغات التي لم يُسجَّل لها زمن تُستبعد من حساب الأزمنة وحده، وتبقى في الأعداد.", "Requests without a recorded time are left out of time calculations only; they still count."},
	"q.privacy":      {"ليس في التقرير أسماء مقدِّمي البلاغات ولا أرقامهم ولا شيء من بياناتهم الشخصية.", "The report contains no requester names, phone numbers or other personal data."},
	"map.note":       {"خريطة الأساس © OpenStreetMap · CARTO", "Basemap © OpenStreetMap · CARTO"},
	"vital":          {"عدد الأنظمة التي فيها 80% من البلاغات", "Systems making up 80% of requests"},
	"none":           {"لا بيانات في هذا النطاق.", "No data in this scope."},
}

// RT returns a report string.
func RT(lang, key string) string {
	v, ok := rpStrings[key]
	if !ok {
		return key
	}
	if lang == "en" {
		return v[1]
	}
	return v[0]
}

// ------------------------------------------------------------------ helpers

// PctP formats an optional percentage.
func PctP(v *float64) string {
	if v == nil {
		return "—"
	}
	return Pct(*v)
}

// SpanT is SpanText with a dash for nil.
func SpanT(lang string, v *float64) string { return SpanText(lang, v) }

// BarPct returns a CSS width for v/max, clamped to [0, 100].
func BarPct(v, max float64) string {
	if max <= 0 || v <= 0 {
		return "0%"
	}
	return strconv.FormatFloat(math.Min(100, 100*v/max), 'f', 1, 64) + "%"
}

// BarP is BarPct for an optional percentage of 100.
func BarP(v *float64) string {
	if v == nil {
		return "0%"
	}
	return BarPct(*v, 100)
}

// Under reports whether a within-target share is under half (median over target).
func Under(v *float64) bool { return v != nil && *v < 50 }

func sprintf(f string, a ...any) string { return fmt.Sprintf(f, a...) }

func atoi(s string) int { n, _ := strconv.Atoi(s); return n }

// Hour2 formats an hour of day "07".
func Hour2(h int) string { return fmt.Sprintf("%02d", h) }

// Num2 formats a section number "01".
func Num2(n int) string { return fmt.Sprintf("%02d", n) }

// DateRange renders "dd/mm/yyyy – dd/mm/yyyy".
func DateRange(a, b string) string {
	if a == "" {
		return "—"
	}
	if a == b {
		return dmy(a)
	}
	return dmy(a) + " – " + dmy(b)
}

// DMY renders a yyyy-mm-dd date as dd/mm/yyyy.
func DMY(d string) string { return dmy(d) }

// DaysIn counts calendar days in [a, b].
func DaysIn(a, b string) int {
	ta, e1 := time.Parse("2006-01-02", a)
	tb, e2 := time.Parse("2006-01-02", b)
	if e1 != nil || e2 != nil {
		return 0
	}
	return int(tb.Sub(ta).Hours()/24) + 1
}

// HeatAlpha maps a count to a cell opacity (sqrt keeps quiet hours visible).
func HeatAlpha(n, max int) string {
	if n <= 0 || max <= 0 {
		return "0"
	}
	return strconv.FormatFloat(0.08+0.92*math.Sqrt(float64(n)/float64(max)), 'f', 3, 64)
}

// HeatInk picks a legible text colour for a heat cell.
func HeatInk(n, max int) string {
	if max > 0 && math.Sqrt(float64(n)/float64(max)) > 0.62 {
		return "#ffffff"
	}
	return "var(--kd-ink-80)"
}

// HourTotals sums the hour grid by hour.
func HourTotals(g models.HourGrid) (tot [24]int, max int) {
	for _, row := range g.Counts {
		for h, n := range row {
			tot[h] += n
		}
	}
	for _, n := range tot {
		if n > max {
			max = n
		}
	}
	return
}

// LadderMax is the largest escalated count (levels 1–4) on either ladder.
func LadderMax(l models.EscalationLadder) int {
	m := 0
	for i := 1; i <= 4; i++ {
		m = max(m, l.Response[i], l.Resolution[i])
	}
	return m
}

// RateMax is the largest share in a set of rate rows.
func RateMax(rows []models.RateRow, esc bool) float64 {
	m := 0.0
	for _, r := range rows {
		v := r.Share
		if esc {
			v = r.EscPct
		}
		m = math.Max(m, v)
	}
	return m
}

// TopBlocksShare is the % of requests in the listed blocks.
func TopBlocksShare(vm ReportVM) float64 {
	n := 0
	for _, b := range vm.R.Blocks {
		n += b.Count
	}
	return pctOf(n, vm.R.KPIs.Total)
}

func pctOf(n, total int) float64 {
	if total == 0 {
		return 0
	}
	return math.Round(1000*float64(n)/float64(total)) / 10
}

// VitalFew is how many categories make up 80% (0 if the top list never does).
func VitalFew(r models.Report) int {
	for i, c := range r.Categories {
		if c.CumPct >= 80 {
			return i + 1
		}
	}
	return 0
}

// CatMax is the largest category count.
func CatMax(r models.Report) int {
	if len(r.Categories) == 0 {
		return 0
	}
	return r.Categories[0].Count
}

// SiteMax is the largest site count.
func SiteMax(r models.Report) int {
	m := 0
	for _, s := range r.Sites {
		m = max(m, s.Count)
	}
	return m
}

// BenchMax is the largest actual or benchmark mean in one measure.
func BenchMax(r models.Report, resolution bool) float64 {
	m := 0.0
	for _, p := range r.Charts.Phases {
		a, b := p.ResponseMin, p.BenchmarkResponseMin
		if resolution {
			a, b = p.ResolutionMin, p.BenchmarkResolutionMin
		}
		if a != nil {
			m = math.Max(m, *a)
		}
		if b != nil {
			m = math.Max(m, *b)
		}
	}
	return m
}

// FPtr dereferences an optional float for bar widths.
func FPtr(v *float64) float64 {
	if v == nil {
		return 0
	}
	return *v
}

// Delta renders actual-vs-benchmark as "+12%" / "−8%" with its direction.
func Delta(lang string, a, b *float64) (string, bool) {
	if a == nil || b == nil || *b == 0 {
		return "—", false
	}
	d := 100 * (*a - *b) / *b
	s := strconv.FormatFloat(math.Abs(d), 'f', 0, 64) + "% "
	if d > 0 {
		return s + RT(lang, "bench.slower"), true
	}
	return s + RT(lang, "bench.faster"), false
}

// PartyLabel names a benchmark party.
func PartyLabel(lang, p string) string {
	if p == "Kidana" {
		return T(lang, "kpi.kidana")
	}
	return T(lang, "kpi.external")
}

// RateLabel picks the localised label of a rate row.
func RateLabel(lang string, r models.RateRow) string {
	if l := Pick(lang, r.AR, r.EN); l != "" {
		return l
	}
	return r.Key
}

// PriorityLabel names a priority code.
func PriorityLabel(lang string, p int) string { return T(lang, "priority."+strconv.Itoa(p)) }

// SecMin converts optional seconds to optional minutes.
func SecMin(s *int64) *float64 {
	if s == nil {
		return nil
	}
	v := float64(*s) / 60
	return &v
}

// Contractor counts under half within target, among those with a share.
func ContractorsUnder(r models.Report) (under, n int) {
	for _, c := range r.Contractors {
		if c.RespWithin != nil {
			n++
			if *c.RespWithin < 50 {
				under++
			}
		}
	}
	return
}

// BenchSlower counts actual means above their benchmark.
func BenchSlower(r models.Report) (slower, n int) {
	for _, p := range r.Charts.Phases {
		for _, pair := range [][2]*float64{{p.ResponseMin, p.BenchmarkResponseMin}, {p.ResolutionMin, p.BenchmarkResolutionMin}} {
			if pair[0] != nil && pair[1] != nil {
				n++
				if *pair[0] > *pair[1] {
					slower++
				}
			}
		}
	}
	return
}

// MapPins is the JSON the report script uses to number the hot blocks.
func MapPins(vm ReportVM) string {
	type pin struct {
		N   int     `json:"n"`
		Lon float64 `json:"lon"`
		Lat float64 `json:"lat"`
	}
	var out []pin
	for i, b := range vm.R.Blocks {
		if b.Lon != 0 && b.Lat != 0 {
			out = append(out, pin{i + 1, b.Lon, b.Lat})
		}
	}
	j, _ := json.Marshal(out)
	return string(j)
}

// SiteViewJSON is the camera for a site mini-map.
func SiteViewJSON(site string) string {
	v := models.SiteViews[site]
	j, _ := json.Marshal(map[string]float64{"lon": v.Lon, "lat": v.Lat, "zoom": v.Zoom})
	return string(j)
}

// ReportHref links to the report (pdf: the PDF download) for the filter.
func ReportHref(f models.Filter, pdf bool) templ.SafeURL {
	q := f.Values()
	q.Del("page")
	q.Del("sort")
	q.Del("dir")
	q.Set("lang", f.Lang)
	path := "/report"
	if pdf {
		path = "/report.pdf"
	}
	return templ.SafeURL(path + "?" + q.Encode())
}

// ReportFileName is the download name: ASCII, scope-tagged, dated.
func ReportFileName(f models.Filter, now time.Time) string {
	return exportName("Kidana-Mashaer-Report_1447_", f, now) + ".pdf"
}

// CSVFileName names the requests export like the report.
func CSVFileName(f models.Filter, now time.Time) string {
	return exportName("Kidana-Mashaer-Requests_1447_", f, now) + ".csv"
}

func exportName(prefix string, f models.Filter, now time.Time) string {
	scope := "All"
	switch f.Site {
	case "MINA":
		scope = "Mina"
	case "ARAFAT":
		scope = "Arafat"
	case "MUZDALFA":
		scope = "Muzdalifah"
	}
	if f.Period != "" {
		scope += "-" + f.Period
	}
	if f.Treat != "" || f.Priority != 0 || f.C1 != "" || f.C2 != "" || f.C3 != "" || f.C4 != "" || f.Contractor != "" || f.Source != "" || f.From != "" || f.To != "" || f.Q != "" {
		scope += "-Filtered"
	}
	switch f.Out {
	case models.OutIgnore:
		scope += "-ExtremesIgnored"
	case models.OutOnly:
		scope += "-ExtremesOnly"
	}
	lang := "AR"
	if f.Lang == "en" {
		lang = "EN"
	}
	return prefix + scope + "_" + lang + "_" + now.Format("20060102")
}

// ------------------------------------------------------------------ findings

// iso wraps free text (Arabic names inside English sentences and vice
// versa) in a first-strong isolate so quotes and punctuation stay put.
func iso(s string) string { return "\u2068" + s + "\u2069" }

func findings(vm ReportVM) []string {
	r, l := vm.R, vm.Lang
	k := r.KPIs
	ar := l != "en"
	var out []string
	add := func(a, e string, args ...any) {
		if ar {
			out = append(out, fmt.Sprintf(a, args...))
		} else {
			out = append(out, fmt.Sprintf(e, args...))
		}
	}
	if k.Total == 0 {
		return nil
	}
	days := DaysIn(r.FirstDay, r.LastDay)
	add("سُجّل %s في %s (%s – %s)، وبلغت الذروة %s يوم %s.",
		"%s were logged over %s (%s – %s), peaking at %s on %s.",
		CountText(l, k.Total, "n.request"), CountText(l, days, "n.day.gen"), DMY(r.FirstDay), DMY(r.LastDay), CountText(l, r.PeakDay.Count, "n.request.acc"), DMY(r.PeakDay.Date))
	var ready, oper *models.PhaseRow
	for i := range r.Phases {
		switch r.Phases[i].Period {
		case models.PeriodReadiness:
			ready = &r.Phases[i]
		case models.PeriodOperation:
			oper = &r.Phases[i]
		}
	}
	if ready != nil && oper != nil && ready.PerDay > 0 {
		add("ارتفع المعدل اليومي من %s في الجاهزية إلى %s في التشغيل (×%s).",
			"The daily rate rose from %s in Readiness to %s in Operation (×%s).",
			perDayN(l, ready.PerDay), perDayN(l, oper.PerDay), Dec(oper.PerDay/ready.PerDay, 1))
	}
	if k.MedianResponseMin != nil && k.ResponseWithinPct != nil {
		tgt := k.TargetResponseMin
		switch k.Out {
		case models.OutIgnore:
			add("استُجيب لنصف البلاغات في %s أو أقل (الوسيط)، و%s منها في حدود المستهدف (≤ %s)؛ والمتوسط %s بعد استبعاد %s.",
				"Half of requests got a response within %s (median) and %s were within target (≤ %s); with %s ignored the mean is %s.",
				append([]any{SpanTextLong(l, k.MedianResponseMin), Pct(*k.ResponseWithinPct), SpanTextLong(l, &tgt)}, pickArgs(l, SpanTextLong(l, k.AvgResponseMin), CountText(l, k.ExtremeResp, "n.xtime.gen"))...)...)
		case models.OutOnly:
			add("في البلاغات المتطرفة: وسيط الاستجابة %[1]s، ولم يُنجَز في حدود المستهدف (≤ %[3]s) إلا %[2]s منها؛ والمتوسط %[4]s.",
				"Among extreme requests the median response is %s and only %s were within target (≤ %s); the mean is %s.",
				SpanTextLong(l, k.MedianResponseMin), Pct(*k.ResponseWithinPct), SpanTextLong(l, &tgt), SpanTextLong(l, k.AvgResponseMin))
		default:
			add("استُجيب لنصف البلاغات في %s أو أقل (الوسيط)، و%s منها في حدود المستهدف (≤ %s)؛ أما المتوسط (%s) فترفعه بلاغات قليلة بقيت مفتوحة طويلًا.",
				"Half of requests got a response within %s (median) and %s were within target (≤ %s); the mean (%s) is inflated by a few requests left open for long.",
				SpanTextLong(l, k.MedianResponseMin), Pct(*k.ResponseWithinPct), SpanTextLong(l, &tgt), SpanTextLong(l, k.AvgResponseMin))
		}
	}
	if n := VitalFew(r); n > 0 && len(r.Categories) > 0 {
		c := r.Categories[0]
		add("تستحوذ %s على 80%% من البلاغات، يتصدرها «%s» بنسبة %s.",
			"%s account for 80%% of requests, led by “%s” at %s.",
			CountText(l, n, "n.system"), iso(Pick(l, c.AR, c.EN)), Pct(c.Share))
	}
	// Weakest contractor with real volume.
	var worst *models.ContractorRow
	for i := range r.Contractors {
		c := &r.Contractors[i]
		if c.Count >= 50 && c.RespWithin != nil && (worst == nil || *c.RespWithin < *worst.RespWithin) {
			worst = c
		}
	}
	if worst != nil {
		add("أدنى المقاولين التزامًا «%[1]s»: لم يُنجز في حدود مستهدف الاستجابة إلا %[2]s من بلاغاته (%[3]s)، ووسيطه %[4]s.",
			"Lowest contractor compliance: “%s” — only %s of its %s requests within the response target, median %s.",
			iso(worst.Name), PctP(worst.RespWithin), Int(worst.Count), SpanTextLong(l, worst.RespMed))
	}
	if len(r.Blocks) > 0 {
		b := r.Blocks[0]
		add("أكثر المربعات بلاغًا %s في %s، وفيه %s أبرزها «%s».",
			"Busiest block: %s in %s with %s, mostly “%s”.",
			iso(b.Block), SiteLabel(l, b.Site), CountText(l, b.Count, "n.request"), iso(Pick(l, b.TopAR, b.TopEN)))
	}
	if g := r.Hours; g.Peak.Count > 0 {
		add("أشد الساعات ازدحامًا الساعة %02d:00 يوم %s، وفيها %s.",
			"Busiest hour: %02d:00 on %s with %s.",
			g.Peak.Hour, DMY(g.Peak.Date), CountText(l, g.Peak.Count, "n.request"))
	}
	if q := r.Quality; q.NoResponse > 0 {
		add("لم يُسجَّل زمن استجابة لـ %s (%s)، فاستُبعدت من حساب الأزمنة.",
			"%s (%s) have no recorded response time and are left out of time figures.",
			CountText(l, q.NoResponse, "n.request.gen"), Pct(pctOf(q.NoResponse, q.Total)))
	}
	return out
}

// ------------------------------------------------------------------ titles

// ActionTitle is the takeaway sentence that heads each section page.
func ActionTitle(vm ReportVM, section string) string {
	r, l := vm.R, vm.Lang
	ar := l != "en"
	pick := func(a, e string, args ...any) string {
		if ar {
			return fmt.Sprintf(a, args...)
		}
		return fmt.Sprintf(e, args...)
	}
	switch section {
	case "season":
		if r.PeakDay.Count > 0 {
			return pick("بلغت البلاغات ذروتها: %s يوم %s", "Requests peaked at %s on %s", CountText(l, r.PeakDay.Count, "n.request"), DMY(r.PeakDay.Date))
		}
	case "geo":
		best := models.SiteRow{}
		for _, s := range r.Sites {
			if s.Count > best.Count {
				best = s
			}
		}
		if best.Count > 0 {
			return pick("تستقبل %s %s من البلاغات", "%s carries %s of all requests", SiteLabel(l, best.Site), Pct(best.Share))
		}
	case "blocks":
		if len(r.Blocks) > 0 {
			return pick("يقع %[2]s من البلاغات في أكثر %[1]s ازدحامًا، أولها %[3]s", "The %s busiest blocks hold %s of requests, led by %s",
				CountText(l, len(r.Blocks), "n.block.gen"), Pct(TopBlocksShare(vm)), iso(r.Blocks[0].Block))
		}
	case "cats":
		if n := VitalFew(r); n > 0 {
			return pick("تستحوذ %s فحسب على 80%% من البلاغات", "Just %s account for 80%% of requests", CountText(l, n, "n.system"))
		}
		if len(r.Categories) > 0 {
			return pick("تستحوذ أعلى %s على %s من البلاغات", "The top %s account for %s of requests", CountText(l, len(r.Categories), "n.system.gen"), Pct(r.Categories[len(r.Categories)-1].CumPct))
		}
	case "contractors":
		if u, n := ContractorsUnder(r); n > 0 {
			return pick("يُنجز %d من %s أقلَّ من نصف بلاغاتهم في حدود مستهدف الاستجابة", "%d of %s handle under half their requests within the response target", u, CountText(l, n, "n.contractor.gen"))
		}
	case "bench":
		if s, n := BenchSlower(r); n > 0 {
			return pick("%d من %s أبطأ من معيار تقرير الموسم", "%d of %s are slower than the season-report benchmark", s, CountText(l, n, "n.compare.gen"))
		}
	case "esc":
		return pick("صُعّد %s من البلاغات، وبلغ %s منها المستوى الرابع", "%s of requests were escalated; %s reached level 4",
			Pct(r.KPIs.EscalationPct), Int(max(r.Ladder.Response[4], r.Ladder.Resolution[4])))
	case "channels":
		if len(r.Sources) > 0 {
			return pick("جاء %[2]s من البلاغات عن طريق «%[1]s»", "“%s” raised %s of requests", iso(RateLabel(l, r.Sources[0])), Pct(r.Sources[0].Share))
		}
	case "hours":
		if r.Hours.Peak.Count > 0 {
			return pick("أشد الساعات ازدحامًا %02d:00 يوم %s، وفيها %s", "The busiest hour was %02d:00 on %s with %s",
				r.Hours.Peak.Hour, DMY(r.Hours.Peak.Date), CountText(l, r.Hours.Peak.Count, "n.request"))
		}
	case "slow":
		if len(r.Slowest) > 0 && r.Slowest[0].ResSec != nil {
			return pick("استغرقت معالجة أبطأ بلاغ %s", "The slowest request took %s to resolve", SpanTextLong(l, SecMin(r.Slowest[0].ResSec)))
		}
	}
	return RT(l, "s."+section)
}

// ------------------------------------------------------------------ timeline

// TimelineSVG draws daily requests as an inline SVG (vector in the PDF):
// phase bands, the Day of Arafah rule and a callout on the peak day. Time
// runs right-to-left in Arabic, matching the dashboard.
func TimelineSVG(vm ReportVM) templ.Component {
	return templ.Raw(timelineSVG(vm))
}

func timelineSVG(vm ReportVM) string {
	r, l := vm.R, vm.Lang
	rtl := l != "en"
	pts := r.Charts.Daily
	if len(pts) == 0 {
		return ""
	}
	first, err1 := time.Parse("2006-01-02", pts[0].Date)
	last, err2 := time.Parse("2006-01-02", pts[len(pts)-1].Date)
	if err1 != nil || err2 != nil {
		return ""
	}
	n := int(last.Sub(first).Hours()/24) + 1
	counts := make([]int, n)
	p1 := make([]int, n)
	maxC := 0
	for _, p := range pts {
		d, err := time.Parse("2006-01-02", p.Date)
		if err != nil {
			continue
		}
		i := int(d.Sub(first).Hours() / 24)
		if i >= 0 && i < n {
			counts[i], p1[i] = p.Count, p.P1
			maxC = max(maxC, p.Count)
		}
	}
	const W, H = 728.0, 300.0
	const top, bottom, padS, padE = 30.0, 26.0, 34.0, 8.0
	plotW, plotH := W-padS-padE, H-top-bottom
	step := plotW / float64(n)
	xAt := func(i int) float64 { // left edge of day i
		if rtl {
			return padE + plotW - float64(i+1)*step
		}
		return padS + float64(i)*step
	}
	x0, x1 := padS, W-padE // plot span
	if rtl {
		x0, x1 = padE, W-padS
	}
	yMax := niceCeil(float64(maxC))
	yAt := func(v float64) float64 { return top + plotH - plotH*v/yMax }
	idx := func(d string) int {
		t, err := time.Parse("2006-01-02", d)
		if err != nil {
			return -1
		}
		return int(t.Sub(first).Hours() / 24)
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<svg class="rp-svg" viewBox="0 0 %g %g" role="img" aria-label="%s" xmlns="http://www.w3.org/2000/svg">`, W, H, html.EscapeString(RT(l, "s.season")))
	// Phase bands.
	band := func(fromD, toD, fill, label string) {
		a, z := idx(fromD), idx(toD)
		if a < 0 {
			a = 0
		}
		if z < 0 || z >= n {
			z = n - 1
		}
		if a > z || a >= n {
			return
		}
		x1, x2 := xAt(a), xAt(z)
		if rtl {
			x1, x2 = x2, x1
		}
		x2 += step
		fmt.Fprintf(&b, `<rect x="%.1f" y="%g" width="%.1f" height="%g" fill="%s"/>`, x1, top-14, x2-x1, plotH+14, fill)
		lx, anchor := x1+4, "start"
		if rtl {
			lx, anchor = x2-4, "end"
		}
		fmt.Fprintf(&b, `<text x="%.1f" y="%g" font-size="9" fill="var(--kd-ink-80)" text-anchor="%s" font-weight="600">%s</text>`, lx, top-4, anchor, html.EscapeString(label))
	}
	pb := r.Charts.Phase
	if pb.ReadinessStart != "" && pb.OperationStart != "" {
		opPrev := ""
		if t, err := time.Parse("2006-01-02", pb.OperationStart); err == nil {
			opPrev = t.AddDate(0, 0, -1).Format("2006-01-02")
		}
		band(pb.ReadinessStart, opPrev, "rgba(98,125,76,0.08)", PeriodLabel(l, models.PeriodReadiness))
		band(pb.OperationStart, last.Format("2006-01-02"), "rgba(181,150,102,0.12)", PeriodLabel(l, models.PeriodOperation))
	}
	// Grid + y labels.
	for i := 0; i <= 3; i++ {
		v := yMax * float64(i) / 3
		y := yAt(v)
		fmt.Fprintf(&b, `<line x1="%g" x2="%g" y1="%.1f" y2="%.1f" stroke="var(--kd-ink-10)" stroke-width="0.8"/>`, x0, x1, y, y)
		lx, anchor := padS-5, "end"
		if rtl {
			lx, anchor = W-2, "end"
		}
		fmt.Fprintf(&b, `<text x="%.1f" y="%.1f" font-size="8.5" fill="var(--kd-ink-60)" text-anchor="%s" class="num">%s</text>`, lx, y+3, anchor, Int(int(v)))
	}
	// Bars.
	bw := math.Max(1, step*0.72)
	for i, c := range counts {
		if c == 0 {
			continue
		}
		x := xAt(i) + (step-bw)/2
		y := yAt(float64(c))
		fill := "var(--kd-gold)"
		fmt.Fprintf(&b, `<rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" rx="%.1f" fill="%s"/>`, x, y, bw, top+plotH-y, math.Min(1.5, bw/3), fill)
		if p1[i] > 0 {
			py := yAt(float64(p1[i]))
			fmt.Fprintf(&b, `<rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" fill="var(--kd-fail)" opacity="0.85"/>`, x, py, bw, top+plotH-py)
		}
	}
	// Arafah rule.
	if a := idx(pb.Arafah); a >= 0 && a < n {
		x := xAt(a) + step/2
		fmt.Fprintf(&b, `<line x1="%.1f" x2="%.1f" y1="%g" y2="%g" stroke="var(--kd-ink)" stroke-width="1" stroke-dasharray="3 2"/>`, x, x, top-14, top+plotH)
	}
	// Peak callout.
	if pk := idx(r.PeakDay.Date); pk >= 0 && pk < n {
		x := xAt(pk) + step/2
		y := yAt(float64(counts[pk]))
		lab := Int(counts[pk]) + " · " + DMY(r.PeakDay.Date)[:5]
		anchor := "end"
		dx := -5.0
		if (rtl && x < W/2) || (!rtl && x < W/2) {
			anchor, dx = "start", 5
		}
		fmt.Fprintf(&b, `<circle cx="%.1f" cy="%.1f" r="2.6" fill="var(--kd-ink)"/>`, x, y)
		fmt.Fprintf(&b, `<text x="%.1f" y="%.1f" font-size="9.5" font-weight="700" fill="var(--kd-ink)" text-anchor="%s" class="num" direction="ltr">%s</text>`, x+dx, y+3.5, anchor, html.EscapeString(lab))
	}
	// X labels (weekly).
	every := max(1, int(math.Ceil(float64(n)/10)))
	for i := 0; i < n; i += every {
		d := first.AddDate(0, 0, i)
		x := xAt(i) + step/2
		fmt.Fprintf(&b, `<text x="%.1f" y="%g" font-size="8.5" fill="var(--kd-ink-60)" text-anchor="middle" class="num" direction="ltr">%s</text>`, x, H-8, d.Format("02/01"))
	}
	fmt.Fprintf(&b, `<line x1="%g" x2="%g" y1="%g" y2="%g" stroke="var(--kd-ink-30)" stroke-width="0.8"/>`, x0, x1, top+plotH, top+plotH)
	b.WriteString(`</svg>`)
	return b.String()
}

func niceCeil(v float64) float64 {
	if v <= 0 {
		return 1
	}
	p := math.Pow(10, math.Floor(math.Log10(v)))
	for _, m := range []float64{1, 1.5, 2, 2.5, 3, 4, 5, 6, 8, 10} {
		if m*p >= v {
			return m * p
		}
	}
	return 10 * p
}

// perDayN: a daily rate as a counted phrase after «من/إلى» ("163 بلاغًا").
func perDayN(l string, v float64) string {
	if l != "ar" {
		return Dec(v, 0)
	}
	return CountText(l, int(math.Round(v)), "n.request.gen")
}
