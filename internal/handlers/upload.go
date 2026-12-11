package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime/multipart"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/HZamzami/mashaer-analytics/internal/ingest"
	"github.com/HZamzami/mashaer-analytics/web/templates"
)

func formFile(r *http.Request, name string) (multipart.File, *multipart.FileHeader, bool) {
	f, fh, err := r.FormFile(name)
	if err != nil || fh == nil || fh.Size == 0 {
		if f != nil {
			_ = f.Close()
		}
		return nil, nil, false
	}
	return f, fh, true
}

// Upload imports a service-request workbook and/or a CSAT survey file.
// Success returns the summary partial and triggers dataset-updated so the
// page refetches; validation failures return 422 with the reasons.
func (h *Handler) Upload(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, MaxUploadBytes)
	vm := templates.UploadVM{Lang: "ar"}
	if l := r.URL.Query().Get("lang"); l == "en" {
		vm.Lang = l
	}
	if err := r.ParseMultipartForm(32 << 20); err != nil { //nolint:gosec // body capped by MaxBytesReader above
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			vm.Errors = append(vm.Errors, fmt.Sprintf("The file is larger than %d MB.", MaxUploadBytes>>20))
		} else {
			vm.Errors = append(vm.Errors, templates.T(vm.Lang, "up.nofile"))
		}
		h.render(w, r, http.StatusUnprocessableEntity, templates.UploadResult(vm))
		return
	}
	defer r.MultipartForm.RemoveAll() //nolint:errcheck
	if l := r.FormValue("lang"); l == "en" || l == "ar" {
		vm.Lang = l
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
	defer cancel()

	wb, wbh, hasWB := formFile(r, "workbook")
	sv, svh, hasSV := formFile(r, "survey")
	if !hasWB && !hasSV {
		vm.Errors = append(vm.Errors, templates.T(vm.Lang, "up.nofile"))
		h.render(w, r, http.StatusUnprocessableEntity, templates.UploadResult(vm))
		return
	}

	if hasWB {
		defer func() { _ = wb.Close() }()
		if ext := strings.ToLower(filepath.Ext(wbh.Filename)); ext != ".xlsx" && ext != ".xlsm" {
			vm.Errors = append(vm.Errors, fmt.Sprintf("«%s»: the workbook must be an .xlsx file.", wbh.Filename))
		} else {
			rep, err := ingest.ImportWorkbook(ctx, h.Store.DB, wb, filepath.Base(wbh.Filename))
			if err != nil {
				vm.Errors = append(vm.Errors, fmt.Sprintf("«%s»: %v", wbh.Filename, err))
			} else {
				h.Log.Info("workbook imported", "file", rep.Source, "rows", rep.Upserted, "skipped", rep.Skipped, "took", rep.Duration)
				vm.Workbook = &rep
			}
		}
	}
	if hasSV {
		defer func() { _ = sv.Close() }()
		rep, err := ingest.ImportSurvey(ctx, h.Store.DB, sv, filepath.Base(svh.Filename))
		if err != nil {
			vm.Errors = append(vm.Errors, fmt.Sprintf("«%s»: %v", svh.Filename, err))
		} else {
			h.Log.Info("survey imported", "file", rep.Source, "matched", rep.Matched(), "unmatched", rep.Unmatched)
			vm.Survey = &rep
		}
	}

	status := http.StatusOK
	if vm.Workbook == nil && vm.Survey == nil {
		status = http.StatusUnprocessableEntity
	} else {
		ev, _ := json.Marshal(map[string]any{"dataset-updated": true})
		w.Header().Set("HX-Trigger", string(ev))
	}
	h.render(w, r, status, templates.UploadResult(vm))
}
