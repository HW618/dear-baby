package api

import (
	"bytes"
	"net/http"
	"strconv"
	"strings"

	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/HW618/dear-baby/server/internal/service"
)

type growthAlbumHandler struct {
	growthSvc *service.GrowthService
	albumSvc  *service.AlbumService
}

func registerGrowthAndAlbumRoutes(
	mux *http.ServeMux,
	jwtSvc *service.JWTService,
	authSvc *service.AuthService,
	growthSvc *service.GrowthService,
	albumSvc *service.AlbumService,
) {
	h := &growthAlbumHandler{growthSvc: growthSvc, albumSvc: albumSvc}
	auth := func(fn func(http.ResponseWriter, *http.Request)) http.HandlerFunc {
		return requireMemberAuth(jwtSvc, authSvc, fn)
	}

	// V1.1 Growth Diary (11 ops)
	mux.HandleFunc("GET /api/v1/babies/{babyId}/growth/measurements", auth(h.listMeasurements))
	mux.HandleFunc("POST /api/v1/babies/{babyId}/growth/measurements", auth(h.createMeasurement))
	mux.HandleFunc("PATCH /api/v1/babies/{babyId}/growth/measurements/{measurementId}", auth(h.patchMeasurement))
	mux.HandleFunc("DELETE /api/v1/babies/{babyId}/growth/measurements/{measurementId}", auth(h.deleteMeasurement))
	mux.HandleFunc("GET /api/v1/babies/{babyId}/growth/curves", auth(h.getCurves))
	mux.HandleFunc("POST /api/v1/babies/{babyId}/diary/photo-upload-url", auth(h.postDiaryPhotoUploadURL))
	mux.HandleFunc("GET /api/v1/babies/{babyId}/diary", auth(h.listDiary))
	mux.HandleFunc("POST /api/v1/babies/{babyId}/diary", auth(h.createDiary))
	mux.HandleFunc("PATCH /api/v1/babies/{babyId}/diary/{entryId}", auth(h.patchDiary))
	mux.HandleFunc("DELETE /api/v1/babies/{babyId}/diary/{entryId}", auth(h.deleteDiary))
	mux.HandleFunc("GET /api/v1/babies/{babyId}/growth/sync", auth(h.syncGrowth))

	// M3 Baby Album (6 ops)
	mux.HandleFunc("POST /api/v1/babies/{babyId}/album/upload-url", auth(h.postAlbumUploadURL))
	mux.HandleFunc("GET /api/v1/babies/{babyId}/album", auth(h.listAlbum))
	mux.HandleFunc("POST /api/v1/babies/{babyId}/album", auth(h.createAlbum))
	mux.HandleFunc("PATCH /api/v1/babies/{babyId}/album/{itemId}", auth(h.patchAlbum))
	mux.HandleFunc("DELETE /api/v1/babies/{babyId}/album/{itemId}", auth(h.deleteAlbum))
	mux.HandleFunc("POST /api/v1/babies/{babyId}/album/batch-delete", auth(h.batchDeleteAlbum))
	mux.HandleFunc("GET /api/v1/babies/{babyId}/album/sync", auth(h.syncAlbum))
	mux.HandleFunc("POST /api/v1/babies/{babyId}/media-urls", auth(h.resolveMediaURLs))
}

func (h *growthAlbumHandler) listMeasurements(w http.ResponseWriter, r *http.Request) {
	limit := 100
	if l := strings.TrimSpace(r.URL.Query().Get("limit")); l != "" {
		if n, err := strconv.Atoi(l); err == nil {
			limit = n
		}
	}
	items, err := h.growthSvc.ListMeasurements(r.Context(), memberFromCtx(r.Context()), r.PathValue("babyId"), limit)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *growthAlbumHandler) createMeasurement(w http.ResponseWriter, r *http.Request) {
	var req domain.CreateGrowthMeasurementRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	res, replayed, err := h.growthSvc.CreateMeasurement(r.Context(), memberFromCtx(r.Context()), r.PathValue("babyId"), req)
	if err != nil {
		writeError(w, err)
		return
	}
	status := http.StatusCreated
	if replayed {
		status = http.StatusOK
		w.Header().Set("X-Deduplicated", "true")
	}
	writeJSON(w, status, res)
}

func (h *growthAlbumHandler) patchMeasurement(w http.ResponseWriter, r *http.Request) {
	ver, err := parseIfMatch(r)
	if err != nil {
		writeError(w, err)
		return
	}
	var req domain.UpdateGrowthMeasurementRequest
	rawFields, err := decodeJSONWithRawFields(r, &req)
	if err != nil {
		writeError(w, err)
		return
	}
	for field, clear := range map[string]*bool{
		"weight_kg": &req.ClearWeight,
		"height_cm": &req.ClearHeight,
		"head_cm":   &req.ClearHead,
		"note":      &req.ClearNote,
	} {
		if rawVal, ok := rawFields[field]; ok && bytes.Equal(bytes.TrimSpace(rawVal), []byte("null")) {
			*clear = true
		}
	}
	res, err := h.growthSvc.UpdateMeasurement(r.Context(), memberFromCtx(r.Context()), r.PathValue("babyId"), r.PathValue("measurementId"), req, ver)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *growthAlbumHandler) deleteMeasurement(w http.ResponseWriter, r *http.Request) {
	if err := h.growthSvc.DeleteMeasurement(r.Context(), memberFromCtx(r.Context()), r.PathValue("babyId"), r.PathValue("measurementId")); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, domain.MessageResponse{Message: "生长测量记录已删除"})
}

func (h *growthAlbumHandler) getCurves(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	useCorr := q.Get("use_corrected_age") == "true"
	res, err := h.growthSvc.GetGrowthCurves(r.Context(), memberFromCtx(r.Context()), r.PathValue("babyId"), q.Get("metric"), useCorr)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *growthAlbumHandler) postDiaryPhotoUploadURL(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ContentType string `json:"content_type"`
		SizeBytes   int64  `json:"size_bytes"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	res, err := h.growthSvc.RequestDiaryPhotoUploadURL(r.Context(), memberFromCtx(r.Context()), r.PathValue("babyId"), req.ContentType, req.SizeBytes)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *growthAlbumHandler) listDiary(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit := 50
	if l := strings.TrimSpace(q.Get("limit")); l != "" {
		if n, err := strconv.Atoi(l); err == nil {
			limit = n
		}
	}
	res, err := h.growthSvc.ListDiaryEntries(r.Context(), memberFromCtx(r.Context()), r.PathValue("babyId"), q.Get("entry_type"), limit, q.Get("cursor"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *growthAlbumHandler) createDiary(w http.ResponseWriter, r *http.Request) {
	var req domain.CreateDiaryEntryRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	res, replayed, err := h.growthSvc.CreateDiaryEntry(r.Context(), memberFromCtx(r.Context()), r.PathValue("babyId"), req)
	if err != nil {
		writeError(w, err)
		return
	}
	status := http.StatusCreated
	if replayed {
		status = http.StatusOK
		w.Header().Set("X-Deduplicated", "true")
	}
	writeJSON(w, status, res)
}

func (h *growthAlbumHandler) patchDiary(w http.ResponseWriter, r *http.Request) {
	ver, err := parseIfMatch(r)
	if err != nil {
		writeError(w, err)
		return
	}
	var req domain.UpdateDiaryEntryRequest
	rawFields, err := decodeJSONWithRawFields(r, &req)
	if err != nil {
		writeError(w, err)
		return
	}
	if rawVal, ok := rawFields["content"]; ok && bytes.Equal(bytes.TrimSpace(rawVal), []byte("null")) {
		req.ClearContent = true
	}
	res, err := h.growthSvc.UpdateDiaryEntry(r.Context(), memberFromCtx(r.Context()), r.PathValue("babyId"), r.PathValue("entryId"), req, ver)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *growthAlbumHandler) deleteDiary(w http.ResponseWriter, r *http.Request) {
	deleteLinkedPhotos := false
	if raw := strings.TrimSpace(r.URL.Query().Get("delete_linked_photos")); raw != "" {
		parsed, err := strconv.ParseBool(raw)
		if err != nil {
			writeError(w, domain.ErrValidation("delete_linked_photos 须为布尔值"))
			return
		}
		deleteLinkedPhotos = parsed
	}
	if err := h.growthSvc.DeleteDiaryEntry(r.Context(), memberFromCtx(r.Context()), r.PathValue("babyId"), r.PathValue("entryId"), deleteLinkedPhotos); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, domain.MessageResponse{Message: "成长日记条目已删除"})
}

func (h *growthAlbumHandler) syncGrowth(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit := 200
	if l := strings.TrimSpace(q.Get("limit")); l != "" {
		if n, err := strconv.Atoi(l); err == nil {
			limit = n
		}
	}
	includeDiary := true
	if raw := strings.TrimSpace(q.Get("include_diary")); raw != "" {
		parsed, err := strconv.ParseBool(raw)
		if err != nil {
			writeError(w, domain.ErrValidation("include_diary 须为布尔值"))
			return
		}
		includeDiary = parsed
	}
	res, err := h.growthSvc.SyncGrowth(r.Context(), memberFromCtx(r.Context()), r.PathValue("babyId"), q.Get("since"), q.Get("since_id"), limit, includeDiary)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *growthAlbumHandler) postAlbumUploadURL(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ContentType string `json:"content_type"`
		SizeBytes   int64  `json:"size_bytes"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	res, err := h.albumSvc.RequestUploadURL(r.Context(), memberFromCtx(r.Context()), r.PathValue("babyId"), req.ContentType, req.SizeBytes)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *growthAlbumHandler) listAlbum(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit := 30
	if l := strings.TrimSpace(q.Get("limit")); l != "" {
		if n, err := strconv.Atoi(l); err == nil {
			limit = n
		}
	}
	favOnly := q.Get("favorite_only") == "true"
	tz := strings.TrimSpace(q.Get("tz"))
	if tz == "" {
		tz = domain.DefaultTimeZone
	}
	items, nextCursor, err := h.albumSvc.ListAlbumItems(r.Context(), memberFromCtx(r.Context()), r.PathValue("babyId"), favOnly, q.Get("tag"), q.Get("month"), tz, limit, q.Get("cursor"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items":       items,
		"next_cursor": nextCursor,
	})
}

func (h *growthAlbumHandler) createAlbum(w http.ResponseWriter, r *http.Request) {
	var req domain.CreateAlbumItemRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	res, replayed, err := h.albumSvc.CreateAlbumItem(r.Context(), memberFromCtx(r.Context()), r.PathValue("babyId"), req)
	if err != nil {
		writeError(w, err)
		return
	}
	status := http.StatusCreated
	if replayed {
		status = http.StatusOK
		w.Header().Set("X-Deduplicated", "true")
	}
	writeJSON(w, status, res)
}

func (h *growthAlbumHandler) patchAlbum(w http.ResponseWriter, r *http.Request) {
	ver, err := parseIfMatch(r)
	if err != nil {
		writeError(w, err)
		return
	}
	var req domain.UpdateAlbumItemRequest
	rawFields, err := decodeJSONWithRawFields(r, &req)
	if err != nil {
		writeError(w, err)
		return
	}
	for field, clear := range map[string]*bool{
		"taken_offset_minutes": &req.ClearTakenOffset,
		"location_city":        &req.ClearLocationCity,
		"location_district":    &req.ClearLocationDistrict,
		"title":                &req.ClearTitle,
		"description":          &req.ClearDescription,
		"message":              &req.ClearMessage,
	} {
		if rawVal, ok := rawFields[field]; ok && bytes.Equal(bytes.TrimSpace(rawVal), []byte("null")) {
			*clear = true
		}
	}
	res, err := h.albumSvc.UpdateAlbumItem(r.Context(), memberFromCtx(r.Context()), r.PathValue("babyId"), r.PathValue("itemId"), req, ver)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *growthAlbumHandler) batchDeleteAlbum(w http.ResponseWriter, r *http.Request) {
	var req domain.BatchDeleteAlbumItemsRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	res, err := h.albumSvc.BatchDeleteAlbumItems(r.Context(), memberFromCtx(r.Context()), r.PathValue("babyId"), req.ItemIDs)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *growthAlbumHandler) deleteAlbum(w http.ResponseWriter, r *http.Request) {
	if err := h.albumSvc.DeleteAlbumItem(r.Context(), memberFromCtx(r.Context()), r.PathValue("babyId"), r.PathValue("itemId")); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, domain.MessageResponse{Message: "相册条目已删除"})
}

func (h *growthAlbumHandler) syncAlbum(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit := 100
	if l := strings.TrimSpace(q.Get("limit")); l != "" {
		if n, err := strconv.Atoi(l); err == nil {
			limit = n
		}
	}
	res, err := h.albumSvc.SyncAlbumItems(r.Context(), memberFromCtx(r.Context()), r.PathValue("babyId"), q.Get("since"), q.Get("since_id"), limit)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *growthAlbumHandler) resolveMediaURLs(w http.ResponseWriter, r *http.Request) {
	var req domain.BatchMediaURLsRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	res, err := h.albumSvc.ResolveMediaURLs(r.Context(), memberFromCtx(r.Context()), r.PathValue("babyId"), req.StorageObjectIDs)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
