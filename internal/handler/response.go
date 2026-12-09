package handler

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"portfolio-brian-backend/internal/service"
)

const (
	defaultPageLimit      = 50
	maxPageLimit          = 100
	maxJSONBodyBytes      = 64 << 10 // 64 KiB
	multipartOverheadSize = 256 << 10
	maxImageMultipartBody = service.MaxImageSizeBytes + multipartOverheadSize
)

type listMeta struct {
	Page   int `json:"page,omitempty"`
	Limit  int `json:"limit"`
	Offset int `json:"offset"`
	Total  int `json:"total"`
}

func writeJSON(w http.ResponseWriter, statusCode int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(statusCode)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeJSONError(w http.ResponseWriter, statusCode int, message string) {
	writeJSON(w, statusCode, struct {
		Error string `json:"error"`
	}{
		Error: message,
	})
}

func writeDataJSON(w http.ResponseWriter, statusCode int, data any) {
	writeJSON(w, statusCode, struct {
		Data any `json:"data"`
	}{
		Data: data,
	})
}

func writeListJSON(w http.ResponseWriter, data any, limit, offset, total int) {
	writeJSON(w, http.StatusOK, struct {
		Data any      `json:"data"`
		Meta listMeta `json:"meta"`
	}{
		Data: data,
		Meta: listMeta{
			Limit:  limit,
			Offset: offset,
			Total:  total,
		},
	})
}

func writePagedListJSON(w http.ResponseWriter, data any, page, limit, offset, total int) {
	writeJSON(w, http.StatusOK, struct {
		Data any      `json:"data"`
		Meta listMeta `json:"meta"`
	}{
		Data: data,
		Meta: listMeta{
			Page:   page,
			Limit:  limit,
			Offset: offset,
			Total:  total,
		},
	})
}

func decodeStrictJSON(w http.ResponseWriter, r *http.Request, maxBytes int64, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)

	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "request body too large")
			return false
		}
		writeJSONError(w, http.StatusBadRequest, "invalid request body")
		return false
	}

	if err := dec.Decode(&struct{}{}); err != io.EOF {
		writeJSONError(w, http.StatusBadRequest, "invalid request body")
		return false
	}

	return true
}

func parsePagination(r *http.Request) (int, int) {
	q := r.URL.Query()

	limit := defaultPageLimit
	if raw := strings.TrimSpace(q.Get("limit")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 {
			limit = v
		}
	}
	if limit > maxPageLimit {
		limit = maxPageLimit
	}

	offset := 0
	if raw := strings.TrimSpace(q.Get("offset")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v >= 0 {
			offset = v
		}
	}

	return limit, offset
}

func parsePagePagination(r *http.Request) (limit, offset, page int) {
	limit, offset = parsePagination(r)

	rawPage := strings.TrimSpace(r.URL.Query().Get("page"))
	if rawPage != "" {
		if p, err := strconv.Atoi(rawPage); err == nil && p >= 1 {
			page = p
			offset = (p - 1) * limit
			return limit, offset, page
		}
	}

	page = (offset / limit) + 1
	return limit, offset, page
}

func writeServiceError(w http.ResponseWriter, r *http.Request, logger *slog.Logger, err error) {
	var valErr service.ValidationError
	var conflictErr service.ConflictError
	switch {
	case errors.As(err, &valErr):
		writeJSONError(w, http.StatusBadRequest, valErr.Message)
	case errors.Is(err, service.ErrInvalidImage), errors.Is(err, service.ErrInvalidVideo):
		writeJSONError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, service.ErrInvalidMediaType):
		writeJSONError(w, http.StatusUnsupportedMediaType, err.Error())
	case errors.Is(err, service.ErrMediaTooLarge), errors.Is(err, service.ErrVideoTooLarge):
		writeJSONError(w, http.StatusRequestEntityTooLarge, err.Error())
	case errors.Is(err, service.ErrSessionInvalid), errors.Is(err, service.ErrAccountDisabled), errors.Is(err, service.ErrInvalidToken):
		writeJSONError(w, http.StatusUnauthorized, err.Error())
	case errors.Is(err, service.ErrForbidden),
		errors.Is(err, service.ErrShareLinkInactive),
		errors.Is(err, service.ErrShareLinkExpired),
		errors.Is(err, service.ErrIPBlocked),
		errors.Is(err, service.ErrIPExpired),
		errors.Is(err, service.ErrStrictIPPolicy):
		writeJSONError(w, http.StatusForbidden, err.Error())
	case errors.As(err, &conflictErr):
		writeJSONError(w, http.StatusConflict, conflictErr.Message)
	case errors.Is(err, service.ErrConflict):
		writeJSONError(w, http.StatusConflict, err.Error())
	case errors.Is(err, service.ErrNotFound):
		writeJSONError(w, http.StatusNotFound, "resource not found")
	default:
		if logger != nil {
			logger.ErrorContext(r.Context(), "request failed", "method", r.Method, "path", r.URL.Path, "error", err)
		}
		writeJSONError(w, http.StatusInternalServerError, "internal server error")
	}
}

func optionalFormString(r *http.Request, field string) *string {
	if _, exists := r.MultipartForm.Value[field]; !exists {
		return nil
	}
	v := r.FormValue(field)
	return &v
}

func optionalFormBool(r *http.Request, field string) (*bool, error) {
	if _, exists := r.MultipartForm.Value[field]; !exists {
		return nil, nil
	}
	raw := strings.TrimSpace(r.FormValue(field))
	if raw == "" {
		return nil, nil
	}
	b, err := strconv.ParseBool(raw)
	if err != nil {
		return nil, service.ValidationError{Message: field + " must be a boolean"}
	}
	return &b, nil
}

func optionalFormInt(r *http.Request, field string, fallback int) (int, error) {
	raw := strings.TrimSpace(r.FormValue(field))
	if raw == "" {
		return fallback, nil
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return 0, service.ValidationError{Message: field + " must be an integer"}
	}
	return v, nil
}

func extractMultipartImage(r *http.Request, fieldNames ...string) (*service.ImageUpload, func(), error) {
	for _, field := range fieldNames {
		file, header, err := r.FormFile(field)
		if err == nil {
			closer := func() { _ = file.Close() }
			return &service.ImageUpload{
				Reader:      file,
				Filename:    header.Filename,
				ContentType: header.Header.Get("Content-Type"),
			}, closer, nil
		}
		if !errors.Is(err, http.ErrMissingFile) {
			return nil, nil, service.ValidationError{Message: "invalid image upload field"}
		}
	}
	return nil, nil, nil
}

func isMultipartRequest(r *http.Request) bool {
	ct := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))
	return strings.HasPrefix(ct, "multipart/form-data")
}
