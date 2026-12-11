package templates

import (
	"fmt"
	"math"

	"github.com/HZamzami/mashaer-analytics/internal/geo"
	"github.com/HZamzami/mashaer-analytics/internal/models"
)

// Location precision (internal/geo/locate.go): strings and drawer helpers.
func init() {
	for k, v := range map[string][2]string{
		"drawer.precision":       {"دقة الموقع", "Location accuracy"},
		"drawer.coords.map":      {"الإحداثيات على الخريطة", "Map coordinates"},
		"drawer.coords.reported": {"الإحداثيات الواردة في البلاغ", "Reported coordinates"},
		"geo.prec":               {"دقة الموقع", "Location"},
		"geo.prec.confirmed":     {"مؤكَّد", "Confirmed"},
		"geo.prec.moved":         {"مُصحَّح", "Corrected"},
		"geo.prec.placed":        {"مُقدَّر من الموقع", "Placed by location"},
		"geo.prec.conflict":      {"غير محسوم", "Disputed"},
		"geo.prec.area":          {"تقريبي", "Approximate"},
		"geo.prec.unverified":    {"غير متحقَّق منه", "Unverified"},
		"geo.prec.missing":       {"غير متاح", "Unavailable"},
		"geo.note.confirmed": {
			"يتوافق مع بقية بلاغات هذا الموقع: %s من %s على بُعد 75 م أو أقل من النقطة التي تتفق عليها.",
			"Matches the other reports for this location: %s of %s are within 75 m of where they agree.",
		},
		"geo.note.moved": {
			"الإحداثيات الواردة في البلاغ تبعد %s م عن النقطة التي تتفق عليها بقية بلاغات هذا الموقع، فنُقل البلاغ إليها.",
			"The reported coordinates were %s m from where the other reports for this location agree, so the request was moved there.",
		},
		"geo.note.placed": {
			"لم تُسجَّل إحداثيات صالحة، فوُضع البلاغ في النقطة التي تتفق عليها بلاغات هذا الموقع.",
			"No valid coordinates were reported, so the request is placed where the reports for this location agree.",
		},
		"geo.note.conflict": {
			"يبعد %s م عن النقطة التي تتفق عليها أغلب بلاغات هذا الموقع، لكن بلاغات أخرى قريبة منه تؤيده؛ قد يغطي الرمز أكثر من مكان، فأُبقي كما أُبلغ.",
			"%s m from where most reports for this location agree, but nearby reports back it up (the code may cover more than one place), so it is kept as reported.",
		},
		"geo.note.area": {
			"رمز الموقع يغطي منطقة أو شبكة، فليس له نقطة واحدة يُتحقق منها؛ يُعرض كما أُبلغ.",
			"This location code covers a zone or network, so there is no single point to check against; shown as reported.",
		},
		"geo.note.unverified": {
			"بلاغات هذا الموقع أقل من أن يُتحقق منها؛ يُعرض كما أُبلغ.",
			"Too few reports for this location to cross-check; shown as reported.",
		},
		"status.relocated": {"بموقع مُصحَّح", "with a corrected location"},
		"status.relocated.hint": {
			"بلاغات نُقلت لأن إحداثياتها بعيدة عن النقطة التي تتفق عليها بقية بلاغات الموقع نفسه",
			"Requests moved because their coordinates were far from where the other reports for the same location agree",
		},
		"lg.moved":     {"موقع مُصحَّح", "Corrected location"},
		"geo.tt.moved": {"موقع مُصحَّح · نُقل %s م", "Location corrected · moved %s m"},
	} {
		dict[k] = v
	}
	clientStrings = append(clientStrings, "geo.prec", "geo.prec.placed", "geo.prec.conflict",
		"geo.prec.area", "geo.prec.unverified", "lg.moved", "geo.tt.moved")
}

// geoShown reports whether the drawer explains the ticket's location
// precision ("missing" has its own no-coordinates note).
func geoShown(t models.Ticket) bool {
	return t.GeoPrecision != "" && t.GeoPrecision != geo.PrecMissing
}

// geoRelocated: the map position is not the reported one.
func geoRelocated(t models.Ticket) bool {
	return t.GeoPrecision == geo.PrecMoved || t.GeoPrecision == geo.PrecPlaced
}

func geoPill(p string) string {
	switch p {
	case geo.PrecConfirmed:
		return "pill bg-green-10 text-green"
	case geo.PrecMoved, geo.PrecPlaced:
		return "pill bg-gold-20 text-ink"
	case geo.PrecConflict:
		return "pill bg-sky-15 text-ink"
	}
	return "pill bg-ink-5 text-ink-80"
}

func geoNote(lang string, t models.Ticket) string {
	note := T(lang, "geo.note."+t.GeoPrecision)
	off := "—"
	if t.GeoOffsetM != nil {
		off = Int(int(math.Round(*t.GeoOffsetM)))
	}
	switch t.GeoPrecision {
	case geo.PrecConfirmed:
		return fmt.Sprintf(note, Int(t.LocSupport), Int(t.LocReports))
	case geo.PrecMoved, geo.PrecConflict:
		return fmt.Sprintf(note, off)
	}
	return note
}

// reportedCoords formats the coordinate as reported, "—" when unparseable.
func reportedCoords(t models.Ticket) string {
	if t.RepLat == nil || t.RepLon == nil {
		return "—"
	}
	return coord(*t.RepLat) + ", " + coord(*t.RepLon)
}
