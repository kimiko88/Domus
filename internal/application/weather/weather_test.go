package weather_test

import (
	"context"
	"testing"
	"time"

	"github.com/domus-hub/domus/internal/application/weather"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWeatherClient_FallbackAndLive(t *testing.T) {
	client := weather.NewClient()
	ctx := context.Background()

	report, err := client.FetchForecast(ctx, 45.4642, 9.1900) // Milan coordinates
	require.NoError(t, err)
	assert.NotEmpty(t, report.Hourly)
	assert.True(t, report.CurrentTemp > -40 && report.CurrentTemp < 60)
}

func TestSolarForecast_Computation(t *testing.T) {
	client := weather.NewClient()
	ctx := context.Background()

	report, err := client.FetchForecast(ctx, 45.4642, 9.1900)
	require.NoError(t, err)

	solar := weather.ComputeSolarForecast(report, 6.0, 30.0, 0.85)
	assert.Equal(t, 6.0, solar.InstalledKwPeak)
	assert.Equal(t, 30.0, solar.TiltDegrees)
	assert.True(t, solar.TodayTotalKwh >= 0)
	assert.True(t, solar.TomorrowTotalKwh >= 0)
	assert.NotEmpty(t, solar.Hourly)
}


func TestSolarForecast_ReportsProvenanceAndDoesNotConfuseSameDayNextMonth(t *testing.T) {
    now := time.Now().UTC()
    sameDayNextMonth := now.AddDate(0, 1, 0)
    report := &weather.WeatherReport{
        Source: "fallback_estimate",
        IsEstimate: true,
        Hourly: []weather.HourlyForecast{
            {Time:sameDayNextMonth,DirectRadiation:800},
            {Time:sameDayNextMonth.Add(24*time.Hour),DirectRadiation:700},
        },
    }
    forecast := weather.ComputeSolarForecast(report, 5, 30, 0.85)
    require.NotNil(t,forecast)
    assert.Equal(t,"fallback_estimate",forecast.Source)
    assert.True(t,forecast.IsEstimate)
    assert.Zero(t,forecast.TodayTotalKwh,"a forecast for the same day number in another month is not today's production")
    assert.Zero(t,forecast.TomorrowTotalKwh,"a forecast outside the next calendar day must not be added to tomorrow")
}

func TestSolarForecast_NilReport(t *testing.T) {
    assert.Nil(t,weather.ComputeSolarForecast(nil,5,30,0.85))
}
