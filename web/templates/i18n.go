package templates

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/HZamzami/mashaer-analytics/internal/models"
)

// dict holds every UI string in Arabic and English. Copy follows the Kidana
// kit's tone: short, direct, no system jargon («SLA», «API»).
var dict = map[string][2]string{
	"app.title":           {"لوحة عمليات المشاعر", "Mashaer operations"},
	"app.sub":             {"بلاغات الصيانة والتشغيل · حج 1447هـ", "Service requests · Hajj 1447H"},
	"app.updated":         {"آخر استيراد", "Last import"},
	"skip":                {"تخطَّ إلى الخريطة", "Skip to map"},
	"lang.switch":         {"English", "العربية"},
	"lang.switch.aria":    {"Switch to English", "التبديل إلى العربية"},
	"night.on":            {"خريطة ليلية", "Night map"},
	"night.off":           {"خريطة نهارية", "Day map"},
	"reset":               {"إعادة ضبط", "Reset"},
	"report.pdf":          {"تقرير PDF", "PDF report"},
	"search":              {"بحث", "Search"},
	"empty.reset":         {"إلغاء التصفية كلها", "Clear all filters"},
	"more.filters":        {"التصنيف والتاريخ", "Category and dates"},
	"more.hide":           {"إخفاء التصنيف والتاريخ", "Hide category and dates"},
	"search.ph":           {"رقم البلاغ، مربع، مقاول، نوع العطل أو كلمة من الوصف…", "SR number, block, contractor, issue type or a word from the details…"},
	"search.hint":         {"يبحث في رقم البلاغ والمربع والمنطقة والمقاول والتصنيفات ونص الوصف. ولا يبحث في أسماء المبلِّغين ولا أرقام جوالاتهم.", "Searches SR number, block, zone, contractor, categories and the request details. Never names or phone numbers."},
	"search.clear":        {"مسح البحث", "Clear search"},
	"search.none":         {"لا نتائج لـ", "No results for"},
	"out":                 {"الأزمنة المتطرفة", "Extreme times"},
	"out.all":             {"إدخال الأزمنة كلها", "Include all times"},
	"out.ignore":          {"استبعاد المتطرفة من الحساب", "Ignore in calculations"},
	"out.only":            {"البلاغات المتطرفة وحدها", "Show extreme requests only"},
	"out.hint":            {"الزمن المتطرف: أطول من المعتاد بكثير (بقي البلاغ مفتوحًا أيامًا). و«الاستبعاد» يُبقي البلاغ في العدّ، ولا يُخرج إلا زمنه من الوسيط والمتوسط ونسبة الالتزام؛ فلا يكاد الوسيط يتغيّر، ويصير للمتوسط دلالة.", "Extreme = far longer than usual (the request stayed open for days). «Ignore» keeps the request in every count and leaves only its time out of the median, mean and within-target share. The median barely moves; the mean becomes meaningful."},
	"fence":               {"حدّ التطرف", "Extreme above"},
	"fence.auto":          {"تلقائي", "Automatic"},
	"fence.auto.hint":     {"حدّ إحصائي محسوب من الموسم كاملًا (قاعدة توكي على المقياس اللوغاريتمي)", "Statistical threshold from the whole season (Tukey rule on the log scale)"},
	"fence.resp":          {"استجابة", "response"},
	"fence.res":           {"معالجة", "resolution"},
	"fence.over":          {"أكثر من", "over"},
	"x.includes":          {"يشمل", "includes"},
	"x.ignored":           {"استُبعد", "ignored"},
	"x.times":             {"زمنًا متطرفًا", "extreme times"},
	"x.ignore":            {"استبعادها", "Ignore them"},
	"x.showall":           {"إظهار الكل", "Show all"},
	"x.only":              {"المتطرفة وحدها", "extremes only"},
	"x.badge":             {"متطرف", "Extreme"},
	"x.badge.hint":        {"أطول من حدّ التطرف", "Longer than the extreme threshold"},
	"filters.toggle":      {"التصفية", "Filters"},
	"export":              {"تصدير", "Export"},
	"export.pdf":          {"تقرير PDF…", "PDF report…"},
	"export.pdf.hint":     {"اختر الأقسام واللغة", "Choose sections and language"},
	"export.preview":      {"معاينة التقرير", "Preview report"},
	"export.csv":          {"بيانات CSV", "Data (CSV)"},
	"export.csv.hint":     {"البلاغات المعروضة بلا بيانات شخصية، وتُفتح في Excel", "Requests shown, no personal data — opens in Excel"},
	"export.link":         {"نسخ رابط العرض", "Copy link to this view"},
	"export.link.hint":    {"رابط يفتح اللوحة بالتصفية نفسها", "Opens the dashboard with the same filters"},
	"export.copied":       {"نُسخ الرابط", "Link copied"},
	"rd.title":            {"تقرير PDF", "PDF report"},
	"rd.sub":              {"يُبنى التقرير من البيانات المعروضة الآن.", "The report is built from the data currently shown."},
	"rd.scope":            {"النطاق", "Scope"},
	"rd.scope.all":        {"كل البيانات", "All data"},
	"rd.sections":         {"الأقسام", "Sections"},
	"rd.all":              {"الكل", "All"},
	"rd.none":             {"لا شيء", "None"},
	"rd.lang":             {"لغة التقرير", "Report language"},
	"rd.download":         {"تنزيل PDF", "Download PDF"},
	"rd.cover":            {"يُضاف الغلاف في كل حال.", "The cover is always included."},
	"rd.pick":             {"اختر قسمًا واحدًا على الأقل.", "Pick at least one section."},
	"close":               {"إغلاق", "Close"},
	"report.hint":         {"تنزيل تقرير PDF للبيانات المعروضة بحسب التصفية الحالية", "Download a PDF report of the data shown (current filters apply)"},
	"report.busy":         {"جارٍ إعداد التقرير…", "Preparing report…"},
	"report.fail":         {"تعذّر إنشاء التقرير — فُتحت نسخة للطباعة", "Could not create the PDF — opened a printable version"},
	"report.done":         {"نُزِّل التقرير", "Report downloaded"},
	"report.preview":      {"معاينة", "Preview"},
	"report.preview.hint": {"فتح نسخة التقرير في تبويب جديد", "Open the report in a new tab"},
	"upload":              {"رفع بيانات", "Upload data"},

	"site.all":      {"كل المشاعر", "All Mashaer"},
	"site.MINA":     {"منى", "Mina"},
	"site.MUZDALFA": {"مزدلفة", "Muzdalifah"},
	"site.ARAFAT":   {"عرفات", "Arafat"},
	"sites.aria":    {"المشعر", "Holy site"},

	"period":             {"المرحلة", "Phase"},
	"period.all":         {"كل المراحل", "All phases"},
	"period.Preparation": {"التحضير", "Preparation"},
	"period.Readiness":   {"الجاهزية", "Readiness"},
	"period.Operation":   {"التشغيل", "Operation"},

	"treat":                {"جهة المعالجة", "Handled by"},
	"treat.all":            {"الكل", "All"},
	"treat.Kidana Assets":  {"أصول كدانة", "Kidana assets"},
	"treat.External Party": {"جهات خارجية", "External party"},

	"priority":     {"الأولوية", "Priority"},
	"priority.all": {"الكل", "All"},
	"priority.1":   {"طارئ (1)", "Emergency (P1)"},
	"priority.3":   {"عادي (3)", "Normal (P3)"},
	"p1.short":     {"طارئ", "P1"},
	"p3.short":     {"عادي", "Normal"},

	"source":          {"قناة البلاغ", "Source"},
	"contractor":      {"المقاول", "Contractor"},
	"class1":          {"الفئة", "Category"},
	"class2":          {"النظام", "System"},
	"class3":          {"المكوّن", "Component"},
	"class4":          {"العطل", "Issue"},
	"any":             {"الكل", "All"},
	"pick.parent":     {"اختر المستوى السابق", "Pick the level above"},
	"from":            {"من تاريخ", "From"},
	"to":              {"إلى تاريخ", "To"},
	"filters.aria":    {"تصفية البلاغات", "Filter requests"},
	"chips.clear":     {"إزالة", "Remove"},
	"status.count":    {"بلاغ", "requests"},
	"status.unmapped": {"بلا موقع صالح على الخريطة", "without a valid map location"},
	"loading":         {"جارٍ التحديث…", "Updating…"},

	"kpi.requests":       {"البلاغات", "Requests"},
	"kpi.perday":         {"في اليوم", "per day"},
	"kpi.p1":             {"البلاغات الطارئة", "Emergency (P1)"},
	"kpi.p1.sub":         {"من البلاغات", "of requests"},
	"kpi.response":       {"زمن الاستجابة المعتاد", "Typical response time"},
	"kpi.resolution":     {"زمن المعالجة المعتاد", "Typical resolution time"},
	"kpi.half":           {"استغرق نصف البلاغات هذا الوقت أو أقل", "Half of requests took this long or less"},
	"kpi.within":         {"في حدود المستهدف", "within target"},
	"kpi.mean":           {"المتوسط", "Mean"},
	"kpi.median.hint":    {"الوسيط: نصف البلاغات أسرع منه، ولا تؤثر فيه بلاغات قليلة بقيت مفتوحة أيامًا، خلافًا للمتوسط.", "Median: half of requests were faster. Unlike the mean, a few requests left open for days do not distort it."},
	"seg.response":       {"الاستجابة", "Response"},
	"seg.resolution":     {"المعالجة", "Resolution"},
	"kpi.lifespan":       {"عمر البلاغ", "Lifespan"},
	"kpi.escalation":     {"نسبة التصعيد", "Escalation rate"},
	"kpi.satisfaction":   {"رضا المستفيدين", "Satisfaction (CSAT)"},
	"kpi.kidana":         {"كدانة", "Kidana"},
	"kpi.external":       {"جهات خارجية", "External"},
	"kpi.ces":            {"السهولة", "CES"},
	"kpi.speed":          {"السرعة", "Speed"},
	"kpi.benchmark":      {"معيار الموسم", "Season benchmark"},
	"kpi.benchmark.hint": {"لم تُرفع استبيانات بعد؛ والقيم من نتائج الموسم.", "No surveys uploaded yet; values are the season results."},
	"kpi.survey.n":       {"استبيان", "surveys"},
	"min":                {"د", "min"},
	"min.long":           {"دقيقة", "min"},
	"hr":                 {"س", "h"},
	"chart.metric":       {"المقياس", "Measure"},
	"day":                {"يوم", "days"},
	"kpi.survey.few":     {"من 30 تقييمًا مطلوبًا، وإلى أن تكتمل تُعرض نتيجة الموسم", "of 30 ratings needed — until then the season result is shown"},
	"none":               {"—", "—"},

	"timeline.title": {"مسار الموسم", "Season timeline"},
	"timeline.hint":  {"اسحب على الشريط لتحديد فترة، أو اختر مرحلة.", "Drag across the bars to pick dates, or choose a phase."},
	"timeline.clear": {"كل التواريخ", "All dates"},

	"map.title":           {"خريطة البلاغات", "Request map"},
	"map.layers":          {"طبقات الخريطة", "Map layers"},
	"map.heat":            {"خريطة الكثافة", "Heatmap"},
	"map.heat.weight":     {"وزن الكثافة", "Weight by"},
	"map.heat.count":      {"عدد البلاغات", "Request count"},
	"map.heat.p1":         {"البلاغات الطارئة", "Emergency (P1)"},
	"map.heat.delay":      {"تأخر المعالجة", "Resolution delay"},
	"map.pins":            {"نقاط البلاغات", "Request pins"},
	"map.pins.color":      {"لون النقاط", "Colour by"},
	"map.pins.priority":   {"الأولوية", "Priority"},
	"map.pins.category":   {"الفئة", "Category"},
	"map.blocks":          {"المربعات", "Camp blocks"},
	"map.places":          {"المخيمات والمرافق", "Camps and facilities"},
	"map.places.hint":     {"من OpenStreetMap · تظهر التفاصيل عند التكبير", "From OpenStreetMap · more detail as you zoom in"},
	"map.blocks.metric":   {"تلوين المربعات", "Shade blocks by"},
	"map.blocks.density":  {"عدد البلاغات", "Request count"},
	"map.blocks.response": {"الاستجابة قياسًا بالمستهدف", "Response vs target"},
	"map.legend":          {"مفتاح الخريطة", "Legend"},
	"map.unmapped":        {"لا تظهر على الخريطة", "not shown on the map"},
	"map.reset":           {"إعادة عرض الموقع", "Reset view"},

	"chart.pareto":         {"أكثر الأنظمة بلاغًا", "Top systems by requests"},
	"chart.pareto.sub":     {"في الأعمدة الذهبية 80% من البلاغات", "Gold bars make up 80% of requests"},
	"chart.contractor":     {"المقاولون: الاستجابة والمعالجة", "Contractors: response and resolution"},
	"chart.contractor.sub": {"أعلى 10 مقاولين · نسبة المنجَز في حدود المستهدف", "Top 10 contractors · share handled within target"},
	"chart.phases":         {"متوسط الزمن قياسًا بمعيار التقرير", "Average time against the report benchmark"},
	"chart.phases.sub":     {"الجاهزية والتشغيل · كدانة والجهات الخارجية · الخط الداكن = المعيار", "Readiness and Operation · Kidana and external parties · dark tick = benchmark"},
	"chart.table":          {"عرض في جدول", "View as table"},
	"chart.chart":          {"عرض في رسم", "View as chart"},

	"table.title":      {"البلاغات", "Requests"},
	"table.sr":         {"رقم البلاغ", "SR"},
	"table.opened":     {"تاريخ الفتح", "Opened"},
	"table.site":       {"المشعر", "Site"},
	"table.category":   {"الفئة / النظام", "Category / system"},
	"table.block":      {"المربع", "Block"},
	"table.contractor": {"المقاول", "Contractor"},
	"table.priority":   {"الأولوية", "Priority"},
	"table.response":   {"الاستجابة", "Response"},
	"table.resolution": {"المعالجة", "Resolution"},
	"table.escalated":  {"تصعيد", "Escalated"},
	"table.showing":    {"عرض", "Showing"},
	"table.of":         {"من", "of"},
	"table.prev":       {"السابق", "Previous"},
	"table.next":       {"التالي", "Next"},
	"table.page":       {"صفحة", "Page"},
	"empty.title":      {"لا بلاغات تطابق هذه التصفية", "No requests match these filters"},
	"empty.hint":       {"وسِّع نطاق التاريخ أو خفِّف التصفية.", "Widen the date range or remove a filter."},
	"empty.db.title":   {"لا بيانات بعد", "No data yet"},
	"empty.db.hint":    {"ارفع ملف البلاغات (.xlsx) ليبدأ العرض.", "Upload the service request workbook (.xlsx) to begin."},

	"drawer.close":          {"إغلاق", "Close"},
	"drawer.ticket":         {"بلاغ", "Request"},
	"drawer.lifecycle":      {"مسار البلاغ", "Lifecycle"},
	"drawer.opened":         {"فُتح البلاغ", "Opened"},
	"drawer.dispatched":     {"بدء المباشرة", "Work started"},
	"drawer.resolved":       {"اكتملت المعالجة", "Resolved"},
	"drawer.notdispatched":  {"لم يُسجَّل وقت المباشرة", "No start time recorded"},
	"drawer.response":       {"زمن الاستجابة", "Response time"},
	"drawer.resolution":     {"زمن المعالجة", "Resolution time"},
	"drawer.lifespan":       {"عمر البلاغ", "Lifespan"},
	"drawer.escalations":    {"التصعيد", "Escalations"},
	"drawer.esc.response":   {"تصعيد الاستجابة", "Response escalation"},
	"drawer.esc.resolution": {"تصعيد المعالجة", "Resolution escalation"},
	"drawer.esc.none":       {"بلا تصعيد", "Not escalated"},
	"drawer.esc.level":      {"المستوى", "Level"},
	"drawer.location":       {"الموقع", "Location"},
	"drawer.signpost":       {"الشاخص", "Signpost (شاخص)"},
	"drawer.workzone":       {"منطقة العمل", "Work zone"},
	"drawer.block":          {"المربع", "Camp block"},
	"drawer.zone":           {"المنطقة", "Zone"},
	"drawer.asset":          {"رقم الأصل", "Asset"},
	"drawer.coords":         {"الإحداثيات", "Coordinates"},
	"drawer.copy":           {"نسخ", "Copy"},
	"drawer.copied":         {"نُسخ", "Copied"},
	"drawer.nogeo":          {"إحداثيات هذا البلاغ خارج نطاق المشاعر، فلا يظهر على الخريطة.", "This request's coordinates fall outside the Mashaer, so it is not on the map."},
	"drawer.responsible":    {"جهة التنفيذ", "Responsible party"},
	"drawer.contract":       {"رقم العقد", "Contract"},
	"drawer.handling":       {"جهة المعالجة", "Handled by"},
	"drawer.external":       {"رقم البلاغ لدى الجهة", "External ticket"},
	"drawer.reporting":      {"البلاغ", "Report"},
	"drawer.source":         {"القناة", "Source"},
	"drawer.entity":         {"الجهة المبلِّغة", "Reporting entity"},
	"drawer.reporter":       {"المبلِّغ", "Reported by"},
	"drawer.details":        {"تفاصيل البلاغ", "Details"},
	"drawer.classification": {"التصنيف", "Classification"},
	"drawer.satisfaction":   {"رضا المستفيد", "Beneficiary feedback"},
	"drawer.score.own":      {"تقييم هذا البلاغ (من 5)", "This request's rating (out of 5)"},
	"drawer.score.bench":    {"ليس لهذا البلاغ استبيان؛ والمعروض معيار الموسم.", "No survey for this request; showing the season benchmark."},
	"drawer.showmap":        {"عرض على الخريطة", "Show on map"},
	"drawer.notfound":       {"لم يُعثر على البلاغ", "Request not found"},
	"drawer.notfound.hint":  {"لعله حُذف، أو أن الرقم خطأ.", "It may have been removed, or the number is wrong."},

	"block.title":       {"مربع", "Block"},
	"block.requests":    {"البلاغات", "Requests"},
	"block.p1":          {"الطارئة", "P1"},
	"block.byphase":     {"بحسب المرحلة", "By phase"},
	"block.issues":      {"أكثر الأنظمة بلاغًا", "Top systems"},
	"block.contractors": {"المقاولون", "Contractors"},
	"block.recent":      {"آخر البلاغات", "Latest requests"},
	"block.filter":      {"البيانات بحسب التصفية الحالية", "Within the current filters"},
	"block.empty":       {"لا بلاغات لهذا المربع في التصفية الحالية.", "No requests for this block within the current filters."},

	"up.title":         {"رفع بيانات", "Upload data"},
	"up.workbook":      {"ملف البلاغات (.xlsx)", "Service request workbook (.xlsx)"},
	"up.workbook.hint": {"يُحدَّث كل بلاغ برقمه، وتُضاف البلاغات الجديدة.", "Each request is updated by its number; new requests are added."},
	"up.survey":        {"استبيان الرضا (.csv أو .xlsx) — اختياري", "Satisfaction survey (.csv or .xlsx) — optional"},
	"up.survey.hint":   {"الأعمدة: sr_id أو requestor_phone، ثم csat وces وspeed من 1 إلى 5.", "Columns: sr_id or requestor_phone, then csat, ces and speed from 1 to 5."},
	"up.drop":          {"اسحب الملف هنا أو اختره", "Drop a file here or choose one"},
	"up.submit":        {"رفع الملفات", "Upload files"},
	"up.cancel":        {"إغلاق", "Close"},
	"up.working":       {"جارٍ الاستيراد…", "Importing…"},
	"up.done":          {"اكتمل الاستيراد", "Import finished"},
	"up.rows":          {"بلاغات حُدِّثت", "Requests updated"},
	"up.skipped":       {"صفوف تُركت", "Rows skipped"},
	"up.badgeo":        {"بلاغات إحداثياتها خارج المشاعر", "Requests with coordinates outside the Mashaer"},
	"up.matched":       {"تقييمات رُبطت ببلاغاتها", "Ratings matched to a request"},
	"up.bysr":          {"برقم البلاغ", "by SR number"},
	"up.byphone":       {"برقم الجوال", "by phone"},
	"up.unmatched":     {"تقييمات بلا بلاغ مطابق", "Ratings with no matching request"},
	"up.invalid":       {"تقييمات غير صالحة", "Invalid ratings"},
	"up.nofile":        {"اختر ملف البلاغات أو ملف الاستبيان أولاً.", "Choose a workbook or a survey file first."},
	"up.error":         {"لم يكتمل الاستيراد", "Import did not finish"},
}

// T looks up a UI string.
func T(lang, key string) string {
	v, ok := dict[key]
	if !ok {
		return key
	}
	if lang == "en" {
		return v[1]
	}
	return v[0]
}

// Dir returns the text direction for a language.
func Dir(lang string) string {
	if lang == "en" {
		return "ltr"
	}
	return "rtl"
}

// Pick returns the Arabic or English variant, falling back to the other.
func Pick(lang, ar, en string) string {
	if lang == "en" {
		if en != "" {
			return en
		}
		return ar
	}
	if ar != "" {
		return ar
	}
	return en
}

// Int formats an integer with thousands separators (Western digits, per kit).
func Int(n int) string {
	s := strconv.Itoa(n)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
}

// Dec formats a float with the given decimals.
func Dec(f float64, d int) string { return strconv.FormatFloat(f, 'f', d, 64) }

// Pct formats a percentage with one decimal.
func Pct(f float64) string { return Dec(f, 1) + "%" }

// Minutes formats an optional minutes value ("—" when nil).
func Minutes(v *float64) string {
	if v == nil {
		return "—"
	}
	if *v >= 100 {
		return Dec(*v, 0)
	}
	return Dec(*v, 1)
}

// Span splits a minute value into a readable number and unit: minutes up to
// two hours, hours up to two days, then days.
func Span(lang string, v *float64) (num, unit string) {
	if v == nil {
		return "—", ""
	}
	m := *v
	switch {
	case m < 120:
		return Minutes(v), T(lang, "min")
	case m < 48*60:
		return Dec(m/60, 1), T(lang, "hr")
	default:
		return Dec(m/1440, 1), T(lang, "day")
	}
}

// SpanNum and SpanUnit are the two halves of Span for templates.
func SpanNum(v *float64) string { n, _ := Span("en", v); return n }

func SpanUnit(lang string, v *float64) string { _, u := Span(lang, v); return u }

// Units come in two lengths (CLDR short / long):
//   short «4.7 د · 2.2 س · 3.1 يوم», "4.7 min · 2.2 h · 3.1 days" — tables, charts, map
//   long  «4.7 دقيقة · 2.2 ساعة», "4.7 minutes · 2.2 hours"     — KPI cards, drawer
//         figures, report headlines and prose.

// spanKey names the counted noun for Span's unit.
func spanKey(m float64) string {
	switch {
	case m < 120:
		return "n.minute"
	case m < 48*60:
		return "n.hour"
	}
	return "n.day"
}

// unitLong is the spelled-out unit after a formatted number. A decimal takes
// the CLDR "other" form («4.7 ساعة», "1.5 hours"); a whole number agrees with
// it as under a visible digit («103 دقائق», «111 دقيقةً», «2 ساعتان»→ UnitNoun).
func unitLong(lang, num, key string) string {
	if strings.Contains(num, ".") {
		f := nounForms(lang, key)
		if lang == "ar" && len(f) == 5 {
			return f[4]
		}
		return f[len(f)-1]
	}
	n, err := strconv.Atoi(strings.ReplaceAll(num, ",", ""))
	if err != nil {
		return ""
	}
	return UnitNoun(lang, n, key)
}

// SpanUnitLong is SpanUnit spelled out: «ساعة», "hours".
func SpanUnitLong(lang string, v *float64) string {
	if v == nil {
		return ""
	}
	return unitLong(lang, SpanNum(v), spanKey(*v))
}

// SpanTextLong is SpanText spelled out: «4.7 ساعة», "4.7 hours".
func SpanTextLong(lang string, v *float64) string {
	if v == nil {
		return "—"
	}
	return SpanNum(v) + " " + SpanUnitLong(lang, v)
}

// MinUnitLong is the spelled-out minute after DurationMin's number.
func MinUnitLong(lang, num string) string {
	if num == "—" {
		return ""
	}
	return unitLong(lang, num, "n.minute")
}

// FenceLabelLong is FenceLabel in words, for prose: «24 ساعة», «ساعتان», "3 days".
func FenceLabelLong(lang string, min float64) string {
	if math.IsInf(min, 0) || min <= 0 {
		return "—"
	}
	if min >= 2880 && math.Mod(min, 1440) == 0 {
		return CountText(lang, int(min/1440), "n.day")
	}
	if h := int(math.Round(min / 60)); h >= 1 {
		return CountText(lang, h, "n.hour")
	}
	return CountText(lang, int(math.Round(min)), "n.minute")
}

// SpanText is Span joined with a space ("13.4 h").
func SpanText(lang string, v *float64) string {
	n, u := Span(lang, v)
	if u == "" {
		return n
	}
	return n + " " + u
}

// Duration renders seconds as a compact human duration.
func Duration(lang string, secs *int64) string {
	if secs == nil {
		return "—"
	}
	s := *secs
	d, h, m, sec := s/86400, (s%86400)/3600, (s%3600)/60, s%60
	type part struct {
		n      int64
		ar, en string
	}
	parts := []part{{d, "ي", "d"}, {h, "س", "h"}, {m, "د", "m"}, {sec, "ث", "s"}}
	var out []string
	for _, p := range parts {
		if p.n == 0 {
			continue
		}
		// CLDR narrow: English joins the letter ("2h 15m"), Arabic spaces it ("2 س 15 د").
		f := "%d %s"
		u := p.ar
		if lang == "en" {
			f, u = "%d%s", p.en
		}
		out = append(out, fmt.Sprintf(f, p.n, u))
		if len(out) == 2 {
			break
		}
	}
	if len(out) == 0 {
		if lang == "en" {
			return "0s"
		}
		return "0 ث"
	}
	return strings.Join(out, " ")
}

// DurationMin renders seconds as decimal minutes ("3.4").
func DurationMin(secs *int64) string {
	if secs == nil {
		return "—"
	}
	m := float64(*secs) / 60
	if m >= 100 {
		return Dec(m, 0)
	}
	return Dec(m, 1)
}

// Date formats a stored timestamp as dd/mm/yyyy (kit rule).
func Date(ts string) string {
	t, err := time.Parse(models.TimeLayout, ts)
	if err != nil {
		return ts
	}
	return t.Format("02/01/2006")
}

// DateTime formats a stored timestamp as dd/mm/yyyy HH:MM.
func DateTime(ts string) string {
	t, err := time.Parse(models.TimeLayout, ts)
	if err != nil {
		return ts
	}
	return t.Format("02/01/2006 15:04")
}

// Clock formats HH:MM.
func Clock(ts string) string {
	t, err := time.Parse(models.TimeLayout, ts)
	if err != nil {
		return ""
	}
	return t.Format("15:04")
}

// ISO converts a stored timestamp into an ISO-8601 local string for <time>.
func ISO(ts string) string { return strings.Replace(ts, " ", "T", 1) }

// EscalationLevel maps the Arabic escalation text to 1–4 (0 = none).
func EscalationLevel(s string) int { return models.EscalationLevel(s) }

// SiteLabel localizes a site code.
func SiteLabel(lang, site string) string {
	if site == "" {
		return T(lang, "site.all")
	}
	return T(lang, "site."+site)
}

// PeriodLabel localizes a phase.
func PeriodLabel(lang, p string) string {
	if p == "" {
		return T(lang, "period.all")
	}
	return T(lang, "period."+p)
}

// TreatLabel localizes a treat value.
func TreatLabel(lang, t string) string {
	if t == "" {
		return "—"
	}
	return T(lang, "treat."+t)
}

// Clamp bounds a percentage for CSS widths.
func Clamp(v float64) float64 { return math.Max(0, math.Min(100, v)) }

// WidthPct returns a CSS width style for a bar track fill.
func WidthPct(n, max int) string {
	if max <= 0 {
		return "width:0%"
	}
	return fmt.Sprintf("width:%.1f%%", Clamp(100*float64(n)/float64(max)))
}

func itoa(n int) string      { return strconv.Itoa(n) }
func i64(n int64) string     { return strconv.FormatInt(n, 10) }
func coord(f float64) string { return strconv.FormatFloat(f, 'f', 6, 64) }

// FenceLabel renders a threshold in minutes compactly: "37 س" / "37 h",
// whole days as "3 أيام" / "3 days" (Arabic counted: يومان، 3 أيام، 11 يومًا).
func FenceLabel(lang string, min float64) string {
	if math.IsInf(min, 0) || min <= 0 {
		return "—"
	}
	if min >= 2880 && math.Mod(min, 1440) == 0 {
		d := int(min / 1440)
		return CountText(lang, d, "n.day")
	}
	h := math.Round(min / 60)
	if h < 1 {
		return Dec(min, 0) + " " + Pick(lang, "د", "min")
	}
	return Dec(h, 0) + " " + Pick(lang, "س", "h")
}

// FencePair: "37 س / 49 س" (response / resolution), or one value if equal.
func FencePair(lang string, f models.Fences) string {
	if f.RespMin == f.ResMin {
		return FenceLabel(lang, f.RespMin)
	}
	return FenceLabel(lang, f.RespMin) + " / " + FenceLabel(lang, f.ResMin)
}

// FencePresetLabel: "أكثر من 24 س".
func FencePresetLabel(lang, key string) string {
	return T(lang, "fence.over") + " " + FenceLabel(lang, models.FencePresets[key])
}

// SecText renders a duration in seconds with its unit ("13.8 د", "6.3 س",
// "2.1 يوم"), so table columns never show a bare "919".
func SecText(lang string, secs *int64) string {
	if secs == nil {
		return "—"
	}
	m := float64(*secs) / 60
	return SpanText(lang, &m)
}
