package handlers

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	domainhome "github.com/domus-hub/domus/internal/domain/homecare"
	"github.com/stretchr/testify/require"
)

func TestIsPublicDocumentIPRejectsLocalAndReservedNetworks(t *testing.T) {
	for _, raw := range []string{
		"0.0.0.1", "10.0.0.1", "100.64.0.1", "127.0.0.1",
		"169.254.1.1", "172.16.0.1", "192.168.1.1",
		"192.0.2.1", "198.18.0.1", "198.51.100.1",
		"203.0.113.1", "224.0.0.1", "255.255.255.255",
		"::1", "fc00::1", "fe80::1", "2001:db8::1",
	} {
		t.Run(raw, func(t *testing.T) {
			require.False(t, isPublicDocumentIP(net.ParseIP(raw)), "%s must not be used as a remote PDF source", raw)
		})
	}
	for _, raw := range []string{"1.1.1.1", "8.8.8.8", "2606:4700:4700::1111", "2001:4860:4860::8888"} {
		t.Run(raw, func(t *testing.T) {
			require.True(t, isPublicDocumentIP(net.ParseIP(raw)), "%s is a public unicast address", raw)
		})
	}
}

func TestSanitizeHomeDocumentSourceURLRemovesCredentialMaterial(t *testing.T) {
	safe := sanitizeHomeDocumentSourceURL("https://user:pass@example.com/manual.pdf?lang=it&X-Amz-Signature=secret&access_token=hidden#page=2")
	require.Equal(t, "https://example.com/manual.pdf?lang=it", safe)
	require.NotContains(t, safe, "secret")
	require.NotContains(t, safe, "hidden")
	require.NotContains(t, safe, "user")
}

func TestLookupPublicDocumentIPsRejectsUnsafeURLForms(t *testing.T) {
	for _, raw := range []string{
		"http://8.8.8.8/manual.pdf",
		"https://127.0.0.1/manual.pdf",
		"https://192.168.1.10/manual.pdf",
		"https://[::1]/manual.pdf",
		"https://user:secret@8.8.8.8/manual.pdf",
		"https://8.8.8.8:8443/manual.pdf",
		"https://nas.local/manual.pdf",
		"https://printer.internal/manual.pdf",
	} {
		t.Run(raw, func(t *testing.T) {
			target, err := url.Parse(raw)
			require.NoError(t, err)
			_, err = lookupPublicDocumentIPs(context.Background(), target)
			require.Error(t, err, "unsafe source URL must fail closed")
		})
	}
}


func TestHomeDocumentImportFailureMessageIsActionable(t *testing.T) {
	require.Contains(t, homeDocumentImportFailureMessage(errHomeDocumentPDFTooLarge), "12 MiB")
	require.Contains(t, homeDocumentImportFailureMessage(errHomeDocumentNotPDF), "PDF diretto")
	require.Contains(t, homeDocumentImportFailureMessage(homeDocumentHTTPStatusError{statusCode: http.StatusForbidden}), "HTTP 403")
	require.Contains(t, homeDocumentImportFailureMessage(errors.New("lookup example.invalid: no such host")), "DNS")
}


func TestReadAndValidateRemotePDFAcceptsExactly12MiB(t *testing.T) {
	content := make([]byte, domainhome.MaxDocumentSize)
	copy(content, []byte("%PDF-1.7\n"))
	got, err := readAndValidateRemotePDF(bytes.NewReader(content), int64(len(content)))
	require.NoError(t, err)
	require.Len(t, got, domainhome.MaxDocumentSize)
}

func TestReadAndValidateRemotePDFRejectsMoreThan12MiB(t *testing.T) {
	content := make([]byte, domainhome.MaxDocumentSize+1)
	copy(content, []byte("%PDF-1.7\n"))
	_, err := readAndValidateRemotePDF(bytes.NewReader(content), int64(len(content)))
	require.ErrorIs(t, err, errHomeDocumentPDFTooLarge)
}


func TestHomeDocumentPreviewAllowsOnlySafeBrowserFormats(t *testing.T) {
	for _, contentType := range []string{
		"application/pdf",
		"image/jpeg",
		"image/png",
		"image/webp",
		"text/plain; charset=utf-8",
	} {
		t.Run(contentType, func(t *testing.T) {
			require.True(t, homeDocumentCanPreview(contentType))
		})
	}

	for _, contentType := range []string{
		"application/vnd.openxmlformats-officedocument.wordprocessingml.document",
		"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
		"text/html",
		"application/octet-stream",
		"",
		"invalid content type",
	} {
		t.Run(contentType, func(t *testing.T) {
			require.False(t, homeDocumentCanPreview(contentType))
		})
	}
}

func TestHomeDocumentPDFPreviewSupportsByteRanges(t *testing.T) {
	payload := []byte("%PDF-1.7\\nmanuale di prova")
	request := httptest.NewRequest(http.MethodGet, "/preview", nil)
	request.Header.Set("Range", "bytes=0-7")
	response := httptest.NewRecorder()
	item := &domainhome.Document{
		Filename: "manuale.pdf", ContentType: "application/pdf",
		Content: payload, CreatedAt: time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC),
	}

	serveHomeDocumentPreview(response, request, item)

	require.Equal(t, http.StatusPartialContent, response.Code)
	require.Equal(t, "bytes 0-7/"+fmt.Sprint(len(payload)), response.Header().Get("Content-Range"))
	require.Equal(t, payload[:8], response.Body.Bytes())
	require.Empty(t, response.Header().Get("Content-Security-Policy"))
	require.Equal(t, "nosniff", response.Header().Get("X-Content-Type-Options"))
}

func TestHomeDocumentPreviewHeadersAllowNativePDFViewerButSandboxOtherFormats(t *testing.T) {
	pdf := httptest.NewRecorder()
	setHomeDocumentPreviewHeaders(pdf, "application/pdf")
	require.Empty(t, pdf.Header().Get("Content-Security-Policy"))
	require.Equal(t, "nosniff", pdf.Header().Get("X-Content-Type-Options"))
	require.Equal(t, "private, no-store", pdf.Header().Get("Cache-Control"))
	require.Equal(t, "SAMEORIGIN", pdf.Header().Get("X-Frame-Options"))

	image := httptest.NewRecorder()
	setHomeDocumentPreviewHeaders(image, "image/png")
	require.Equal(t, "sandbox", image.Header().Get("Content-Security-Policy"))
	require.Equal(t, "nosniff", image.Header().Get("X-Content-Type-Options"))
}

func TestHomeDocumentInlineDispositionUsesSanitizedFilename(t *testing.T) {
	require.Equal(t, "inline; filename=manuale.pdf", mimeInline("manuale.pdf"))
	require.Equal(t, "inline; filename=manuale.pdf", mimeInline("../manuale.pdf"))
}
