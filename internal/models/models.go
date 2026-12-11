// Package models holds the domain types shared by the DB layer, the HTTP
// handlers and the templates, plus the dashboard filter criteria.
package models

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Operational phases (Defention sheet, Hajj 1447H).
const (
	PeriodPreparation = "Preparation"
	PeriodReadiness   = "Readiness"
	PeriodOperation   = "Operation"
)

// Periods lists the phases in chronological order.
var Periods = []string{PeriodPreparation, PeriodReadiness, PeriodOperation}

// Phase boundaries (inclusive start dates, Asia/Riyadh wall time).
var (
	ReadinessStart = time.Date(2026, 5, 2, 0, 0, 0, 0, time.UTC)  // 15 Dhul-Qi'dah 1447
	OperationStart = time.Date(2026, 5, 23, 0, 0, 0, 0, time.UTC) // 7 Dhul-Hijjah 1447
	ArafahDay      = time.Date(2026, 5, 25, 0, 0, 0, 0, time.UTC) // 9 Dhul-Hijjah 1447
	OperationEnd   = time.Date(2026, 5, 30, 0, 0, 0, 0, time.UTC) // 13 Dhul-Hijjah 1447 (last day)
)

// Sites in display order, with map framing from the domain spec.
var Sites = []string{"MINA", "MUZDALFA", "ARAFAT"}

// SiteView is a MapLibre camera preset.
type SiteView struct {
	Lon, Lat, Zoom float64
}

// SiteViews maps a site code ("" = all Mashaer) to its camera.
var SiteViews = map[string]SiteView{
	"":         {39.9250, 21.3850, 11.8},
	"MINA":     {39.8920, 21.4135, 14.2},
	"MUZDALFA": {39.9260, 21.3920, 13.8},
	"ARAFAT":   {39.9750, 21.3480, 13.8},
}

// Treat values.
const (
	TreatKidana   = "Kidana Assets"
	TreatExternal = "External Party"
)

// TimeLayout is how timestamps are stored in SQLite.
const TimeLayout = "2006-01-02 15:04:05"

// Ticket is one service request.
type Ticket struct {
	SRID                 int64
	Site, Source         string
	Status, StatusDesc   string
	StatusDate           string
	Class1AR, Class1EN   string
	Class2AR, Class2EN   string
	Class3AR, Class3EN   string
	Class4AR, Class4EN   string
	WorkZone             string
	LocationCode         string
	BlockName, ZoneName  string
	AssetID              string
	RequestorPhone       string
	ContractCode         string
	Contractor           string
	ReportedName         string
	ReportedBy           string
	ResponseSeconds      *int64
	ResponseEscalation   string
	ResolutionSeconds    *int64
	ResolutionEscalation string
	ReportingEntity      string
	DetailsAR            string
	Lat, Lon             float64 // map position (see GeoPrecision)
	GeoValid             bool
	RepLat, RepLon       *float64 // coordinate as reported (nil = unparseable)
	GeoPrecision         string   // geo.Prec*: how Lat/Lon relate to RepLat/RepLon
	GeoOffsetM           *float64 // reported point → location consensus (moved, conflict)
	LocReports           int      // usable reports for this location
	LocSupport           int      // of those, how many agree on its consensus point
	Priority             int
	ExternalTicketID     string
	HandlingPartyAR      string
	Treat                string
	OpenedAt             string
	DispatchedAt         string
	ResolvedAt           string
	LifespanSeconds      *int64
	Period               string
	CSAT, CES, Speed     *int64
	SurveyAt             string
}

// Escalated reports whether either escalation field is set.
func (t Ticket) Escalated() bool {
	return t.ResponseEscalation != "" || t.ResolutionEscalation != ""
}

// KPIs aggregates a filtered slice.
// MinSurveyN is the number of matched survey ratings needed before the
// satisfaction KPIs switch from the season benchmark to the uploaded data.
const MinSurveyN = 30

type KPIs struct {
	// Extreme-duration context: the active fence and how many response /
	// resolution times in this view exceed it (raw counts, before any
	// "ignore"). Out echoes Filter.Out.
	Fence                   Fences
	ExtremeResp, ExtremeRes int
	Out                     string

	Total            int
	P1               int
	Unmapped         int // tickets without valid coordinates
	Relocated        int // tickets whose map position was corrected to their location (geo moved/placed)
	AvgResponseMin   *float64
	AvgResolutionMin *float64
	AvgLifespanMin   *float64
	EscalationPct    float64
	// Kidana vs External split of response / resolution.
	KidanaResponseMin     *float64
	ExternalResponseMin   *float64
	KidanaResolutionMin   *float64
	ExternalResolutionMin *float64
	// Medians (the headline figures — see internal/db/median.go) and the
	// share handled within the Kidana target for the selected phase.
	MedianResponseMin           *float64
	MedianResolutionMin         *float64
	KidanaMedianResponseMin     *float64
	ExternalMedianResponseMin   *float64
	KidanaMedianResolutionMin   *float64
	ExternalMedianResolutionMin *float64
	ResponseWithinPct           *float64
	ResolutionWithinPct         *float64
	TargetResponseMin           float64
	TargetResolutionMin         float64
	// Satisfaction: from uploaded surveys once SurveyN reaches MinSurveyN,
	// otherwise the season benchmark (a handful of ratings is not a rate).
	SurveyN     int
	CSATPct     float64
	CESPct      float64
	SpeedPct    float64
	IsBenchmark bool
	Benchmark   map[string]float64 // keys: csat, ces, speed, resolution (0–1)
	DailyAvg    float64
	FirstOpened string
	LastOpened  string
}

// P1Pct returns the share of Priority 1 tickets (0–100).
func (k KPIs) P1Pct() float64 {
	if k.Total == 0 {
		return 0
	}
	return 100 * float64(k.P1) / float64(k.Total)
}

// TicketRow is a compact row for the ticket table.
type TicketRow struct {
	SRID              int64
	Site              string
	OpenedAt          string
	Class1AR          string
	Class1EN          string
	Class2AR          string
	Class2EN          string
	BlockName         string
	Contractor        string
	Priority          int
	Treat             string
	ResponseSeconds   *int64
	ResolutionSeconds *int64
	Escalated         bool
	Period            string
}

// TicketPage is one page of the ticket table.
type TicketPage struct {
	Rows     []TicketRow
	Total    int
	Page     int
	PageSize int
}

// Pages returns the page count.
func (p TicketPage) Pages() int {
	if p.PageSize == 0 {
		return 1
	}
	n := (p.Total + p.PageSize - 1) / p.PageSize
	if n < 1 {
		return 1
	}
	return n
}

// NamedCount is a label with a count; AR/EN both carried for bilingual display.
type NamedCount struct {
	AR, EN string
	Count  int
}

// BlockDetail backs the block inspector drawer.
type BlockDetail struct {
	Site                string
	Block               string
	Zone                string
	Total               int
	P1                  int
	AvgResponseMin      *float64
	AvgResolutionMin    *float64
	MedianResponseMin   *float64
	MedianResolutionMin *float64
	EscalationPct       float64
	CSATPct             *float64
	ByPeriod            map[string]int
	TopIssues           []NamedCount
	Contractors         []NamedCount
	Recent              []TicketRow
}

// Option is a select option (Value is the stable English key).
type Option struct {
	Value, AR, EN string
	Count         int
}

// FilterOptions are the distinct values available for each select, computed
// against the current filter (cascading Class1→Class4).
type FilterOptions struct {
	Class1, Class2, Class3, Class4 []Option
	Contractors                    []Option
	Sources                        []Option
}

// Filter is the dashboard slice, parsed from the URL query string.
type Filter struct {
	Site       string
	Period     string
	From, To   string // YYYY-MM-DD inclusive
	Treat      string
	C1, C2     string
	C3, C4     string
	Contractor string
	Source     string
	Priority   int // 0 = all
	// Q is free-text search over search_norm (see NormalizeSearch).
	Q string
	// Out is how extreme durations are treated: "" include everything,
	// OutIgnore drop them from time statistics (requests still count),
	// OutOnly show only requests with an extreme time. Fence picks the
	// threshold: "" automatic (statistical) or one of FencePresets.
	Out   string
	Fence string
	Lang  string
	Sort  string
	Desc  bool
	Page  int
}

var dateRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

func oneOf(v string, allowed ...string) string {
	for _, a := range allowed {
		if strings.EqualFold(v, a) {
			return a
		}
	}
	return ""
}

// clipRunes trims s and caps it at n characters (not bytes: Arabic is 2 bytes/char).
func clipRunes(s string, n int) string {
	r := []rune(strings.Join(strings.Fields(s), " "))
	if len(r) > n {
		r = r[:n]
	}
	return string(r)
}

func clip(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 300 {
		s = s[:300]
	}
	return s
}

// SortColumns whitelists sortable ticket-table columns → SQL expression.
var SortColumns = map[string]string{
	"opened":     "opened_at",
	"sr":         "sr_id",
	"priority":   "priority",
	"response":   "response_seconds",
	"resolution": "resolution_seconds",
	"site":       "site",
}

// ParseFilter whitelists and normalizes query parameters.
func ParseFilter(q url.Values) Filter {
	f := Filter{
		Site:       oneOf(q.Get("site"), Sites...),
		Period:     oneOf(q.Get("period"), Periods...),
		Treat:      oneOf(q.Get("treat"), TreatKidana, TreatExternal),
		C1:         clip(q.Get("c1")),
		C2:         clip(q.Get("c2")),
		C3:         clip(q.Get("c3")),
		C4:         clip(q.Get("c4")),
		Contractor: clip(q.Get("contractor")),
		Source:     clip(q.Get("source")),
		Lang:       oneOf(q.Get("lang"), "ar", "en"),
		Q:          clipRunes(q.Get("q"), 80),
		Out:        oneOf(q.Get("out"), OutIgnore, OutOnly),
		Fence:      oneOf(q.Get("fence"), FenceKeys...),
		Sort:       q.Get("sort"),
		Desc:       q.Get("dir") != "asc",
	}
	if d := q.Get("from"); dateRe.MatchString(d) {
		f.From = d
	}
	if d := q.Get("to"); dateRe.MatchString(d) {
		f.To = d
	}
	if f.From != "" && f.To != "" && f.From > f.To {
		f.From, f.To = f.To, f.From
	}
	switch q.Get("priority") {
	case "1":
		f.Priority = 1
	case "3":
		f.Priority = 3
	}
	if _, ok := SortColumns[f.Sort]; !ok {
		f.Sort = "opened"
	}
	if p, err := strconv.Atoi(q.Get("page")); err == nil && p > 1 {
		f.Page = p
	} else {
		f.Page = 1
	}
	if f.Lang == "" {
		f.Lang = "ar"
	}
	return f
}

// Where builds a parameterized WHERE clause (including the keyword, or "")
// for the tickets table.
func (f Filter) Where() (string, []any) {
	var conds []string
	var args []any
	add := func(cond string, v any) {
		conds = append(conds, cond)
		args = append(args, v)
	}
	if f.Site != "" {
		add("site = ?", f.Site)
	}
	if f.Period != "" {
		add("period = ?", f.Period)
	}
	if f.From != "" {
		add("opened_at >= ?", f.From+" 00:00:00")
	}
	if f.To != "" {
		add("opened_at <= ?", f.To+" 23:59:59")
	}
	if f.Treat != "" {
		add("treat = ?", f.Treat)
	}
	if f.C1 != "" {
		add("class1_en = ?", f.C1)
	}
	if f.C2 != "" {
		add("class2_en = ?", f.C2)
	}
	if f.C3 != "" {
		add("class3_en = ?", f.C3)
	}
	if f.C4 != "" {
		add("class4_en = ?", f.C4)
	}
	if f.Contractor != "" {
		add("contractor = ?", f.Contractor)
	}
	if f.Source != "" {
		add("source = ?", f.Source)
	}
	if f.Priority != 0 {
		add("priority = ?", f.Priority)
	}
	if f.Q != "" {
		c, a := searchCond(f.Q)
		conds = append(conds, c)
		args = append(args, a...)
	}
	if len(conds) == 0 {
		return "", nil
	}
	return " WHERE " + strings.Join(conds, " AND "), args
}

// Values encodes the filter back to a query string (omitting empty fields and
// page/sort so links reset paging).
func (f Filter) Values() url.Values {
	v := url.Values{}
	set := func(k, s string) {
		if s != "" {
			v.Set(k, s)
		}
	}
	set("site", f.Site)
	set("period", f.Period)
	set("from", f.From)
	set("to", f.To)
	set("treat", f.Treat)
	set("c1", f.C1)
	set("c2", f.C2)
	set("c3", f.C3)
	set("c4", f.C4)
	set("contractor", f.Contractor)
	set("source", f.Source)
	if f.Priority != 0 {
		v.Set("priority", strconv.Itoa(f.Priority))
	}
	set("q", f.Q)
	set("out", f.Out)
	set("fence", f.Fence)
	if f.Lang != "" && f.Lang != "ar" {
		v.Set("lang", f.Lang)
	}
	return v
}

// Query returns Values().Encode().
func (f Filter) Query() string { return f.Values().Encode() }

// With returns the query string with one key overridden ("" deletes it).
func (f Filter) With(key, val string) string {
	v := f.Values()
	if val == "" {
		v.Del(key)
	} else {
		v.Set(key, val)
	}
	// Removing a class level clears the levels beneath it.
	if val == "" {
		switch key {
		case "c1":
			v.Del("c2")
			v.Del("c3")
			v.Del("c4")
		case "c2":
			v.Del("c3")
			v.Del("c4")
		case "c3":
			v.Del("c4")
		}
	}
	return v.Encode()
}

// Active reports whether any data filter (not lang/sort/page) is set.
func (f Filter) Active() bool {
	w, _ := f.Where()
	return w != "" || f.Out != "" || f.Fence != ""
}

// ChartData is the /api/charts payload.
type ChartData struct {
	Daily      []DailyPoint      `json:"daily"`
	Pareto     []ParetoBar       `json:"pareto"`
	Contractor []ContractorSLA   `json:"contractor"`
	Phases     []PhaseCompare    `json:"phases"`
	Phase      PhaseBounds       `json:"phaseBounds"`
	Targets    Targets           `json:"targets"`
	Lang       string            `json:"lang"`
	Labels     map[string]string `json:"labels"`
}

// Targets are the Kidana benchmark minutes for the filter's phase.
type Targets struct {
	ResponseMin   float64 `json:"responseMin"`
	ResolutionMin float64 `json:"resolutionMin"`
}

// DailyPoint is one day of volume for the timeline brush.
type DailyPoint struct {
	Date  string `json:"date"`
	Count int    `json:"count"`
	P1    int    `json:"p1"`
}

// ParetoBar is one category in the Pareto chart.
type ParetoBar struct {
	Label    string  `json:"label"`
	Key      string  `json:"key"`
	Count    int     `json:"count"`
	CumPct   float64 `json:"cumPct"`
	VitalFew bool    `json:"vital"`
}

// ContractorSLA compares contractors on response/resolution.
type ContractorSLA struct {
	Name                string   `json:"name"`
	Count               int      `json:"count"`
	ResponseMin         *float64 `json:"responseMin"`   // median
	ResolutionMin       *float64 `json:"resolutionMin"` // median
	ResponseAvgMin      *float64 `json:"responseAvgMin"`
	ResolutionAvgMin    *float64 `json:"resolutionAvgMin"`
	ResponseWithinPct   *float64 `json:"responseWithinPct"`
	ResolutionWithinPct *float64 `json:"resolutionWithinPct"`
	EscalationPct       float64  `json:"escalationPct"`
}

// PhaseCompare is actual vs benchmark for one phase × party.
type PhaseCompare struct {
	Period string `json:"period"`
	Party  string `json:"party"`
	Count  int    `json:"count"`
	// Averages, like the report benchmarks they are compared with.
	ResponseMin            *float64 `json:"responseMin"`
	ResolutionMin          *float64 `json:"resolutionMin"`
	ResponseMedianMin      *float64 `json:"responseMedianMin"`
	ResolutionMedianMin    *float64 `json:"resolutionMedianMin"`
	BenchmarkResponseMin   *float64 `json:"benchResponseMin"`
	BenchmarkResolutionMin *float64 `json:"benchResolutionMin"`
}

// PhaseBounds are passed to the timeline so it can shade phases.
type PhaseBounds struct {
	ReadinessStart string `json:"readinessStart"`
	OperationStart string `json:"operationStart"`
	OperationEnd   string `json:"operationEnd"`
	Arafah         string `json:"arafah"`
}
