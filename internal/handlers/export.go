package handlers

import (
	"bufio"
	"context"
	"encoding/csv"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/HZamzami/mashaer-analytics/internal/db"
	"github.com/HZamzami/mashaer-analytics/internal/models"
	"github.com/HZamzami/mashaer-analytics/web/templates"
)

// ExportCSV streams the requests in the current view as UTF-8 CSV (with a
// BOM so Excel shows Arabic correctly). No personal data: no requester
// name/phone, reporter or free-text details.
func (h *Handler) ExportCSV(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	f := filterFrom(w, r)
	l := f.Lang
	fence, err := h.Store.Fences(ctx, f)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	name := templates.CSVFileName(f, time.Now().In(makkah))
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"; filename*=UTF-8''%s`, name, url.PathEscape(name)))
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")

	bw := bufio.NewWriterSize(w, 64<<10)
	defer func() { _ = bw.Flush() }()
	_, _ = bw.WriteString("\uFEFF")
	cw := csv.NewWriter(bw)
	pick := func(ar, en string) string { return templates.Pick(l, ar, en) }
	_ = cw.Write([]string{
		pick("رقم البلاغ", "SR"), pick("تاريخ الفتح", "Opened"), pick("المشعر", "Site"), pick("المربع", "Block"),
		pick("المنطقة", "Zone"), pick("التصنيف 1", "Category L1"), pick("التصنيف 2", "Category L2"), pick("التصنيف 3", "Category L3"),
		pick("المقاول", "Contractor"), pick("القناة", "Source"), pick("الأولوية", "Priority"), pick("جهة المعالجة", "Handled by"),
		pick("المرحلة", "Phase"), pick("زمن الاستجابة (د)", "Response (min)"), pick("زمن المعالجة (د)", "Resolution (min)"),
		pick("تصعيد الاستجابة", "Response escalation"), pick("تصعيد المعالجة", "Resolution escalation"),
		pick("استجابة متطرفة", "Extreme response"), pick("معالجة متطرفة", "Extreme resolution"),
	})
	yes := func(b bool) string {
		if b {
			return pick("نعم", "yes")
		}
		return ""
	}
	err = h.Store.ExportRows(ctx, f, func(x db.ExportRow) error {
		return cw.Write([]string{
			strconv.FormatInt(x.SRID, 10), x.OpenedAt, templates.SiteLabel(l, x.Site), cell(x.Block), cell(x.Zone),
			cell(pick(x.C1AR, x.C1EN)), cell(pick(x.C2AR, x.C2EN)), cell(pick(x.C3AR, x.C3EN)),
			cell(x.Contractor), cell(x.Source), templates.T(l, "priority."+strconv.Itoa(x.Priority)),
			templates.TreatLabel(l, x.Treat), templates.PeriodLabel(l, x.Period),
			mins(x.RespSec), mins(x.ResSec), cell(x.RespEsc), cell(x.ResEsc),
			yes(models.Exceeds(x.RespSec, fence.RespMin)), yes(models.Exceeds(x.ResSec, fence.ResMin)),
		})
	})
	cw.Flush()
	if err == nil {
		err = cw.Error()
	}
	if err != nil {
		// Headers are gone; the truncated file is the best signal left.
		h.Log.Error("csv export failed", "err", err)
	}
}

func mins(sec *int64) string {
	if sec == nil {
		return ""
	}
	return strconv.FormatFloat(float64(*sec)/60, 'f', 1, 64)
}

// cell neutralises spreadsheet formulas (CSV injection): text that starts
// with = + - @ or a control character is prefixed with an apostrophe.
func cell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}
