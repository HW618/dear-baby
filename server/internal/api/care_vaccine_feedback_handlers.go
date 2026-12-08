package api

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/HW618/dear-baby/server/internal/service"
)

type careVaccineFeedbackHandler struct {
	careSvc     *service.CareService
	vaccineSvc  *service.VaccineService
	feedbackSvc *service.FeedbackService
}

func registerCareVaccineFeedbackRoutes(
	mux *http.ServeMux,
	jwtSvc *service.JWTService,
	authSvc *service.AuthService,
	careSvc *service.CareService,
	vaccineSvc *service.VaccineService,
	feedbackSvc *service.FeedbackService,
) {
	h := &careVaccineFeedbackHandler{careSvc: careSvc, vaccineSvc: vaccineSvc, feedbackSvc: feedbackSvc}
	auth := func(fn func(http.ResponseWriter, *http.Request)) http.HandlerFunc {
		return requireMemberAuth(jwtSvc, authSvc, fn)
	}

	// Care & Sleep & Medical Report (9 ops)
	mux.HandleFunc("GET /api/v1/babies/{babyId}/home-summary", auth(h.getHomeSummary))
	mux.HandleFunc("GET /api/v1/babies/{babyId}/care-records", auth(h.listCareRecords))
	mux.HandleFunc("POST /api/v1/babies/{babyId}/care-records", auth(h.createCareRecord))
	mux.HandleFunc("PATCH /api/v1/babies/{babyId}/care-records/{recordId}", auth(h.patchCareRecord))
	mux.HandleFunc("DELETE /api/v1/babies/{babyId}/care-records/{recordId}", auth(h.deleteCareRecord))
	mux.HandleFunc("GET /api/v1/babies/{babyId}/sync", auth(h.syncCareRecords))
	mux.HandleFunc("POST /api/v1/babies/{babyId}/sleep/start", auth(h.startSleep))
	mux.HandleFunc("POST /api/v1/babies/{babyId}/sleep/stop", auth(h.stopSleep))
	mux.HandleFunc("GET /api/v1/babies/{babyId}/medical-report", auth(h.getMedicalReport))

	// Vaccines (3 ops)
	mux.HandleFunc("GET /api/v1/babies/{babyId}/vaccines", auth(h.listVaccines))
	mux.HandleFunc("POST /api/v1/babies/{babyId}/vaccines", auth(h.createCustomVaccine))
	mux.HandleFunc("PATCH /api/v1/babies/{babyId}/vaccines/{vaccineRecordId}", auth(h.patchVaccine))

	// Feedback (3 ops)
	mux.HandleFunc("GET /api/v1/feedback", auth(h.listFeedback))
	mux.HandleFunc("POST /api/v1/feedback", auth(h.createFeedback))
	mux.HandleFunc("POST /api/v1/feedback/screenshot-upload-url", auth(h.postScreenshotUploadURL))
}

func (h *careVaccineFeedbackHandler) getHomeSummary(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	res, err := h.careSvc.GetHomeSummary(r.Context(), memberFromCtx(r.Context()), r.PathValue("babyId"), q.Get("date"), q.Get("tz"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *careVaccineFeedbackHandler) listCareRecords(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit := 50
	if l := strings.TrimSpace(q.Get("limit")); l != "" {
		if n, err := strconv.Atoi(l); err == nil {
			limit = n
		}
	}
	items, nextCursor, summary, err := h.careSvc.ListCareRecords(r.Context(), memberFromCtx(r.Context()), r.PathValue("babyId"), q.Get("date"), q.Get("tz"), q.Get("view"), limit, q.Get("cursor"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items":       items,
		"next_cursor": nextCursor,
		"summary":     summary,
	})
}

func (h *careVaccineFeedbackHandler) createCareRecord(w http.ResponseWriter, r *http.Request) {
	var req domain.CreateCareRecordRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	if strings.TrimSpace(req.ID) == "" {
		if hdr := strings.TrimSpace(r.Header.Get("Idempotency-Key")); hdr != "" {
			req.ID = hdr
		}
	}
	rec, replayed, err := h.careSvc.CreateCareRecord(r.Context(), memberFromCtx(r.Context()), r.PathValue("babyId"), req)
	if err != nil {
		writeError(w, err)
		return
	}
	status := http.StatusCreated
	if replayed {
		status = http.StatusOK
	}
	writeJSON(w, status, rec)
}

func (h *careVaccineFeedbackHandler) patchCareRecord(w http.ResponseWriter, r *http.Request) {
	ver, err := parseIfMatch(r)
	if err != nil {
		writeError(w, err)
		return
	}
	var req domain.UpdateCareRecordRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	res, err := h.careSvc.UpdateCareRecord(r.Context(), memberFromCtx(r.Context()), r.PathValue("babyId"), r.PathValue("recordId"), req, ver)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *careVaccineFeedbackHandler) deleteCareRecord(w http.ResponseWriter, r *http.Request) {
	if err := h.careSvc.DeleteCareRecord(r.Context(), memberFromCtx(r.Context()), r.PathValue("babyId"), r.PathValue("recordId")); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, domain.MessageResponse{Message: "记录已删除"})
}

func (h *careVaccineFeedbackHandler) syncCareRecords(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit := 200
	if l := strings.TrimSpace(q.Get("limit")); l != "" {
		if n, err := strconv.Atoi(l); err == nil {
			limit = n
		}
	}
	res, err := h.careSvc.SyncRecords(r.Context(), memberFromCtx(r.Context()), r.PathValue("babyId"), q.Get("since"), q.Get("since_id"), limit)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *careVaccineFeedbackHandler) startSleep(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID        string     `json:"id"`
		StartTime *time.Time `json:"start_time"`
		Note      *string    `json:"note"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	rec, replayed, err := h.careSvc.StartSleep(r.Context(), memberFromCtx(r.Context()), r.PathValue("babyId"), req.ID, req.StartTime, req.Note)
	if err != nil {
		writeError(w, err)
		return
	}
	status := http.StatusCreated
	if replayed {
		status = http.StatusOK
	}
	writeJSON(w, status, rec)
}

func (h *careVaccineFeedbackHandler) stopSleep(w http.ResponseWriter, r *http.Request) {
	var req struct {
		RecordID string     `json:"record_id"`
		EndTime  *time.Time `json:"end_time"`
		Discard  bool       `json:"discard"`
		Note     *string    `json:"note"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	discarded, rec, err := h.careSvc.StopSleep(r.Context(), memberFromCtx(r.Context()), r.PathValue("babyId"), req.RecordID, req.EndTime, req.Discard, req.Note)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"discarded": discarded,
		"record":    rec,
	})
}

func (h *careVaccineFeedbackHandler) getMedicalReport(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	res, err := h.careSvc.GetMedicalReport(r.Context(), memberFromCtx(r.Context()), r.PathValue("babyId"), q.Get("start_date"), q.Get("end_date"), q.Get("tz"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *careVaccineFeedbackHandler) listVaccines(w http.ResponseWriter, r *http.Request) {
	counts, items, err := h.vaccineSvc.ListVaccines(r.Context(), memberFromCtx(r.Context()), r.PathValue("babyId"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"counts": counts,
		"items":  items,
	})
}

func (h *careVaccineFeedbackHandler) createCustomVaccine(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ClientRef     *string `json:"client_ref"`
		VaccineName   string  `json:"vaccine_name"`
		IsFree        bool    `json:"is_free"`
		DoseNumber    int     `json:"dose_number"`
		TotalDoses    int     `json:"total_doses"`
		ScheduledDate string  `json:"scheduled_date"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	rec, err := h.vaccineSvc.CreateCustomVaccine(r.Context(), memberFromCtx(r.Context()), r.PathValue("babyId"), req.ClientRef, req.VaccineName, req.IsFree, req.DoseNumber, req.TotalDoses, req.ScheduledDate)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, rec)
}

func (h *careVaccineFeedbackHandler) patchVaccine(w http.ResponseWriter, r *http.Request) {
	var req service.VaccinePatchInput
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	rec, err := h.vaccineSvc.PatchVaccine(r.Context(), memberFromCtx(r.Context()), r.PathValue("babyId"), r.PathValue("vaccineRecordId"), req)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (h *careVaccineFeedbackHandler) listFeedback(w http.ResponseWriter, r *http.Request) {
	page, pageSize := parsePageParams(r)
	total, items, err := h.feedbackSvc.ListFeedback(r.Context(), memberFromCtx(r.Context()), page, pageSize)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"total":     total,
		"page":      page,
		"page_size": pageSize,
		"items":     items,
	})
}

func (h *careVaccineFeedbackHandler) createFeedback(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Category            string   `json:"category"`
		Content             string   `json:"content"`
		ContactName         *string  `json:"contact_name"`
		ScreenshotObjectIDs []string `json:"screenshot_object_ids"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	ticket, err := h.feedbackSvc.CreateFeedback(r.Context(), memberFromCtx(r.Context()), req.Category, req.Content, req.ContactName, req.ScreenshotObjectIDs)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, ticket)
}

func (h *careVaccineFeedbackHandler) postScreenshotUploadURL(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ContentType string `json:"content_type"`
		SizeBytes   int64  `json:"size_bytes"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	u, key, objID, exp, err := h.feedbackSvc.RequestScreenshotUploadURL(r.Context(), memberFromCtx(r.Context()), req.ContentType, req.SizeBytes)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"upload_url":         u,
		"object_key":         key,
		"storage_object_id":  objID,
		"expires_in_seconds": exp,
	})
}
