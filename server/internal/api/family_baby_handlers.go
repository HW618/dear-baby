package api

import (
	"bytes"
	"net/http"

	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/HW618/dear-baby/server/internal/service"
)

type familyBabyHandler struct {
	familySvc *service.FamilyService
	babySvc   *service.BabyService
}

func registerFamilyAndBabyRoutes(mux *http.ServeMux, jwtSvc *service.JWTService, authSvc *service.AuthService, familySvc *service.FamilyService, babySvc *service.BabyService) {
	h := &familyBabyHandler{familySvc: familySvc, babySvc: babySvc}
	auth := func(fn func(http.ResponseWriter, *http.Request)) http.HandlerFunc {
		return requireMemberAuth(jwtSvc, authSvc, fn)
	}

	// Family & Members & Tags (12 ops)
	mux.HandleFunc("GET /api/v1/family", auth(h.getFamily))
	mux.HandleFunc("PATCH /api/v1/family", auth(h.patchFamily))
	mux.HandleFunc("POST /api/v1/family/purge", auth(h.postFamilyPurge))
	mux.HandleFunc("GET /api/v1/family/members", auth(h.getMembers))
	mux.HandleFunc("POST /api/v1/family/members", auth(h.postMembers))
	mux.HandleFunc("PATCH /api/v1/family/members/{memberId}", auth(h.patchMember))
	mux.HandleFunc("DELETE /api/v1/family/members/{memberId}", auth(h.deleteMember))
	mux.HandleFunc("POST /api/v1/family/members/{memberId}/invite-token", auth(h.postMemberInviteToken))
	mux.HandleFunc("POST /api/v1/family/members/{memberId}/reset-password", auth(h.postMemberResetPassword))
	mux.HandleFunc("GET /api/v1/family/tags", auth(h.getTags))
	mux.HandleFunc("POST /api/v1/family/tags", auth(h.postTags))
	mux.HandleFunc("DELETE /api/v1/family/tags/{tagId}", auth(h.deleteTag))

	// Babies (8 ops incl. M3 multi-baby)
	mux.HandleFunc("GET /api/v1/babies", auth(h.listBabies))
	mux.HandleFunc("POST /api/v1/babies", auth(h.createBaby))
	mux.HandleFunc("POST /api/v1/babies/{babyId}/set-default", auth(h.setDefaultBaby))
	mux.HandleFunc("DELETE /api/v1/babies/{babyId}", auth(h.archiveBaby))
	mux.HandleFunc("GET /api/v1/babies/{babyId}", auth(h.getBaby))
	mux.HandleFunc("PATCH /api/v1/babies/{babyId}", auth(h.patchBaby))
	mux.HandleFunc("POST /api/v1/babies/{babyId}/avatar/upload-url", auth(h.postAvatarUploadURL))
	mux.HandleFunc("PUT /api/v1/babies/{babyId}/avatar", auth(h.putAvatar))
}

func (h *familyBabyHandler) getFamily(w http.ResponseWriter, r *http.Request) {
	res, err := h.familySvc.GetFamily(r.Context(), memberFromCtx(r.Context()))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *familyBabyHandler) patchFamily(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name            *string `json:"name"`
		AllowMutualEdit *bool   `json:"allow_mutual_edit"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	res, err := h.familySvc.UpdateFamily(r.Context(), memberFromCtx(r.Context()), req.Name, req.AllowMutualEdit)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *familyBabyHandler) postFamilyPurge(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Password          string `json:"password"`
		ConfirmFamilyCode string `json:"confirm_family_code"`
		Ack               bool   `json:"ack"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	if err := h.familySvc.PurgeFamily(r.Context(), memberFromCtx(r.Context()), req.Password, req.ConfirmFamilyCode, req.Ack, extractClientIP(r)); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, domain.MessageResponse{Message: "家庭空间及全部关联数据已永久注销"})
}

func (h *familyBabyHandler) getMembers(w http.ResponseWriter, r *http.Request) {
	items, taken, presets, err := h.familySvc.ListMembers(r.Context(), memberFromCtx(r.Context()))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items":            items,
		"taken_usernames":  taken,
		"preset_usernames": presets,
	})
}

func (h *familyBabyHandler) postMembers(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username        string  `json:"username"`
		Role            string  `json:"role"`
		InitialPassword *string `json:"initial_password"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	member, invite, initPwd, err := h.familySvc.CreateMember(r.Context(), memberFromCtx(r.Context()), req.Username, req.Role, req.InitialPassword)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"member":           member,
		"invite":           invite,
		"initial_password": initPwd,
	})
}

func (h *familyBabyHandler) patchMember(w http.ResponseWriter, r *http.Request) {
	ver, err := parseIfMatch(r)
	if err != nil {
		writeError(w, err)
		return
	}
	var req struct {
		Role     *string `json:"role"`
		IsActive *bool   `json:"is_active"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	res, err := h.familySvc.UpdateMember(r.Context(), memberFromCtx(r.Context()), r.PathValue("memberId"), req.Role, req.IsActive, ver)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *familyBabyHandler) deleteMember(w http.ResponseWriter, r *http.Request) {
	if err := h.familySvc.DeleteMember(r.Context(), memberFromCtx(r.Context()), r.PathValue("memberId")); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, domain.MessageResponse{Message: "成员已移除或停用，历史记录已保留"})
}

func (h *familyBabyHandler) postMemberInviteToken(w http.ResponseWriter, r *http.Request) {
	res, err := h.familySvc.IssueMemberInviteToken(r.Context(), memberFromCtx(r.Context()), r.PathValue("memberId"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, res)
}

func (h *familyBabyHandler) postMemberResetPassword(w http.ResponseWriter, r *http.Request) {
	tempPwd, err := h.familySvc.ResetMemberPassword(r.Context(), memberFromCtx(r.Context()), r.PathValue("memberId"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"temp_password": tempPwd})
}

func (h *familyBabyHandler) getTags(w http.ResponseWriter, r *http.Request) {
	presets, custom, maxCnt, err := h.familySvc.GetTags(r.Context(), memberFromCtx(r.Context()))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"preset_tags":     presets,
		"custom_tags":     custom,
		"max_custom_tags": maxCnt,
	})
}

func (h *familyBabyHandler) postTags(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	tag, err := h.familySvc.CreateTag(r.Context(), memberFromCtx(r.Context()), req.Name)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, tag)
}

func (h *familyBabyHandler) deleteTag(w http.ResponseWriter, r *http.Request) {
	if err := h.familySvc.DeleteTag(r.Context(), memberFromCtx(r.Context()), r.PathValue("tagId")); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, domain.MessageResponse{Message: "标签已删除"})
}

func (h *familyBabyHandler) getBaby(w http.ResponseWriter, r *http.Request) {
	res, err := h.babySvc.GetBaby(r.Context(), memberFromCtx(r.Context()), r.PathValue("babyId"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *familyBabyHandler) patchBaby(w http.ResponseWriter, r *http.Request) {
	ver, err := parseIfMatch(r)
	if err != nil {
		writeError(w, err)
		return
	}
	var req domain.UpdateBabyRequest
	rawFields, err := decodeJSONWithRawFields(r, &req)
	if err != nil {
		writeError(w, err)
		return
	}
	for field, clear := range map[string]*bool{
		"full_name":         &req.ClearFullName,
		"expected_birthday": &req.ClearExpectedBirthday,
		"blood_type":        &req.ClearBloodType,
		"allergies":         &req.ClearAllergies,
		"birth_weight_kg":   &req.ClearBirthWeight,
		"birth_length_cm":   &req.ClearBirthLength,
		"feeding_mode":      &req.ClearFeedingMode,
		"note":              &req.ClearNote,
	} {
		if rawVal, ok := rawFields[field]; ok && bytes.Equal(bytes.TrimSpace(rawVal), []byte("null")) {
			*clear = true
		}
	}
	res, err := h.babySvc.UpdateBaby(r.Context(), memberFromCtx(r.Context()), r.PathValue("babyId"), req, ver)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *familyBabyHandler) postAvatarUploadURL(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ContentType string `json:"content_type"`
		SizeBytes   int64  `json:"size_bytes"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	u, key, exp, err := h.babySvc.RequestAvatarUploadURL(r.Context(), memberFromCtx(r.Context()), r.PathValue("babyId"), req.ContentType, req.SizeBytes)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"upload_url":         u,
		"object_key":         key,
		"expires_in_seconds": exp,
	})
}

func (h *familyBabyHandler) putAvatar(w http.ResponseWriter, r *http.Request) {
	var req struct {
		StorageObjectID *string `json:"storage_object_id"`
		// ObjectKey is the V1.2 presigned-upload fallback. V1.3 clients send storage_object_id.
		ObjectKey *string `json:"object_key"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	res, err := h.babySvc.BindAvatar(r.Context(), memberFromCtx(r.Context()), r.PathValue("babyId"), req.StorageObjectID, req.ObjectKey)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *familyBabyHandler) listBabies(w http.ResponseWriter, r *http.Request) {
	inc := r.URL.Query().Get("include_archived") == "true"
	items, err := h.babySvc.ListBabies(r.Context(), memberFromCtx(r.Context()), inc)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *familyBabyHandler) createBaby(w http.ResponseWriter, r *http.Request) {
	var req domain.CreateBabyRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	res, err := h.babySvc.CreateBaby(r.Context(), memberFromCtx(r.Context()), req)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, res)
}

func (h *familyBabyHandler) setDefaultBaby(w http.ResponseWriter, r *http.Request) {
	res, err := h.babySvc.SetDefaultBaby(r.Context(), memberFromCtx(r.Context()), r.PathValue("babyId"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *familyBabyHandler) archiveBaby(w http.ResponseWriter, r *http.Request) {
	if err := h.babySvc.ArchiveBaby(r.Context(), memberFromCtx(r.Context()), r.PathValue("babyId")); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, domain.MessageResponse{Message: "宝宝档案已归档"})
}
