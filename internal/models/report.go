package models

import "strings"

// Report is everything the printable report needs for one filter slice.
// It deliberately carries no personal data: no requestor names, phones or
// reported-by fields are selected anywhere in its queries.
type Report struct {
	Filter      Filter
	KPIs        KPIs
	Charts      ChartData
	Phases      []PhaseRow
	Sites       []SiteRow
	Blocks      []BlockRow // hottest camp blocks, all sites
	Categories  []CategoryRow
	Contractors []ContractorRow
	Ladder      EscalationLadder
	EscBySite   []RateRow
	EscByParty  []RateRow
	Sources     []RateRow
	Priority    []RateRow
	Hours       HourGrid
	Slowest     []SlowRow
	Quality     DataQuality
	FirstDay    string // yyyy-mm-dd of the earliest request in the slice
	LastDay     string
	PeakDay     DailyPoint
}

// PhaseRow summarises one operational phase.
type PhaseRow struct {
	Period     string
	Count      int
	Days       int
	PerDay     float64
	P1Pct      float64
	RespAvg    *float64 // minutes
	RespMedian *float64
	ResAvg     *float64
	ResMedian  *float64
	RespWithin *float64 // % within the response target
	ResWithin  *float64
	EscPct     float64
}

// SiteRow summarises one holy site.
type SiteRow struct {
	Site    string
	Count   int
	Share   float64 // % of the slice
	P1      int
	RespAvg *float64
	ResAvg  *float64
	EscPct  float64
	TopAR   string
	TopEN   string
	// Medians (minutes) and % within target — the headline figures.
	RespMed, ResMed       *float64
	RespWithin, ResWithin *float64
}

// BlockRow is one camp block (المربع) or Arafat zone.
type BlockRow struct {
	Site                  string
	Block                 string
	Zone                  string
	Count                 int
	P1                    int
	RespAvg               *float64
	ResAvg                *float64
	EscPct                float64
	TopAR                 string
	TopEN                 string
	RespMed, ResMed       *float64
	RespWithin, ResWithin *float64
	Lon, Lat              float64 // centroid of the block's requests
}

// CategoryRow is one Class2 system.
type CategoryRow struct {
	AR, EN string
	Count  int
	Share  float64
	CumPct float64
	P1Pct  float64
	ResAvg *float64
	ResMed *float64
}

// ContractorRow is one contractor's performance.
type ContractorRow struct {
	Name                  string
	Count                 int
	P1                    int
	RespAvg               *float64
	ResAvg                *float64
	EscPct                float64
	RespMed, ResMed       *float64
	RespWithin, ResWithin *float64
}

// EscalationLadder counts requests by the highest escalation level reached
// (index 0 = not escalated, 1–4 = level).
type EscalationLadder struct {
	Response   [5]int
	Resolution [5]int
}

// RateRow is a labelled count with an optional rate.
type RateRow struct {
	Key, AR, EN string
	Count       int
	Share       float64
	EscPct      float64
	RespAvg     *float64
	ResAvg      *float64
}

// HourGrid counts requests by date × hour of day (Riyadh wall time).
type HourGrid struct {
	Dates  []string
	Counts [][24]int
	Max    int
	Peak   struct {
		Date        string
		Hour, Count int
	}
}

// SlowRow is one of the slowest-resolved requests (no personal data).
type SlowRow struct {
	SRID       int64
	OpenedAt   string
	Site       string
	Block      string
	CatAR      string
	CatEN      string
	Contractor string
	Priority   int
	RespSec    *int64
	ResSec     *int64
}

// DataQuality lists the caveats a reader should know about.
type DataQuality struct {
	Total        int
	Unmapped     int
	NoResponse   int
	NoResolution int
	NoBlock      int
	Source       string
	ImportedAt   string
}

// EscalationLevel maps the workbook's escalation text (الاول … الرابع,
// FIRST_RESPONSE) to 1–4; empty means not escalated (0).
func EscalationLevel(s string) int {
	switch {
	case s == "":
		return 0
	case strings.Contains(s, "الرابع"):
		return 4
	case strings.Contains(s, "الثالث"):
		return 3
	case strings.Contains(s, "الثاني"):
		return 2
	}
	return 1 // الاول / الأول / FIRST_RESPONSE / anything else non-empty
}
