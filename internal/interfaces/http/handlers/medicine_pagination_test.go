package handlers_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	appMed "github.com/domus-hub/domus/internal/application/medicine"
	domainMed "github.com/domus-hub/domus/internal/domain/medicine"
	"github.com/stretchr/testify/require"
)

func TestMedicineHandler_PaginationAndSummary(t *testing.T) {
	router, service := setupMedicineHandlerTest(t)
	ctx := context.Background()
	future := time.Now().UTC().AddDate(0, 0, 60).Format("2006-01-02")
	past := time.Now().UTC().AddDate(0, 0, -3).Format("2006-01-02")

	for i := 1; i <= 11; i++ {
		expiry := future
		if i == 1 { expiry = past }
		_, err := service.CreateMedicine(ctx, appMed.CreateMedicineRequest{
			Name: fmt.Sprintf("Farmaco %02d", i),
			ExpirationDate: expiry,
			PaoDays: 0,
			Location: domainMed.LocationBathroomCabinet,
			RequiresColdChain: i == 2,
			Quantity: 10,
			Unit: domainMed.UnitTablets,
			MinThreshold: 0,
		})
		require.NoError(t, err)
	}

	req := httptest.NewRequest(http.MethodGet, "/medicines?page=1&page_size=10", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	var page struct {
		Items []domainMed.Medicine `json:"items"`
		Total int `json:"total"`
		Page int `json:"page"`
		PageSize int `json:"page_size"`
		TotalPages int `json:"total_pages"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &page))
	require.Len(t, page.Items, 10)
	require.Equal(t, 11, page.Total)
	require.Equal(t, 1, page.Page)
	require.Equal(t, 10, page.PageSize)
	require.Equal(t, 2, page.TotalPages)

	req = httptest.NewRequest(http.MethodGet, "/medicines?page=2&page_size=10&q=Farmaco", nil)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &page))
	require.Len(t, page.Items, 1)
	require.Equal(t, 11, page.Total)

	req = httptest.NewRequest(http.MethodGet, "/medicines?page=1&page_size=25&q=Farmaco+11", nil)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &page))
	require.Len(t, page.Items, 1)
	require.Equal(t, "Farmaco 11", page.Items[0].Name)
	require.Equal(t, 1, page.Total)

	req = httptest.NewRequest(http.MethodGet, "/medicines/summary", nil)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	var summary domainMed.Stats
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &summary))
	require.Equal(t, 11, summary.Total)
	require.Equal(t, 1, summary.Expired)
	require.Equal(t, 1, summary.ColdChain)

	req = httptest.NewRequest(http.MethodGet, "/medicines?page=1&page_size=20", nil)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusBadRequest, rec.Code)
}
