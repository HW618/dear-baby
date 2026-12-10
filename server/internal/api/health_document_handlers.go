package api

import (
	"bytes"
	"net/http"
	"strconv"
	"strings"

	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/HW618/dear-baby/server/internal/service"
)

type healthDocumentHandler struct {
	healthSvc *service.HealthDocumentService
}

func registerHealthDocumentRoutes(
	mux *http.ServeMux,
	jwtSvc *service.JWTService,
	authSvc *service.AuthService,
	healthSvc *service.HealthDocumentService,
) {
	h := &healthDocumentHandler{healthSvc: healthSvc}
	auth := func(fn func(http.ResponseWriter, *http.Request)) http.HandlerFunc {
		return requireMemberAuth(jwtSvc, authSvc, fn)
	}

	mux.HandleFunc("POST /api/v1/babies/{babyId}/health-documents/upload-url", auth(h.postUploadURL))
	mux.HandleFunc("GET /api/v1/babies/{babyId}/health-documents", auth(h.list))
	mux.HandleFunc("POST /api/v1/babies/{babyId}/health-documents", auth(h.create))
	mux.HandleFunc("PATCH /api/v1/babies/{babyId}/health-documents/{documentId}", auth(h.patch))
	mux.HandleFunc("DELETE /api/v1/babies/{babyId}/health-documents/{documentId}", auth(h.delete))
	mux.HandleFunc("GET /api/v1/babies/{babyId}/health-documents/sync", auth(h.sync))
}

func (h *healthDocumentHandler) postUploadURL(w http.ResponseWriter, r *http.Request) {
	var req domain.HealthDocumentUploadURLRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	res, err := h.healthSvc.RequestUploadURL(r.Context(), memberFromCtx(r.Context()), r.PathValue("babyId"), req.ContentType, req.SizeBytes)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *healthDocumentHandler) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit := 30
	if raw := strings.TrimSpace(q.Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil {
			limit = n
		}
	}
	res, err := h.healthSvc.List(r.Context(), memberFromCtx(r.Context()), r.PathValue("babyId"), q.Get("doc_type"), q.Get("q"), limit, q.Get("cursor"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *healthDocumentHandler) create(w http.ResponseWriter, r *http.Request) {
	var req domain.CreateHealthDocumentRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	res, replayed, err := h.healthSvc.Create(r.Context(), memberFromCtx(r.Context()), r.PathValue("babyId"), req)
	if err != nil {
		writeError(w, err)
		return
	}
	status := http.StatusCreated
	if replayed {
		status = http.StatusOK
	}
	writeJSON(w, status, res)
}

func (h *healthDocumentHandler) patch(w http.ResponseWriter, r *http.Request) {
	ver, err := parseIfMatch(r)
	if err != nil {
		writeError(w, err)
		return
	}
	var req domain.UpdateHealthDocumentRequest
	rawFields, err := decodeJSONWithRawFields(r, &req)
	if err != nil {
		writeError(w, err)
		return
	}
	for field, clear := range map[string]*bool{
		"organization": &req.ClearOrganization,
		"note":         &req.ClearNote,
	} {
		if rawVal, ok := rawFields[field]; ok && bytes.Equal(bytes.TrimSpace(rawVal), []byte("null")) {
			*clear = true
		}
	}
	res, err := h.healthSvc.Update(r.Context(), memberFromCtx(r.Context()), r.PathValue("babyId"), r.PathValue("documentId"), req, ver)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *healthDocumentHandler) delete(w http.ResponseWriter, r *http.Request) {
	if err := h.healthSvc.Delete(r.Context(), memberFromCtx(r.Context()), r.PathValue("babyId"), r.PathValue("documentId")); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, domain.MessageResponse{Message: "健康档案已删除"})
}

func (h *healthDocumentHandler) sync(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit := 200
	if raw := strings.TrimSpace(q.Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil {
			limit = n
		}
	}
	res, err := h.healthSvc.Sync(r.Context(), memberFromCtx(r.Context()), r.PathValue("babyId"), q.Get("since"), q.Get("since_id"), limit)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
