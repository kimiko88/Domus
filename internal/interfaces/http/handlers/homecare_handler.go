// Package handlers exposes the household asset, maintenance and document APIs.
package handlers

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"path"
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

var (
	errHomeDocumentPDFTooLarge = errors.New("home document import: PDF exceeds 12 MiB")
	errHomeDocumentNotPDF      = errors.New("home document import: response is not a PDF")
)

type homeDocumentHTTPStatusError struct {
	statusCode int
}

func (e homeDocumentHTTPStatusError) Error() string {
	return fmt.Sprintf("home document import: remote server returned HTTP %d", e.statusCode)
}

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
	r.With(domusmw.RequireSettingsPermission()).Put("/documents/{id}", h.UpdateDocument)
	r.With(domusmw.RequireSettingsPermission()).Post("/documents/import-url", h.ImportDocumentFromURL)
	r.Get("/documents/{id}", h.GetDocument)
	r.Get("/documents/{id}/download", h.DownloadDocument)
	r.Get("/documents/{id}/preview", h.PreviewDocument)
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
		result, createErr := h.service.CreateTaskFromAnomaly(r.Context(), alert.ID, alert.Title, alert.Description, alert.Severity)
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

// UpdateDocument changes the document association and metadata. A replacement
// file is optional: omitting it preserves the existing stored bytes.
func (h *HomeCareHandler) UpdateDocument(w http.ResponseWriter, r *http.Request) {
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

	item := &domainhome.Document{
		ID: chi.URLParam(r, "id"),
		Title: strings.TrimSpace(r.FormValue("title")),
		Category: strings.TrimSpace(r.FormValue("category")),
		AssetID: strings.TrimSpace(r.FormValue("asset_id")),
		MaintenanceID: strings.TrimSpace(r.FormValue("maintenance_id")),
	}
	file, header, fileErr := r.FormFile("file")
	if fileErr == nil {
		defer file.Close()
		if header.Size <= 0 || header.Size > domainhome.MaxDocumentSize {
			writeError(w, http.StatusRequestEntityTooLarge, "UPLOAD_TOO_LARGE", "document must be between 1 byte and 12 MiB")
			return
		}
		payload, readErr := io.ReadAll(io.LimitReader(file, domainhome.MaxDocumentSize+1))
		if readErr != nil {
			writeError(w, http.StatusBadRequest, "UPLOAD_READ_FAILED", "unable to read uploaded document")
			return
		}
		if len(payload) == 0 || int64(len(payload)) > domainhome.MaxDocumentSize {
			writeError(w, http.StatusRequestEntityTooLarge, "UPLOAD_TOO_LARGE", "document exceeds the 12 MiB limit")
			return
		}
		filename := safeHomeFilename(header.Filename)
		contentType, ok := validateHomeDocumentContent(filename, payload)
		if !ok {
			writeError(w, http.StatusUnsupportedMediaType, "UNSUPPORTED_DOCUMENT_TYPE", "supported formats are PDF, JPG, PNG, WebP, TXT, DOCX and XLSX")
			return
		}
		sum := sha256.Sum256(payload)
		item.Filename = filename
		item.ContentType = contentType
		item.SizeBytes = int64(len(payload))
		item.SHA256 = hex.EncodeToString(sum[:])
		item.Content = payload
	} else if !errors.Is(fileErr, http.ErrMissingFile) {
		writeError(w, http.StatusBadRequest, "FILE_READ_FAILED", "unable to read replacement document")
		return
	}

	if err := h.service.UpdateDocument(r.Context(), item); err != nil {
		writeHomeCareValidationError(w, err)
		return
	}
	item.Content = nil
	writeJSON(w, http.StatusOK, item)
}

type importDocumentURLRequest struct {
	URL           string `json:"url"`
	Title         string `json:"title"`
	Category      string `json:"category"`
	AssetID       string `json:"asset_id"`
	MaintenanceID string `json:"maintenance_id"`
}

// ImportDocumentFromURL stores a verified remote PDF in the local document
// archive. The source URL is retained for provenance; the file itself remains
// available even when the vendor later removes or changes its link.
func (h *HomeCareHandler) ImportDocumentFromURL(w http.ResponseWriter, r *http.Request) {
	if !h.available(w) {
		return
	}
	var req importDocumentURLRequest
	if err := decodeHomeCareJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "invalid PDF import request")
		return
	}
	rawURL := strings.TrimSpace(req.URL)
	if rawURL == "" {
		writeError(w, http.StatusBadRequest, "PDF_URL_REQUIRED", "a public HTTPS PDF URL is required")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	content, finalURL, err := downloadPublicPDF(ctx, rawURL)
	if err != nil {
		writeError(w, http.StatusBadGateway, "PDF_DOWNLOAD_FAILED", homeDocumentImportFailureMessage(err))
		return
	}
	filename := safeHomeFilename(path.Base(finalURL.Path))
	if !strings.EqualFold(filepath.Ext(filename), ".pdf") {
		filename = "manuale.pdf"
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = strings.TrimSuffix(filename, filepath.Ext(filename))
	}
	category := strings.TrimSpace(req.Category)
	if category == "" {
		category = "manual"
	}
	sum := sha256.Sum256(content)
	item := &domainhome.Document{
		AssetID: strings.TrimSpace(req.AssetID),
		MaintenanceID: strings.TrimSpace(req.MaintenanceID),
		Title: title, Category: category, Filename: filename, ContentType: "application/pdf",
		SizeBytes: int64(len(content)), SHA256: hex.EncodeToString(sum[:]), Content: content,
		SourceURL: sanitizeHomeDocumentSourceURL(rawURL), CreatedAt: time.Now().UTC(),
	}
	if err := h.service.CreateDocument(r.Context(), item); err != nil {
		writeHomeCareValidationError(w, err)
		return
	}
	item.Content = nil
	writeJSON(w, http.StatusCreated, item)
}

func homeDocumentImportFailureMessage(err error) string {
	if errors.Is(err, errHomeDocumentPDFTooLarge) {
		return "Il PDF supera il limite di 12 MiB. Riduci il file oppure carica una versione più leggera."
	}
	if errors.Is(err, errHomeDocumentNotPDF) {
		return "Il link non restituisce un PDF diretto. Apri il manuale e copia il collegamento al file PDF, non l'indirizzo della pagina web."
	}
	var remoteStatus homeDocumentHTTPStatusError
	if errors.As(err, &remoteStatus) {
		switch remoteStatus.statusCode {
		case http.StatusUnauthorized, http.StatusForbidden:
			return fmt.Sprintf("Il server del produttore ha risposto HTTP %d: il download richiede un accesso o viene bloccato. Usa un link PDF pubblico, senza login.", remoteStatus.statusCode)
		case http.StatusNotFound, http.StatusGone:
			return fmt.Sprintf("Il server del produttore ha risposto HTTP %d: il PDF non è disponibile a questo indirizzo.", remoteStatus.statusCode)
		default:
			return fmt.Sprintf("Il server del manuale ha risposto HTTP %d. Verifica che il collegamento sia pubblico e punti direttamente al PDF.", remoteStatus.statusCode)
		}
	}
	message := strings.ToLower(err.Error())
	if strings.Contains(message, "must use https") ||
		strings.Contains(message, "non-standard https ports") ||
		strings.Contains(message, "credentials") ||
		strings.Contains(message, "local hostnames") ||
		strings.Contains(message, "non-public ip address") {
		return "Per sicurezza Domus importa solo PDF da indirizzi HTTPS pubblici sulla porta standard, senza credenziali incorporate e senza indirizzi locali."
	}
	return "Domus non riesce a raggiungere il PDF. Verifica che il link sia HTTPS pubblico, accessibile senza login e raggiungibile dall'hub (DNS e connessione Internet)."
}

func sanitizeHomeDocumentSourceURL(rawURL string) string {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return ""
	}
	parsed.User = nil
	parsed.Fragment = ""
	query := parsed.Query()
	for key := range query {
		normalized := strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(key, "-", "_"), ".", "_"))
		switch {
		case strings.Contains(normalized, "token"),
			strings.Contains(normalized, "secret"),
			strings.Contains(normalized, "signature"),
			strings.Contains(normalized, "credential"),
			strings.Contains(normalized, "password"),
			strings.Contains(normalized, "passwd"),
			strings.Contains(normalized, "authorization"),
			strings.Contains(normalized, "api_key"),
			strings.Contains(normalized, "apikey"),
			strings.Contains(normalized, "access_key"),
			strings.Contains(normalized, "auth_code"),
			normalized == "key",
			normalized == "auth",
			normalized == "code":
			query.Del(key)
		}
	}
	parsed.RawQuery = query.Encode()
	return parsed.String()
}

func downloadPublicPDF(ctx context.Context, rawURL string) ([]byte, *url.URL, error) {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return nil, nil, err
	}
	if _, err := lookupPublicDocumentIPs(ctx, parsed); err != nil {
		return nil, nil, err
	}
	transport := &http.Transport{
		Proxy: nil,
		DisableCompression: true,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(address)
			if err != nil || port != "443" {
				return nil, errors.New("home document import: only HTTPS port 443 is permitted")
			}
			target := &url.URL{Scheme: "https", Host: net.JoinHostPort(host, port)}
			ips, err := lookupPublicDocumentIPs(ctx, target)
			if err != nil {
				return nil, err
			}
			dialer := &net.Dialer{Timeout: 5 * time.Second, KeepAlive: 15 * time.Second}
			var lastErr error
			for _, ip := range ips {
				conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
				if dialErr == nil {
					return conn, nil
				}
				lastErr = dialErr
			}
			return nil, lastErr
		},
		TLSHandshakeTimeout: 5 * time.Second,
		ResponseHeaderTimeout: 10 * time.Second,
		DisableKeepAlives: true,
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 20 * time.Second}
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 3 {
			return errors.New("home document import: too many redirects")
		}
		_, err := lookupPublicDocumentIPs(req.Context(), req.URL)
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return nil, nil, err
	}
	request.Header.Set("Accept", "application/pdf, application/octet-stream;q=0.8")
	request.Header.Set("User-Agent", "Domus-Manual-Importer/1.0")
	response, err := client.Do(request)
	if err != nil {
		return nil, nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, nil, homeDocumentHTTPStatusError{statusCode: response.StatusCode}
	}
	if response.Request == nil || response.Request.URL == nil {
		return nil, nil, errors.New("home document import: final response URL is unavailable")
	}
	content, err := readAndValidateRemotePDF(response.Body, response.ContentLength)
	if err != nil {
		return nil, nil, err
	}
	return content, response.Request.URL, nil
}

func readAndValidateRemotePDF(body io.Reader, contentLength int64) ([]byte, error) {
	if contentLength > domainhome.MaxDocumentSize {
		return nil, errHomeDocumentPDFTooLarge
	}
	content, err := io.ReadAll(io.LimitReader(body, domainhome.MaxDocumentSize+1))
	if err != nil {
		return nil, err
	}
	if int64(len(content)) > domainhome.MaxDocumentSize {
		return nil, errHomeDocumentPDFTooLarge
	}
	if len(content) == 0 || !bytes.HasPrefix(content, []byte("%PDF-")) {
		return nil, errHomeDocumentNotPDF
	}
	return content, nil
}

func lookupPublicDocumentIPs(ctx context.Context, target *url.URL) ([]net.IP, error) {
	if target == nil || !strings.EqualFold(target.Scheme, "https") || target.User != nil || target.Hostname() == "" {
		return nil, errors.New("home document import: URL must use HTTPS and must not contain credentials")
	}
	if port := target.Port(); port != "" && port != "443" {
		return nil, errors.New("home document import: non-standard HTTPS ports are not allowed")
	}
	host := strings.TrimSuffix(strings.ToLower(target.Hostname()), ".")
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return nil, errors.New("home document import: local hostnames are not allowed")
	}
	var ips []net.IP
	if literal := net.ParseIP(host); literal != nil {
		ips = []net.IP{literal}
	} else {
		resolved, err := net.DefaultResolver.LookupIPAddr(ctx, host)
		if err != nil || len(resolved) == 0 {
			return nil, errors.New("home document import: host could not be resolved")
		}
		for _, item := range resolved {
			ips = append(ips, item.IP)
		}
	}
	for _, ip := range ips {
		if !isPublicDocumentIP(ip) {
			return nil, errors.New("home document import: host resolves to a non-public IP address")
		}
	}
	return ips, nil
}

func isPublicDocumentIP(ip net.IP) bool {
	if ip == nil || !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return false
	}
	// Reject transition, documentation, benchmarking and special-purpose
	// IPv6 ranges even when IsGlobalUnicast reports them as globally scoped.
	if ip.To4() == nil {
		for _, rawCIDR := range []string{
			"64:ff9b::/96", "64:ff9b:1::/48", "100::/64",
			"2001::/23", "2001:db8::/32", "2002::/16", "3fff::/20",
		} {
			_, block, err := net.ParseCIDR(rawCIDR)
			if err == nil && block.Contains(ip) {
				return false
			}
		}
		return true
	}
	v4 := ip.To4()
	if v4[0] == 0 || v4[0] == 10 || v4[0] == 127 || v4[0] >= 224 ||
		(v4[0] == 169 && v4[1] == 254) ||
		(v4[0] == 172 && v4[1] >= 16 && v4[1] <= 31) ||
		(v4[0] == 192 && v4[1] == 168) ||
		(v4[0] == 100 && v4[1] >= 64 && v4[1] <= 127) ||
		(v4[0] == 192 && v4[1] == 0 && v4[2] == 0) ||
		(v4[0] == 192 && v4[1] == 0 && v4[2] == 2) ||
		(v4[0] == 198 && (v4[1] == 18 || v4[1] == 19 || v4[1] == 51)) ||
		(v4[0] == 203 && v4[1] == 0 && v4[2] == 113) {
		return false
	}
	return true
}

func (h *HomeCareHandler) PreviewDocument(w http.ResponseWriter, r *http.Request) {
	if !h.available(w) {
		return
	}
	item, err := h.service.GetDocument(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeHomeCareError(w, err)
		return
	}
	if !homeDocumentCanPreview(item.ContentType) {
		writeError(w, http.StatusUnsupportedMediaType, "PREVIEW_UNSUPPORTED", "browser preview is available only for PDF, images and plain text documents")
		return
	}
	serveHomeDocumentPreview(w, r, item)
}

func serveHomeDocumentPreview(w http.ResponseWriter, r *http.Request, item *domainhome.Document) {
	w.Header().Set("Content-Type", item.ContentType)
	w.Header().Set("Content-Disposition", mimeInline(item.Filename))
	setHomeDocumentPreviewHeaders(w, item.ContentType)
	// ServeContent implements byte ranges (206/Content-Range), which lets native
	// mobile PDF viewers seek and progressively render larger documents.
	http.ServeContent(w, r, item.Filename, item.CreatedAt, bytes.NewReader(item.Content))
}

func setHomeDocumentPreviewHeaders(w http.ResponseWriter, contentType string) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Frame-Options", "SAMEORIGIN")
	mediaType, _, _ := mime.ParseMediaType(contentType)
	// iOS Safari and other native PDF viewers cannot render a PDF plugin inside
	// a CSP-sandboxed browsing context. Keep same-origin framing and nosniff,
	// but do not sandbox PDF responses.
	if !strings.EqualFold(mediaType, "application/pdf") {
		w.Header().Set("Content-Security-Policy", "sandbox")
	}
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
	// Apply the same format-aware security headers as preview. In particular,
	// CSP sandbox must not wrap native PDF handling on iOS Safari/PWA.
	setHomeDocumentPreviewHeaders(w, item.ContentType)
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

func homeDocumentCanPreview(contentType string) bool {
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return false
	}
	switch strings.ToLower(mediaType) {
	case "application/pdf", "image/jpeg", "image/png", "image/webp", "text/plain":
		return true
	default:
		return false
	}
}

func mimeAttachment(filename string) string {
	return mimeDocumentDisposition("attachment", filename)
}

func mimeInline(filename string) string {
	return mimeDocumentDisposition("inline", filename)
}

func mimeDocumentDisposition(disposition, filename string) string {
	// Apply the same path and control-character normalization used at upload time.
	filename = safeHomeFilename(filename)
	filename = strings.ReplaceAll(filename, "\\", "_")
	filename = strings.ReplaceAll(filename, "\r", "_")
	filename = strings.ReplaceAll(filename, "\n", "_")
	return mime.FormatMediaType(disposition, map[string]string{"filename": filename})
}
