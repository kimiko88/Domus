package handlers

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	apphome "github.com/domus-hub/domus/internal/application/homecare"
	domainhome "github.com/domus-hub/domus/internal/domain/homecare"
	"github.com/domus-hub/domus/internal/infrastructure/config"
	"github.com/domus-hub/domus/internal/infrastructure/sqlite"
	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"
)

func TestUpdateHomeDocumentPreservesOrReplacesAttachment(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(config.DatabaseConfig{
		Path: ":memory:", WALMode: false, BusyTimeoutMs: 1000, MaxOpenConns: 1,
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, sqlite.Migrate(ctx, db))

	service := apphome.NewService(sqlite.NewHomeCareRepository(db), nil)
	original := []byte("%PDF-1.7\\noriginal")
	originalHash := sha256.Sum256(original)
	document := &domainhome.Document{
		ID: "manual-update-handler", Title: "Manuale originale", Category: "manual",
		Filename: "manuale.pdf", ContentType: "application/pdf", SizeBytes: int64(len(original)),
		SHA256: hex.EncodeToString(originalHash[:]), Content: original, CreatedAt: time.Now().UTC(),
	}
	require.NoError(t, service.CreateDocument(ctx, document))
	handler := NewHomeCareHandler(service, nil)

	sendUpdate := func(fields map[string]string, replacement []byte) *httptest.ResponseRecorder {
		body := &bytes.Buffer{}
		writer := multipart.NewWriter(body)
		for key, value := range fields {
			require.NoError(t, writer.WriteField(key, value))
		}
		if replacement != nil {
			part, createErr := writer.CreateFormFile("file", "manuale-nuovo.pdf")
			require.NoError(t, createErr)
			_, writeErr := part.Write(replacement)
			require.NoError(t, writeErr)
		}
		require.NoError(t, writer.Close())
		request := httptest.NewRequest(http.MethodPut, "/api/v1/home-care/documents/"+document.ID, body)
		request.Header.Set("Content-Type", writer.FormDataContentType())
		routeContext := chi.NewRouteContext()
		routeContext.URLParams.Add("id", document.ID)
		request = request.WithContext(context.WithValue(request.Context(), chi.RouteCtxKey, routeContext))
		response := httptest.NewRecorder()
		handler.UpdateDocument(response, request)
		return response
	}

	metadataResponse := sendUpdate(map[string]string{
		"title": "Manuale rinominato", "category": "manual",
	}, nil)
	require.Equal(t, http.StatusOK, metadataResponse.Code)
	stored, err := service.GetDocument(ctx, document.ID)
	require.NoError(t, err)
	require.Equal(t, "Manuale rinominato", stored.Title)
	require.Equal(t, original, stored.Content, "metadata edits must not discard the current attachment")

	replacement := []byte("%PDF-1.7\\nreplacement")
	replacementResponse := sendUpdate(map[string]string{
		"title": "Manuale sostituito", "category": "manual",
	}, replacement)
	require.Equal(t, http.StatusOK, replacementResponse.Code)
	stored, err = service.GetDocument(ctx, document.ID)
	require.NoError(t, err)
	require.Equal(t, document.ID, stored.ID)
	require.Equal(t, "manuale-nuovo.pdf", stored.Filename)
	require.Equal(t, replacement, stored.Content)
}
