// Package handlers exposes the household asset, maintenance and document APIs.
package handlers

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	apphome "github.com/domus-hub/domus/internal/application/homecare"
	"github.com/domus-hub/domus/internal/application/anomaly"
	domainhome "github.com/domus-hub/domus/internal/domain/homecare"
	"github.com/go-chi/chi/v5"
	domusmw "github.com/domus-hub/domus/internal/interfaces/http/middleware"
)

const maxHomeCareJSONBody = 1 << 20

type HomeCareHandler struct {
	service   *apphome.Service
	anomalies *anomaly.Service
}

func NewHomeCareHandler(service *apphome.Service, anomalies *anomaly.Service) *HomeCareHandler {
	return &HomeCareHandler{service: service, anomalies: anomalies}
}

func (h *HomeCareHandler) RegisterRoutes(r chi.Router) {
	r.Get("/summary", h.Summary)
	r.Get("/assets", h.ListAssets)
	r.With(domusmw.RequireSettingsPermission()).Post("/assets", h.CreateAsset)
	r.Get("/assets/{id}", h.GetAsset)
	r.With(domusmw.RequireSettingsPermission()).Put("/assets/{id}", h.UpdateAsset)
	r.With(domusmw.RequireSettingsPermission()).Delete("/assets/{id}", h.DeleteAsset)

	r.Get("/maintenance", h.ListMaintenance)
	r.With(domusmw.RequireSettingsPermission()).Post("/maintenance", h.CreateMaintenance)
	r.Get("/maintenance/{id}", h.GetMaintenance)
	r.With(domusmw.RequireSettingsPermission()).Put("/maintenance/{id}", h.UpdateMaintenance)
	r.With(domusmw.RequireSettingsPermission()).Delete("/maintenance/{id}", h.DeleteMaintenance)
	r.With(domusmw.RequireSettingsPermission()).Post("/maintenance/{id}/task", h.CreateMaintenanceTask)
	r.With(domusmw.RequireSettingsPermission()).Post("/maintenance/{id}/appointment", h.CreateMaintenanceAppointment)
	r.With(domusmw.RequireSettingsPermission()).Post("/maintenance/{id}/shopping-item", h.CreateMaintenanceShoppingItem)
	r.With(domusmw.RequireSettingsPermission()).Post("/anomalies/{id}/task", h.CreateAnomalyTask)

	r.Get("/documents", h.ListDocuments)
	r.With(domusmw.RequireSettingsPermission()).Post("/documents", h.UploadDocument)
	r.Get("/documents/{id}", h.GetDocument)
	r.Get("/documents/{id}/download", h.DownloadDocument)
	r.With(domusmw.RequireSettingsPermission()).Delete("/documents/{id}", h.DeleteDocument)
}

func (h *HomeCareHandler) available(w http.ResponseWriter) bool {
	if h.service != nil {
		return true
	}
	writeError(w, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "home-care service not configured")
	return false
}

func (h *HomeCareHandler) Summary(w http.ResponseWriter, r *http.Request) {
	if !h.available(w) {
		return
	}
	assets, err := h.service.ListAssets(r.Context(), "")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "failed to list household assets")
		return
	}
	maintenance, err := h.service.ListMaintenance(r.Context(), "", "")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "failed to list maintenance records")
		return
	}
	documents, err := h.service.ListDocuments(r.Context(), "", "")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "failed to list household documents")
		return
	}
	now := time.Now().UTC()
	upcoming := 0
	overdue := 0
	open := 0
	warrantyExpired := 0
	warrantyDue30Days := 0
	for _, asset := range assets {
		if !asset.Active || asset.WarrantyUntil == nil {
			continue
		}
		if asset.WarrantyUntil.Before(now) {
			warrantyExpired++
		} else if asset.WarrantyUntil.Before(now.AddDate(0, 0, 30)) {
			warrantyDue30Days++
		}
	}
	for _, item := range maintenance {
		if item.Status != domainhome.MaintenancePlanned {
			continue
		}
		open++
		if item.DueAt == nil {
			continue
		}
		if item.DueAt.Before(now) {
			overdue++
		} else if item.DueAt.Before(now.AddDate(0, 0, 30)) {
			upcoming++
		}
	}
	activeAssets := 0
	for _, asset := range assets {
		if asset.Active {
			activeAssets++
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"assets_total": len(assets), "assets_active": activeAssets,
		"maintenance_open": open, "maintenance_overdue": overdue,
		"maintenance_due_30_days": upcoming, "documents_total": len(documents),
		"warranty_expired": warrantyExpired, "warranty_due_30_days": warrantyDue30Days,
		"generated_at": now,
	})
}

func (h *HomeCareHandler) ListAssets(w http.ResponseWriter, r *http.Request) {
	if !h.available(w) {
		return
	}
	items, err := h.service.ListAssets(r.Context(), r.URL.Query().Get("category"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "failed to list household assets")
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (h *HomeCareHandler) GetAsset(w http.ResponseWriter, r *http.Request) {
	if !h.available(w) {
		return
	}
	item, err := h.service.GetAsset(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeHomeCareError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *HomeCareHandler) CreateAsset(w http.ResponseWriter, r *http.Request) {
	if !h.available(w) {
		return
	}
	var item domainhome.Asset
	if err := decodeHomeCareJSON(w, r, &item); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "invalid asset payload")
		return
	}
	if err := h.service.CreateAsset(r.Context(), &item); err != nil {
		writeHomeCareValidationError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func (h *HomeCareHandler) UpdateAsset(w http.ResponseWriter, r *http.Request) {
	if !h.available(w) {
		return
	}
	var item domainhome.Asset
	if err := decodeHomeCareJSON(w, r, &item); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "invalid asset payload")
		return
	}
	item.ID = chi.URLParam(r, "id")
	if err := h.service.UpdateAsset(r.Context(), &item); err != nil {
		writeHomeCareValidationError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *HomeCareHandler) DeleteAsset(w http.ResponseWriter, r *http.Request) {
	if !h.available(w) {
		return
	}
	if err := h.service.DeleteAsset(r.Context(), chi.URLParam(r, "id")); err != nil {
		writeHomeCareError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *HomeCareHandler) ListMaintenance(w http.ResponseWriter, r *http.Request) {
	if !h.available(w) {
		return
	}
	items, err := h.service.ListMaintenance(r.Context(), r.URL.Query().Get("asset_id"), r.URL.Query().Get("status"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "failed to list maintenance records")
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (h *HomeCareHandler) GetMaintenance(w http.ResponseWriter, r *http.Request) {
	if !h.available(w) {
		return
	}
	item, err := h.service.GetMaintenance(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeHomeCareError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *HomeCareHandler) CreateMaintenance(w http.ResponseWriter, r *http.Request) {
	if !h.available(w) {
		return
	}
	var item domainhome.MaintenanceRecord
	if err := decodeHomeCareJSON(w, r, &item); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "invalid maintenance payload")
		return
	}
	if err := h.service.CreateMaintenance(r.Context(), &item); err != nil {
		writeHomeCareValidationError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func (h *HomeCareHandler) UpdateMaintenance(w http.ResponseWriter, r *http.Request) {
	if !h.available(w) {
		return
	}
	var item domainhome.MaintenanceRecord
	if err := decodeHomeCareJSON(w, r, &item); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "invalid maintenance payload")
		return
	}
	item.ID = chi.URLParam(r, "id")
	if err := h.service.UpdateMaintenance(r.Context(), &item); err != nil {
		writeHomeCareValidationError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *HomeCareHandler) DeleteMaintenance(w http.ResponseWriter, r *http.Request) {
	if !h.available(w) {
		return
	}
	if err := h.service.DeleteMaintenance(r.Context(), chi.URLParam(r, "id")); err != nil {
		writeHomeCareError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *HomeCareHandler) CreateMaintenanceTask(w http.ResponseWriter, r *http.Request) {
	if !h.available(w) {
		return
	}
	var req struct {
		AssignedUserID string `json:"assigned_user_id"`
	}
	if r.Body != nil && r.ContentLength != 0 {
		if err := decodeHomeCareJSON(w, r, &req); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, "INVALID_JSON", "invalid task payload")
			return
		}
	}
	result, err := h.service.CreateTaskForMaintenance(r.Context(), chi.URLParam(r, "id"), req.AssignedUserID)
	if err != nil {
		writeHomeCareError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// CreateAnomalyTask converts a persisted anomaly into one linked maintenance record
// and one ordinary household chore. The original anomaly is never silently discarded.
func (h *HomeCareHandler) CreateMaintenanceAppointment(w http.ResponseWriter, r *http.Request) {
	if !h.available(w) {
		return
	}
	result, err := h.service.CreateAppointmentForMaintenance(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeHomeCareError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *HomeCareHandler) CreateMaintenanceShoppingItem(w http.ResponseWriter, r *http.Request) {
	if !h.available(w) {
		return
	}
	result, err := h.service.CreateShoppingItemForMaintenance(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeHomeCareError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *HomeCareHandler) CreateAnomalyTask(w http.ResponseWriter, r *http.Request) {
	if !h.available(w) {
		return
	}
	if h.anomalies == nil {
		writeError(w, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "anomaly service not configured")
		return
	}
	id := chi.URLParam(r, "id")
	alerts, err := h.anomalies.ListAlerts(r.Context(), nil, 500)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "failed to load anomaly")
		return
	}
	for _, alert := range alerts {
		if alert.ID != id {
			continue
		}
		result, createErr := h.service.CreateTaskFromAnomaly(r.Context(), alert.ID, alert.Title, alert.Description, string(alert.Severity))
		if createErr != nil {
			writeHomeCareError(w, createErr)
			return
		}
		writeJSON(w, http.StatusCreated, result)
		return
	}
	writeError(w, http.StatusNotFound, "NOT_FOUND", "anomaly not found")
}

func (h *HomeCareHandler) ListDocuments(w http.ResponseWriter, r *http.Request) {
	if !h.available(w) {
		return
	}
	items, err := h.service.ListDocuments(r.Context(), r.URL.Query().Get("asset_id"), r.URL.Query().Get("maintenance_id"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "failed to list household documents")
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (h *HomeCareHandler) GetDocument(w http.ResponseWriter, r *http.Request) {
	if !h.available(w) {
		return
	}
	item, err := h.service.GetDocument(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeHomeCareError(w, err)
		return
	}
	item.Content = nil
	writeJSON(w, http.StatusOK, item)
}

func (h *HomeCareHandler) UploadDocument(w http.ResponseWriter, r *http.Request) {
	if !h.available(w) {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, domainhome.MaxDocumentSize+(1<<20))
	if err := r.ParseMultipartForm(domainhome.MaxDocumentSize); err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "UPLOAD_TOO_LARGE", "document exceeds the 12 MiB limit or has invalid multipart data")
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "FILE_REQUIRED", "multipart field 'file' is required")
		return
	}
	defer file.Close()
	if header.Size <= 0 || header.Size > domainhome.MaxDocumentSize {
		writeError(w, http.StatusRequestEntityTooLarge, "UPLOAD_TOO_LARGE", "document must be between 1 byte and 12 MiB")
		return
	}
	content, err := io.ReadAll(io.LimitReader(file, domainhome.MaxDocumentSize+1))
	if err != nil {
		writeError(w, http.StatusBadRequest, "UPLOAD_READ_FAILED", "unable to read uploaded document")
		return
	}
	if len(content) == 0 || int64(len(content)) > domainhome.MaxDocumentSize {
		writeError(w, http.StatusRequestEntityTooLarge, "UPLOAD_TOO_LARGE", "document exceeds the 12 MiB limit")
		return
	}
	filename := safeHomeFilename(header.Filename)
	contentType, ok := validateHomeDocumentContent(filename, content)
	if !ok {
		writeError(w, http.StatusUnsupportedMediaType, "UNSUPPORTED_DOCUMENT_TYPE", "supported formats are PDF, JPG, PNG, WebP, TXT, DOCX and XLSX")
		return
	}
	title := strings.TrimSpace(r.FormValue("title"))
	if title == "" {
		title = filename
	}
	sum := sha256.Sum256(content)
	item := &domainhome.Document{
		AssetID: strings.TrimSpace(r.FormValue("asset_id")),
		MaintenanceID: strings.TrimSpace(r.FormValue("maintenance_id")),
		Title: title, Category: strings.TrimSpace(r.FormValue("category")),
		Filename: filename, ContentType: contentType, SizeBytes: int64(len(content)),
		SHA256: hex.EncodeToString(sum[:]), Content: content, CreatedAt: time.Now().UTC(),
	}
	if item.Category == "" {
		item.Category = "other"
	}
	if err := h.service.CreateDocument(r.Context(), item); err != nil {
		writeHomeCareValidationError(w, err)
		return
	}
	item.Content = nil
	writeJSON(w, http.StatusCreated, item)
}

func (h *HomeCareHandler) DownloadDocument(w http.ResponseWriter, r *http.Request) {
	if !h.available(w) {
		return
	}
	item, err := h.service.GetDocument(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeHomeCareError(w, err)
		return
	}
	w.Header().Set("Content-Type", item.ContentType)
	w.Header().Set("Content-Length", fmt.Sprintf("%d", len(item.Content)))
	w.Header().Set("Content-Disposition", mimeAttachment(item.Filename))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Security-Policy", "sandbox")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(item.Content)
}

func (h *HomeCareHandler) DeleteDocument(w http.ResponseWriter, r *http.Request) {
	if !h.available(w) {
		return
	}
	if err := h.service.DeleteDocument(r.Context(), chi.URLParam(r, "id")); err != nil {
		writeHomeCareError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func decodeHomeCareJSON(w http.ResponseWriter, r *http.Request, target any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxHomeCareJSONBody)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	if decoder.Decode(&struct{}{}) != io.EOF {
		return errors.New("request must contain one JSON value")
	}
	return nil
}

func writeHomeCareValidationError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, domainhome.ErrInvalidAsset),
		errors.Is(err, domainhome.ErrInvalidMaintenance),
		errors.Is(err, domainhome.ErrInvalidDocument):
		writeError(w, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err.Error())
	default:
		writeHomeCareError(w, err)
	}
}

func writeHomeCareError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, domainhome.ErrAssetNotFound),
		errors.Is(err, domainhome.ErrMaintenanceNotFound),
		errors.Is(err, domainhome.ErrDocumentNotFound):
		writeError(w, http.StatusNotFound, "NOT_FOUND", err.Error())
	case errors.Is(err, apphome.ErrTaskServiceUnavailable),
		errors.Is(err, apphome.ErrCalendarServiceUnavailable),
		errors.Is(err, apphome.ErrShoppingServiceUnavailable):
		writeError(w, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", err.Error())
	case errors.Is(err, apphome.ErrAppointmentDateRequired), errors.Is(err, apphome.ErrPurchaseItemRequired):
		writeError(w, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err.Error())
	case errors.Is(err, apphome.ErrMaintenanceHasNoDueDate),
		errors.Is(err, domainhome.ErrMaintenanceTaskAlreadySet),
		errors.Is(err, domainhome.ErrAppointmentAlreadyLinked),
		errors.Is(err, domainhome.ErrShoppingItemAlreadyLinked):
		writeError(w, http.StatusConflict, "CONFLICT", err.Error())
	default:
		writeError(w, http.StatusInternalServerError, "HOME_CARE_ERROR", "household operation failed")
	}
}

func safeHomeFilename(filename string) string {
	filename = strings.ReplaceAll(filename, "\\", "/")
	filename = filepath.Base(filename)
	var b strings.Builder
	for _, r := range filename {
		if r < 32 || r == 127 || r == '/' || r == '\\' {
			continue
		}
		b.WriteRune(r)
	}
	result := strings.TrimSpace(b.String())
	if result == "" || result == "." {
		return "document"
	}
	if len(result) > 180 {
		ext := filepath.Ext(result)
		base := strings.TrimSuffix(result, ext)
		maxBase := 180 - len(ext)
		if maxBase <= 0 {
			result = "document"
		} else {
			base = base[:min(len(base), maxBase)]
			for len(base) > 0 && !utf8.ValidString(base) {
				base = base[:len(base)-1]
			}
			result = base + ext
		}
	}
	return result
}

func validateHomeDocumentContent(filename string, content []byte) (string, bool) {
	ext := strings.ToLower(filepath.Ext(filename))
	switch ext {
	case ".pdf":
		return "application/pdf", bytes.HasPrefix(content, []byte("%PDF-"))
	case ".jpg", ".jpeg":
		return "image/jpeg", len(content) >= 3 && content[0] == 0xff && content[1] == 0xd8 && content[2] == 0xff
	case ".png":
		return "image/png", bytes.HasPrefix(content, []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a})
	case ".webp":
		return "image/webp", len(content) >= 12 && string(content[:4]) == "RIFF" && string(content[8:12]) == "WEBP"
	case ".txt":
		return "text/plain; charset=utf-8", utf8.Valid(content) && !bytes.Contains(content, []byte{0})
	case ".docx", ".xlsx":
		if len(content) < 4 || !bytes.HasPrefix(content, []byte{'P', 'K', 3, 4}) {
			return "", false
		}
		reader, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
		if err != nil {
			return "", false
		}
		expected := "word/document.xml"
		mime := "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
		if ext == ".xlsx" {
			expected = "xl/workbook.xml"
			mime = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
		}
		for _, file := range reader.File {
			if file.Name == expected {
				return mime, true
			}
		}
	}
	return "", false
}

func mimeAttachment(filename string) string {
	// The filename is normalized and stripped of control characters before quoting.
	filename = strings.ReplaceAll(filename, "\\", "_")
	filename = strings.ReplaceAll(filename, "\r", "_")
	filename = strings.ReplaceAll(filename, "\n", "_")
	return mime.FormatMediaType("attachment", map[string]string{"filename": filename})
}
