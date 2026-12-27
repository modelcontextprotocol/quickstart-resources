package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	NWSAPIBase = "https://api.weather.gov"
	UserAgent  = "weather-app/1.0"
)

var httpClient = &http.Client{Timeout: 30 * time.Second}

type ForecastInput struct {
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

type AlertsInput struct {
	State string `json:"state"`
}

// The input schemas are written out because a jsonschema struct tag can only
// set a description, not limits such as minLength or minimum.
var forecastInputSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"latitude": map[string]any{
			"type": "number", "minimum": -90, "maximum": 90,
			"description": "Latitude of the location",
		},
		"longitude": map[string]any{
			"type": "number", "minimum": -180, "maximum": 180,
			"description": "Longitude of the location",
		},
	},
	"required": []string{"latitude", "longitude"},
}

var alertsInputSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"state": map[string]any{
			"type": "string", "minLength": 2, "maxLength": 2, "pattern": "^[A-Za-z]{2}$",
			"description": "Two-letter US state code (e.g. CA, NY)",
		},
	},
	"required": []string{"state"},
}

type PointsResponse struct {
	Properties struct {
		Forecast string `json:"forecast"`
	} `json:"properties"`
}

type ForecastResponse struct {
	Properties struct {
		Periods []ForecastPeriod `json:"periods"`
	} `json:"properties"`
}

type ForecastPeriod struct {
	Name             string `json:"name"`
	Temperature      int    `json:"temperature"`
	TemperatureUnit  string `json:"temperatureUnit"`
	WindSpeed        string `json:"windSpeed"`
	WindDirection    string `json:"windDirection"`
	DetailedForecast string `json:"detailedForecast"`
}

type AlertsResponse struct {
	Features []AlertFeature `json:"features"`
}

type AlertFeature struct {
	Properties AlertProperties `json:"properties"`
}

type AlertProperties struct {
	Event       string `json:"event"`
	AreaDesc    string `json:"areaDesc"`
	Severity    string `json:"severity"`
	Description string `json:"description"`
	Instruction string `json:"instruction"`
}

// Alerts is get_alerts' structured content. Revision 2026-07-28 allows a
// top-level array, but 2025-11-25 clients reject one, and the SDK does not yet
// convert it for them, so wrap the list.
type Alerts struct {
	Alerts []Alert `json:"alerts" jsonschema:"Active alerts, empty if there are none"`
}

// Alert is one element of Alerts.
type Alert struct {
	Event        string `json:"event" jsonschema:"The kind of weather event"`
	Area         string `json:"area" jsonschema:"The area the alert covers"`
	Severity     string `json:"severity" jsonschema:"How severe the event is"`
	Description  string `json:"description" jsonschema:"What is happening"`
	Instructions string `json:"instructions" jsonschema:"What people in the area should do"`
}

// Period is one element of Forecast's periods. ForecastPeriod above is the
// shape NWS sends; this is the shape the tool publishes, kept separate for the
// same reason Alert is separate from AlertProperties.
type Period struct {
	Name             string `json:"name"`
	Temperature      int    `json:"temperature"`
	TemperatureUnit  string `json:"temperature_unit"`
	WindSpeed        string `json:"wind_speed"`
	WindDirection    string `json:"wind_direction"`
	DetailedForecast string `json:"detailed_forecast"`
}

// Forecast is get_forecast's structured content.
type Forecast struct {
	Latitude  float64  `json:"latitude" jsonschema:"Latitude the forecast is for"`
	Longitude float64  `json:"longitude" jsonschema:"Longitude the forecast is for"`
	Periods   []Period `json:"periods" jsonschema:"The forecast periods, soonest first"`
}

func makeNWSRequest[T any](ctx context.Context, url string) (*T, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("User-Agent", UserAgent)
	req.Header.Set("Accept", "application/geo+json")

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to make request to %s: %w", url, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("HTTP error %d: %s", resp.StatusCode, string(body))
	}

	var result T
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("failed to decode response: %w", err)
	}

	return &result, nil
}

func formatAlert(alert Alert) string {
	return fmt.Sprintf(`Event: %s
Area: %s
Severity: %s
Description: %s
Instructions: %s`, alert.Event, alert.Area, alert.Severity, alert.Description, alert.Instructions)
}

func formatPeriod(period Period) string {
	return fmt.Sprintf(`%s:
Temperature: %d°%s
Wind: %s %s
Forecast: %s`, period.Name, period.Temperature, period.TemperatureUnit,
		period.WindSpeed, period.WindDirection, period.DetailedForecast)
}

func getForecast(ctx context.Context, req *mcp.CallToolRequest, input ForecastInput) (
	*mcp.CallToolResult, Forecast, error,
) {
	// The SDK sends an error's text to the client as is, so these messages are
	// written for the model to read and match the other four servers.
	pointsURL := fmt.Sprintf("%s/points/%.4f,%.4f", NWSAPIBase, input.Latitude, input.Longitude)
	pointsData, err := makeNWSRequest[PointsResponse](ctx, pointsURL)
	if err != nil || pointsData.Properties.Forecast == "" {
		return nil, Forecast{}, errors.New("Unable to fetch forecast data for this location.")
	}

	forecastData, err := makeNWSRequest[ForecastResponse](ctx, pointsData.Properties.Forecast)
	if err != nil {
		return nil, Forecast{}, errors.New("Unable to fetch detailed forecast.")
	}

	periods := forecastData.Properties.Periods
	if len(periods) == 0 {
		return nil, Forecast{}, errors.New("No forecast periods available.")
	}

	// Show next 5 periods
	periods = periods[:min(5, len(periods))]

	published := make([]Period, 0, len(periods))
	for _, period := range periods {
		published = append(published, Period{
			Name:             period.Name,
			Temperature:      period.Temperature,
			TemperatureUnit:  period.TemperatureUnit,
			WindSpeed:        period.WindSpeed,
			WindDirection:    period.WindDirection,
			DetailedForecast: period.DetailedForecast,
		})
	}

	forecast := Forecast{
		Latitude:  input.Latitude,
		Longitude: input.Longitude,
		Periods:   published,
	}

	var formatted []string
	for _, period := range published {
		formatted = append(formatted, formatPeriod(period))
	}
	result := &mcp.CallToolResult{
		Content: []mcp.Content{
			&mcp.TextContent{Text: strings.Join(formatted, "\n---\n")},
		},
	}

	return result, forecast, nil
}

func getAlerts(ctx context.Context, req *mcp.CallToolRequest, input AlertsInput) (
	*mcp.CallToolResult, Alerts, error,
) {
	// Build alerts URL
	stateCode := strings.ToUpper(input.State)
	alertsURL := fmt.Sprintf("%s/alerts/active/area/%s", NWSAPIBase, stateCode)

	alertsData, err := makeNWSRequest[AlertsResponse](ctx, alertsURL)
	if err != nil {
		return nil, Alerts{}, fmt.Errorf("Unable to fetch alerts for %s.", stateCode)
	}

	// No alerts is an empty list, not an error. make, not a nil slice, so it
	// marshals to [] rather than null.
	alerts := make([]Alert, 0, len(alertsData.Features))
	for _, feature := range alertsData.Features {
		props := feature.Properties
		alerts = append(alerts, Alert{
			Event:        cmp.Or(props.Event, "Unknown"),
			Area:         cmp.Or(props.AreaDesc, "Unknown"),
			Severity:     cmp.Or(props.Severity, "Unknown"),
			Description:  cmp.Or(props.Description, "No description available"),
			Instructions: cmp.Or(props.Instruction, "No specific instructions provided"),
		})
	}

	text := fmt.Sprintf("No active alerts for %s.", stateCode)
	if len(alerts) > 0 {
		var formatted []string
		for _, alert := range alerts {
			formatted = append(formatted, formatAlert(alert))
		}
		text = strings.Join(formatted, "\n---\n")
	}

	result := &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: text}},
	}

	return result, Alerts{Alerts: alerts}, nil
}

// weatherToolAnnotations returns hints for hosts: both tools only read data,
// and they read it from an outside service (the NWS API). Hints are not
// guarantees; a host decides how far to trust them.
func weatherToolAnnotations() *mcp.ToolAnnotations {
	destructive, openWorld := false, true
	return &mcp.ToolAnnotations{
		ReadOnlyHint:    true,
		DestructiveHint: &destructive,
		IdempotentHint:  true,
		OpenWorldHint:   &openWorld,
	}
}

func main() {
	// Create MCP server.
	//
	// Passing an empty Capabilities suppresses the SDK's historical default of
	// advertising {"logging":{}} — this server does no logging, and the logging
	// feature is deprecated as of 2026-07-28 (SEP-2577). The tools capability is
	// still inferred from the tools registered below.
	server := mcp.NewServer(&mcp.Implementation{
		Name:    "weather",
		Version: "1.0.0",
	}, &mcp.ServerOptions{
		Capabilities: &mcp.ServerCapabilities{},
	})

	// Add get_forecast tool
	mcp.AddTool(server, &mcp.Tool{
		Name:        "get_forecast",
		Title:       "Get Weather Forecast",
		Description: "Get weather forecast for a location.",
		InputSchema: forecastInputSchema,
		Annotations: weatherToolAnnotations(),
	}, getForecast)

	// Add get_alerts tool
	mcp.AddTool(server, &mcp.Tool{
		Name:        "get_alerts",
		Title:       "Get Weather Alerts",
		Description: "Get weather alerts for a US state.",
		InputSchema: alertsInputSchema,
		Annotations: weatherToolAnnotations(),
	}, getAlerts)

	// Run server on stdio transport
	if err := server.Run(context.Background(), &mcp.StdioTransport{}); err != nil {
		log.Fatal(err)
	}
}
