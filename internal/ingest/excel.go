// Package ingest parses the Kidana service-request workbook and per-ticket
// satisfaction surveys into SQLite.
package ingest

import (
	"context"
	"database/sql"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"math"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/xuri/excelize/v2"

	"github.com/HZamzami/mashaer-analytics/internal/db/gen"
	"github.com/HZamzami/mashaer-analytics/internal/models"
)

// SRSheet is the fact sheet name in the workbook.
const SRSheet = "List of Service Requests"

var spaceRun = regexp.MustCompile(`\s+`)

// Normalize replaces non-breaking / exotic spaces, strips bidi marks,
// collapses whitespace runs and trims.
func Normalize(s string) string {
	if s == "" {
		return ""
	}
	s = strings.Map(func(r rune) rune {
		switch r {
		case '\u00a0', '\u202f', '\u2007', '\u2009', '\u200a', '\u3000', '\t', '\r', '\n':
			return ' '
		case '\u200e', '\u200f', '\u200b', '\ufeff', '\u202a', '\u202b', '\u202c':
			return -1
		}
		return r
	}, s)
	return strings.TrimSpace(spaceRun.ReplaceAllString(s, " "))
}

// HeaderKey normalizes a header for lookup (case-insensitive).
func HeaderKey(s string) string { return strings.ToLower(Normalize(s)) }

var durationPart = regexp.MustCompile(`(?i)(\d+)\s*(days?|hours?|hrs?|minutes?|mins?|seconds?|secs?)\b`)

// ParseDuration parses strings like "0 Days 0 Hours 0 Minutes 18 Seconds" or
// "26 days 5 hours 15 minutes" into total seconds. Empty, "NaN", "N/A" and
// strings with no recognizable component are invalid (NULL).
func ParseDuration(s string) sql.NullInt64 {
	s = Normalize(s)
	if s == "" {
		return sql.NullInt64{}
	}
	matches := durationPart.FindAllStringSubmatch(s, -1)
	if len(matches) == 0 {
		return sql.NullInt64{}
	}
	var total int64
	for _, m := range matches {
		n, err := strconv.ParseInt(m[1], 10, 64)
		if err != nil {
			return sql.NullInt64{}
		}
		switch u := strings.ToLower(m[2]); {
		case strings.HasPrefix(u, "day"):
			total += n * 86400
		case strings.HasPrefix(u, "h"):
			total += n * 3600
		case strings.HasPrefix(u, "min"):
			total += n * 60
		default:
			total += n
		}
	}
	return sql.NullInt64{Int64: total, Valid: true}
}

var excelEpoch = time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)

// ExcelSerialToTime converts an Excel 1900-system serial date to wall-clock
// time (the workbook stores Asia/Riyadh local times; we keep them as-is),
// rounded to the nearest second.
func ExcelSerialToTime(serial float64) time.Time {
	secs := math.Round(serial * 86400)
	return excelEpoch.Add(time.Duration(secs) * time.Second)
}

var timeLayouts = []string{
	models.TimeLayout,
	"2006-01-02T15:04:05",
	"2006-01-02 15:04",
	"2006-01-02",
	"1/2/2006 15:04:05",
	"1/2/2006 15:04",
	"1/2/2006 3:04:05 PM",
	"1/2/2006 3:04 PM",
	"1/2/2006",
	"02/01/2006 15:04",
	"02/01/2006",
}

// ParseTime parses a raw cell (Excel serial or one of several textual
// layouts). ok is false for empty or unparseable values.
func ParseTime(raw string) (time.Time, bool) {
	raw = Normalize(toWesternDigits(raw))
	if raw == "" || strings.EqualFold(raw, "nan") || strings.EqualFold(raw, "nat") {
		return time.Time{}, false
	}
	if f, err := strconv.ParseFloat(raw, 64); err == nil {
		if f < 1 || f > 2958465 { // outside Excel's valid date range
			return time.Time{}, false
		}
		return ExcelSerialToTime(f), true
	}
	for _, l := range timeLayouts {
		if t, err := time.Parse(l, raw); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// PeriodFor tags an opened_at timestamp with its operational phase.
func PeriodFor(t time.Time) string {
	d := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	switch {
	case d.Before(models.ReadinessStart):
		return models.PeriodPreparation
	case d.Before(models.OperationStart):
		return models.PeriodReadiness
	default:
		return models.PeriodOperation
	}
}

func toWesternDigits(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= '٠' && r <= '٩':
			return '0' + (r - '٠')
		case r >= '۰' && r <= '۹':
			return '0' + (r - '۰')
		}
		return r
	}, s)
}

// NormalizePhone reduces a phone number to a canonical local Saudi form
// ("05xxxxxxxx") so survey rows can join on requestor_phone.
func NormalizePhone(s string) string {
	s = toWesternDigits(s)
	var b strings.Builder
	for _, r := range s {
		if unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	d := b.String()
	d = strings.TrimPrefix(d, "00")
	if strings.HasPrefix(d, "966") && len(d) >= 12 {
		d = "0" + d[3:]
	}
	if len(d) == 9 && d[0] == '5' {
		d = "0" + d
	}
	return d
}

// ValidMashaerCoord reports whether a point falls inside the Mashaer
// envelope (Mina, Muzdalifah, Arafat with a margin).
func ValidMashaerCoord(lat, lon float64) bool {
	return lat >= 21.30 && lat <= 21.47 && lon >= 39.84 && lon <= 40.03
}

// headerFields maps normalized Excel headers to internal field keys.
var headerFields = map[string]string{
	"service request":       "sr_id",
	"site":                  "site",
	"source":                "source",
	"status":                "status",
	"status date":           "status_date",
	"status description":    "status_desc",
	"class1":                "class1_ar",
	"class1 english":        "class1_en",
	"class2":                "class2_ar",
	"class2 english":        "class2_en",
	"class3":                "class3_ar",
	"class3 english":        "class3_en",
	"class4":                "class4_ar",
	"class4 english":        "class4_en",
	"work zone":             "work_zone",
	"location":              "location_code",
	"المربع":                "block_name",
	"المنطقة":               "zone_name",
	"asset":                 "asset_id",
	"requestor no.":         "requestor_phone",
	"contract":              "contract_code",
	"contractor":            "contractor",
	"reported name":         "reported_name",
	"reported by":           "reported_by",
	"زمن الاستجابه":         "response",
	"زمن الاستجابة":         "response",
	"response esclation":    "response_escalation",
	"response escalation":   "response_escalation",
	"resolution time":       "resolution",
	"resolution escalation": "resolution_escalation",
	"الجهة":                 "reporting_entity",
	"details":               "details_ar",
	"latitude(y)":           "lat",
	"longitude(x)":          "lon",
	"internal priority":     "priority",
	"ticket in other party": "external_ticket_id",
	"تاريخ فتح البلاغ":      "opened_at",
	"تاريخ المباشره":        "dispatched_at",
	"تاريخ المباشرة":        "dispatched_at",
	"تاريخ المعالجة":        "resolved_at",
	"تاريخ المعالجه":        "resolved_at",
	"جهة المعالجة":          "handling_party_ar",
	"treat":                 "treat",
}

var requiredFields = []string{"sr_id", "lat", "lon", "opened_at"}

// Report summarizes a workbook import.
type Report struct {
	Source      string
	Rows        int
	Upserted    int
	Skipped     int
	BadCoords   int
	Periods     map[string]int
	Sites       map[string]int
	SkipReasons []string
	Benchmarks  int
	Duration    time.Duration
}

func (r *Report) skip(reason string) {
	r.Skipped++
	if len(r.SkipReasons) < 20 {
		r.SkipReasons = append(r.SkipReasons, reason)
	}
}

func nullTime(raw string) (sql.NullString, time.Time, bool) {
	t, ok := ParseTime(raw)
	if !ok {
		return sql.NullString{}, time.Time{}, false
	}
	return sql.NullString{String: t.Format(models.TimeLayout), Valid: true}, t, true
}

func parseCoord(s string) (float64, bool) {
	f, err := strconv.ParseFloat(Normalize(toWesternDigits(s)), 64)
	if err != nil || math.IsNaN(f) {
		return 0, false
	}
	return f, true
}

// parseSRID accepts "64529", "64529.0" and Arabic-Indic digits.
func parseSRID(s string) (int64, bool) {
	s = Normalize(toWesternDigits(s))
	if s == "" {
		return 0, false
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		return n, n > 0
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil && f == math.Trunc(f) && f > 0 {
		return int64(f), true
	}
	return 0, false
}

// findSRSheet returns the fact sheet name (exact or normalized match, else
// the first sheet whose header row contains the key columns).
func findSRSheet(f *excelize.File) (string, error) {
	for _, name := range f.GetSheetList() {
		if HeaderKey(name) == HeaderKey(SRSheet) {
			return name, nil
		}
	}
	for _, name := range f.GetSheetList() {
		rows, err := f.Rows(name)
		if err != nil {
			continue
		}
		if rows.Next() {
			cols, _ := rows.Columns()
			seen := map[string]bool{}
			for _, c := range cols {
				seen[headerFields[HeaderKey(c)]] = true
			}
			if seen["sr_id"] && seen["lat"] && seen["opened_at"] {
				_ = rows.Close()
				return name, nil
			}
		}
		_ = rows.Close()
	}
	return "", fmt.Errorf("no sheet named %q and no sheet with Service Request / Latitude(Y) / تاريخ فتح البلاغ columns", SRSheet)
}

// ImportWorkbook parses the service-request workbook and upserts every row
// in one transaction. Benchmarks are refreshed from Sheet12 / Sheet4 /
// "ovar all KPI" when present.
func ImportWorkbook(ctx context.Context, db *sql.DB, r io.Reader, source string) (Report, error) {
	start := time.Now()
	rep := Report{Source: source, Periods: map[string]int{}, Sites: map[string]int{}}

	f, err := excelize.OpenReader(r)
	if err != nil {
		return rep, fmt.Errorf("the file is not a readable .xlsx workbook: %w", err)
	}
	defer func() { _ = f.Close() }()

	sheet, err := findSRSheet(f)
	if err != nil {
		return rep, err
	}
	rows, err := f.Rows(sheet)
	if err != nil {
		return rep, err
	}
	defer func() { _ = rows.Close() }()

	if !rows.Next() {
		return rep, errors.New("the service request sheet is empty")
	}
	header, err := rows.Columns(excelize.Options{RawCellValue: true})
	if err != nil {
		return rep, err
	}
	colIdx := map[string]int{}
	for i, h := range header {
		if key, ok := headerFields[HeaderKey(h)]; ok {
			if _, dup := colIdx[key]; !dup {
				colIdx[key] = i
			}
		}
	}
	var missing []string
	for _, k := range requiredFields {
		if _, ok := colIdx[k]; !ok {
			missing = append(missing, k)
		}
	}
	if len(missing) > 0 {
		return rep, fmt.Errorf("the service request sheet is missing required columns: %s", strings.Join(missing, ", "))
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return rep, err
	}
	defer tx.Rollback() //nolint:errcheck
	q := gen.New(tx)

	line := 1
	for rows.Next() {
		line++
		cells, err := rows.Columns(excelize.Options{RawCellValue: true})
		if err != nil {
			return rep, fmt.Errorf("row %d: %w", line, err)
		}
		get := func(key string) string {
			i, ok := colIdx[key]
			if !ok || i >= len(cells) {
				return ""
			}
			return Normalize(cells[i])
		}
		if strings.Join(cells, "") == "" {
			continue
		}
		rep.Rows++

		srid, ok := parseSRID(get("sr_id"))
		if !ok {
			rep.skip(fmt.Sprintf("row %d: Service Request %q is not a number", line, get("sr_id")))
			continue
		}
		opened, openedT, ok := nullTime(get("opened_at"))
		if !ok {
			rep.skip(fmt.Sprintf("row %d (SR %d): تاريخ فتح البلاغ %q is not a date", line, srid, get("opened_at")))
			continue
		}
		dispatched, _, _ := nullTime(get("dispatched_at"))
		resolved, resolvedT, hasResolved := nullTime(get("resolved_at"))
		statusDate, _, _ := nullTime(get("status_date"))

		var lifespan sql.NullInt64
		if hasResolved && !resolvedT.Before(openedT) {
			lifespan = sql.NullInt64{Int64: int64(resolvedT.Sub(openedT).Seconds()), Valid: true}
		}

		lat, okLat := parseCoord(get("lat"))
		lon, okLon := parseCoord(get("lon"))
		geoValid := okLat && okLon && ValidMashaerCoord(lat, lon)
		if !geoValid {
			rep.BadCoords++
		}
		// lat/lon/geo_valid start as reported; RefreshLocations (below, same
		// transaction) derives the map position from rep_lat/rep_lon.
		repLat := sql.NullFloat64{Float64: lat, Valid: okLat}
		repLon := sql.NullFloat64{Float64: lon, Valid: okLon}

		priority := 3
		if p, err := strconv.ParseFloat(get("priority"), 64); err == nil && p >= 1 && p <= 5 {
			priority = int(p)
		}

		period := PeriodFor(openedT)
		site := strings.ToUpper(get("site"))

		err = q.UpsertTicket(ctx, gen.UpsertTicketParams{
			SrID: srid, Site: site, Source: get("source"), Status: get("status"),
			StatusDesc: get("status_desc"), StatusDate: strPtr(statusDate),
			Class1Ar: get("class1_ar"), Class1En: get("class1_en"), Class2Ar: get("class2_ar"), Class2En: get("class2_en"),
			Class3Ar: get("class3_ar"), Class3En: get("class3_en"), Class4Ar: get("class4_ar"), Class4En: get("class4_en"),
			WorkZone: get("work_zone"), LocationCode: get("location_code"), BlockName: get("block_name"),
			ZoneName: get("zone_name"), AssetID: get("asset_id"), RequestorPhone: NormalizePhone(get("requestor_phone")),
			ContractCode: get("contract_code"), Contractor: get("contractor"),
			ReportedName: get("reported_name"), ReportedBy: get("reported_by"),
			ResponseSeconds: intPtr(ParseDuration(get("response"))), ResponseEscalation: get("response_escalation"),
			ResolutionSeconds: intPtr(ParseDuration(get("resolution"))), ResolutionEscalation: get("resolution_escalation"),
			ReportingEntity: get("reporting_entity"), DetailsAr: get("details_ar"),
			Lat: lat, Lon: lon, GeoValid: boolInt(geoValid), Priority: int64(priority),
			ExternalTicketID: get("external_ticket_id"), HandlingPartyAr: get("handling_party_ar"), Treat: get("treat"),
			OpenedAt: opened.String, DispatchedAt: strPtr(dispatched), ResolvedAt: strPtr(resolved),
			LifespanSeconds: intPtr(lifespan), Period: period, RepLat: floatPtr(repLat), RepLon: floatPtr(repLon),
		})
		if err != nil {
			return rep, fmt.Errorf("row %d (SR %d): %w", line, srid, err)
		}
		rep.Upserted++
		rep.Periods[period]++
		rep.Sites[site]++
	}
	if err := rows.Error(); err != nil {
		return rep, err
	}

	bm := parseBenchmarks(f)
	for k, v := range bm {
		if err := q.UpsertBenchmark(ctx, gen.UpsertBenchmarkParams{Key: k.Key, Period: k.Period, Party: k.Party, Value: v}); err != nil {
			return rep, err
		}
	}
	rep.Benchmarks = len(bm)

	for k, v := range map[string]string{
		"last_import_at":     time.Now().UTC().Format(models.TimeLayout),
		"last_import_source": source,
		"last_import_rows":   strconv.Itoa(rep.Upserted),
	} {
		if err := q.UpsertMeta(ctx, gen.UpsertMetaParams{Key: k, Value: v}); err != nil {
			return rep, err
		}
	}
	if err := RefreshLocations(ctx, tx); err != nil {
		return rep, fmt.Errorf("locations: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return rep, err
	}
	if err := RefreshSearch(ctx, db); err != nil {
		return rep, fmt.Errorf("search index: %w", err)
	}
	rep.Duration = time.Since(start)
	return rep, nil
}

// BenchKey identifies a benchmark value.
type BenchKey struct{ Key, Period, Party string }

// DefaultBenchmarks are the verified workbook figures, used when a sheet is
// missing (e.g. an uploaded raw export without the analysis sheets).
var DefaultBenchmarks = map[BenchKey]float64{
	{"csat", "", ""}:       0.943,
	{"ces", "", ""}:        0.944,
	{"speed", "", ""}:      0.930,
	{"resolution", "", ""}: 0.909,
	{"avg_response_min", models.PeriodReadiness, "Kidana"}:     8.64,
	{"avg_response_min", models.PeriodOperation, "Kidana"}:     3.62,
	{"avg_resolution_min", models.PeriodReadiness, "Kidana"}:   91.41,
	{"avg_resolution_min", models.PeriodOperation, "Kidana"}:   42.48,
	{"avg_response_min", models.PeriodReadiness, "External"}:   87.58,
	{"avg_response_min", models.PeriodOperation, "External"}:   36.49,
	{"avg_resolution_min", models.PeriodReadiness, "External"}: 1200,
	{"avg_resolution_min", models.PeriodOperation, "External"}: 97.68,
	{"avg_response_min", models.PeriodReadiness, "Charity"}:    342.89,
	{"avg_response_min", models.PeriodOperation, "Charity"}:    51.18,
	{"avg_resolution_min", models.PeriodReadiness, "Charity"}:  529.58,
	{"avg_resolution_min", models.PeriodOperation, "Charity"}:  166.19,
	{"avg_response_min", "All", "Kidana"}:                      6.75,
	{"avg_resolution_min", "All", "Kidana"}:                    72.97,
	{"avg_response_min", "All", "External"}:                    69.78,
	{"avg_resolution_min", "All", "External"}:                  796.55,
	{"avg_response_min", "All", "Charity"}:                     245.66,
	{"avg_resolution_min", "All", "Charity"}:                   409.04,
	{"sr_count", models.PeriodReadiness, ""}:                   3614,
	{"sr_count", models.PeriodOperation, ""}:                   2078,
	{"duration_days", models.PeriodReadiness, ""}:              21,
	{"duration_days", models.PeriodOperation, ""}:              7,
}

func sheetByKey(f *excelize.File, want string) string {
	for _, n := range f.GetSheetList() {
		if HeaderKey(n) == HeaderKey(want) {
			return n
		}
	}
	return ""
}

func num(s string) (float64, bool) {
	v, err := strconv.ParseFloat(Normalize(toWesternDigits(strings.TrimSuffix(Normalize(s), "%"))), 64)
	return v, err == nil
}

// parseBenchmarks reads Sheet12, Sheet4 and "ovar all KPI", starting from
// DefaultBenchmarks and overwriting with whatever the workbook provides.
func parseBenchmarks(f *excelize.File) map[BenchKey]float64 {
	out := map[BenchKey]float64{}
	for k, v := range DefaultBenchmarks {
		out[k] = v
	}
	opts := excelize.Options{RawCellValue: true}

	if s := sheetByKey(f, "Sheet12"); s != "" {
		rows, _ := f.GetRows(s, opts)
		for _, r := range rows {
			if len(r) < 2 {
				continue
			}
			key := strings.ToLower(Normalize(r[0]))
			if v, ok := num(r[1]); ok {
				switch key {
				case "csat", "ces", "speed", "resolution":
					if v > 1 { // tolerate 94.3 style
						v /= 100
					}
					out[BenchKey{key, "", ""}] = v
				}
			}
		}
	}

	// "ovar all KPI": English rows "Average Response Time – Kidana", columns C=Operation, D=Readiness.
	if s := sheetByKey(f, "ovar all KPI"); s != "" {
		rows, _ := f.GetRows(s, opts)
		for _, r := range rows {
			if len(r) < 4 {
				continue
			}
			label := strings.ToLower(Normalize(r[1]))
			// Arabic block (rows 4–9) also carries column E = whole Readiness+Operation span.
			if strings.HasPrefix(label, "متوسط") && len(r) > 4 {
				var key, party string
				switch {
				case strings.Contains(label, "الاستجابة"):
					key = "avg_response_min"
				case strings.Contains(label, "المعالجة"):
					key = "avg_resolution_min"
				}
				switch {
				case strings.Contains(label, "كدانة"):
					party = "Kidana"
				case strings.Contains(label, "خارجية"):
					party = "External"
				case strings.Contains(label, "خيرية"):
					party = "Charity"
				}
				if v, ok := num(r[4]); ok && key != "" && party != "" {
					out[BenchKey{key, "All", party}] = v
				}
				continue
			}
			var key, party string
			switch {
			case strings.Contains(label, "average response time"):
				key = "avg_response_min"
			case strings.Contains(label, "average processing time"), strings.Contains(label, "average resolution time"):
				key = "avg_resolution_min"
			default:
				continue
			}
			switch {
			case strings.Contains(label, "kidana"):
				party = "Kidana"
			case strings.Contains(label, "external"):
				party = "External"
			case strings.Contains(label, "charit"):
				party = "Charity"
			default:
				continue
			}
			if v, ok := num(r[2]); ok {
				out[BenchKey{key, models.PeriodOperation, party}] = v
			}
			if v, ok := num(r[3]); ok {
				out[BenchKey{key, models.PeriodReadiness, party}] = v
			}
		}
	}

	// Sheet4: Indicator | Readiness | Season — only counts and durations
	// (its response/resolve figures are rounded; "ovar all KPI" is precise).
	if s := sheetByKey(f, "Sheet4"); s != "" {
		rows, _ := f.GetRows(s, opts)
		for _, r := range rows {
			if len(r) < 3 {
				continue
			}
			label := strings.ToLower(Normalize(r[0]))
			var key string
			switch {
			case label == "service requests":
				key = "sr_count"
			case strings.HasPrefix(label, "duration"):
				key = "duration_days"
			default:
				continue
			}
			if v, ok := num(r[1]); ok {
				out[BenchKey{key, models.PeriodReadiness, ""}] = v
			}
			if v, ok := num(r[2]); ok {
				out[BenchKey{key, models.PeriodOperation, ""}] = v
			}
		}
	}
	return out
}

// ---------------------------------------------------------------- surveys

// SurveyReport summarizes a survey import.
type SurveyReport struct {
	Source         string
	Rows           int
	MatchedBySRID  int
	MatchedByPhone int
	Unmatched      int
	Invalid        int
	Problems       []string
}

// Matched is the total matched count.
func (s SurveyReport) Matched() int { return s.MatchedBySRID + s.MatchedByPhone }

var surveyAliases = map[string]string{
	"sr_id": "sr_id", "sr id": "sr_id", "service request": "sr_id", "sr": "sr_id", "ticket": "sr_id", "رقم البلاغ": "sr_id",
	"requestor_phone": "phone", "requestor phone": "phone", "requestor no.": "phone", "phone": "phone", "mobile": "phone", "رقم الجوال": "phone", "الجوال": "phone",
	"csat": "csat", "csat_score": "csat", "satisfaction": "csat", "الرضا": "csat",
	"ces": "ces", "ces_score": "ces", "effort": "ces", "سهولة": "ces",
	"speed": "speed", "speed_score": "speed", "response speed": "speed", "السرعة": "speed",
	"date": "date", "survey_at": "date", "survey date": "date", "submitted_at": "date", "التاريخ": "date",
}

func readSurveyRows(r io.Reader, filename string) ([][]string, error) {
	switch strings.ToLower(filepath.Ext(filename)) {
	case ".csv", ".txt":
		cr := csv.NewReader(r)
		cr.FieldsPerRecord = -1
		cr.LazyQuotes = true
		rows, err := cr.ReadAll()
		if err != nil {
			return nil, fmt.Errorf("the CSV could not be read: %w", err)
		}
		if len(rows) > 0 && len(rows[0]) > 0 {
			rows[0][0] = strings.TrimPrefix(rows[0][0], "\ufeff")
		}
		return rows, nil
	case ".xlsx", ".xlsm":
		f, err := excelize.OpenReader(r)
		if err != nil {
			return nil, fmt.Errorf("the survey file is not a readable .xlsx workbook: %w", err)
		}
		defer func() { _ = f.Close() }()
		sheets := f.GetSheetList()
		if len(sheets) == 0 {
			return nil, errors.New("the survey workbook has no sheets")
		}
		return f.GetRows(sheets[0], excelize.Options{RawCellValue: true})
	default:
		return nil, fmt.Errorf("survey files must be .csv or .xlsx (got %q)", filepath.Ext(filename))
	}
}

func parseScore(s string) (sql.NullInt64, bool) {
	s = Normalize(toWesternDigits(s))
	if s == "" {
		return sql.NullInt64{}, true
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || f < 1 || f > 5 {
		return sql.NullInt64{}, false
	}
	return sql.NullInt64{Int64: int64(math.Round(f)), Valid: true}, true
}

// ImportSurvey loads per-ticket CSAT / CES / Speed ratings (1–5) and
// attaches them to tickets, matching on sr_id first, then on the
// requestor's phone (most recent ticket opened on or before the survey date).
func ImportSurvey(ctx context.Context, db *sql.DB, r io.Reader, filename string) (SurveyReport, error) {
	rep := SurveyReport{Source: filename}
	rows, err := readSurveyRows(r, filename)
	if err != nil {
		return rep, err
	}
	if len(rows) < 2 {
		return rep, errors.New("the survey file has no data rows under its header")
	}
	idx := map[string]int{}
	for i, h := range rows[0] {
		if k, ok := surveyAliases[HeaderKey(h)]; ok {
			if _, dup := idx[k]; !dup {
				idx[k] = i
			}
		}
	}
	_, hasSR := idx["sr_id"]
	_, hasPhone := idx["phone"]
	if !hasSR && !hasPhone {
		return rep, errors.New("the survey file needs an «sr_id» or «requestor_phone» column to match tickets")
	}
	_, c1 := idx["csat"]
	_, c2 := idx["ces"]
	_, c3 := idx["speed"]
	if !c1 && !c2 && !c3 {
		return rep, errors.New("the survey file needs at least one score column: «csat», «ces» or «speed»")
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return rep, err
	}
	defer tx.Rollback() //nolint:errcheck
	q := gen.New(tx)

	for li, row := range rows[1:] {
		line := li + 2
		get := func(k string) string {
			i, ok := idx[k]
			if !ok || i >= len(row) {
				return ""
			}
			return Normalize(row[i])
		}
		if strings.TrimSpace(strings.Join(row, "")) == "" {
			continue
		}
		rep.Rows++
		csat, ok1 := parseScore(get("csat"))
		ces, ok2 := parseScore(get("ces"))
		speed, ok3 := parseScore(get("speed"))
		if !ok1 || !ok2 || !ok3 || (!csat.Valid && !ces.Valid && !speed.Valid) {
			rep.Invalid++
			if len(rep.Problems) < 10 {
				rep.Problems = append(rep.Problems, fmt.Sprintf("row %d: scores must be whole numbers from 1 to 5", line))
			}
			continue
		}
		var surveyAt sql.NullString
		if t, ok := ParseTime(get("date")); ok {
			surveyAt = sql.NullString{String: t.Format(models.TimeLayout), Valid: true}
		}
		srid, hasID := parseSRID(get("sr_id"))
		phone := NormalizePhone(get("phone"))

		var matched sql.NullInt64
		method := ""
		if hasID {
			if id, err := q.TicketExists(ctx, srid); err == nil {
				matched, method = sql.NullInt64{Int64: id, Valid: true}, "sr_id"
			}
		}
		if !matched.Valid && phone != "" {
			var id int64
			var err error
			if surveyAt.Valid {
				id, err = q.LatestTicketByPhoneBefore(ctx, gen.LatestTicketByPhoneBeforeParams{RequestorPhone: phone, OpenedAt: surveyAt.String})
			} else {
				id, err = q.LatestTicketByPhone(ctx, phone)
			}
			if err == nil {
				matched, method = sql.NullInt64{Int64: id, Valid: true}, "phone"
			}
		}

		var srArg sql.NullInt64
		if hasID {
			srArg = sql.NullInt64{Int64: srid, Valid: true}
		}
		if err := q.InsertSurveyResponse(ctx, gen.InsertSurveyResponseParams{
			SrID: intPtr(srArg), RequestorPhone: phone, CsatScore: intPtr(csat), CesScore: intPtr(ces),
			SpeedScore: intPtr(speed), SurveyAt: strPtr(surveyAt), MatchedSrID: intPtr(matched),
			MatchMethod: method, SourceFile: filename,
		}); err != nil {
			return rep, err
		}
		if !matched.Valid {
			rep.Unmatched++
			continue
		}
		if err := q.ApplySurvey(ctx, gen.ApplySurveyParams{
			Csat: intPtr(csat), Ces: intPtr(ces), Speed: intPtr(speed), SurveyAt: strPtr(surveyAt), SrID: matched.Int64,
		}); err != nil {
			return rep, err
		}
		if method == "sr_id" {
			rep.MatchedBySRID++
		} else {
			rep.MatchedByPhone++
		}
	}
	return rep, tx.Commit()
}

// sql.Null* → the pointer types sqlc uses for nullable columns.
func strPtr(n sql.NullString) *string {
	if !n.Valid {
		return nil
	}
	return &n.String
}

func intPtr(n sql.NullInt64) *int64 {
	if !n.Valid {
		return nil
	}
	return &n.Int64
}

func floatPtr(n sql.NullFloat64) *float64 {
	if !n.Valid {
		return nil
	}
	return &n.Float64
}

func boolInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}
