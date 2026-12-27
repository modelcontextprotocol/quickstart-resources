from typing import Annotated, Any

import httpx2
from mcp.server import MCPServer
from mcp.server.mcpserver.exceptions import ToolError
from mcp.types import CallToolResult, TextContent, ToolAnnotations
from pydantic import BaseModel, Field

# Initialize the MCP server. With `subscriptions=False` it doesn't claim to send
# list-change notifications, which it never does.
mcp = MCPServer("weather", version="1.0.0", subscriptions=False)

# Constants
NWS_API_BASE = "https://api.weather.gov"
USER_AGENT = "weather-app/1.0"

# Hints for hosts: both tools only read data, and they read it from an outside
# service (the NWS API). Hints are not guarantees; a host decides how far to
# trust them.
WEATHER_TOOL_ANNOTATIONS = ToolAnnotations(
    read_only_hint=True,
    destructive_hint=False,
    idempotent_hint=True,
    open_world_hint=True,
)


class Alert(BaseModel):
    """One active weather alert."""

    event: str = Field(description="The kind of weather event")
    area: str = Field(description="The area the alert covers")
    severity: str = Field(description="How severe the event is")
    description: str = Field(description="What is happening")
    instructions: str = Field(description="What people in the area should do")


# Revision 2026-07-28 allows a top-level array, but 2025-11-25 clients reject
# one, and the SDK does not yet convert it for them, so wrap the list.
class Alerts(BaseModel):
    """Active weather alerts for a US state."""

    alerts: list[Alert] = Field(description="Active alerts, empty if there are none")


class Period(BaseModel):
    """One period of a forecast."""

    name: str = Field(description="Label for the period, e.g. Tonight or Tuesday")
    temperature: int = Field(description="Forecast temperature")
    temperature_unit: str = Field(description="Unit of the temperature, F or C")
    wind_speed: str = Field(description="Wind speed, e.g. 10 to 15 mph")
    wind_direction: str = Field(description="Wind direction as a compass point")
    detailed_forecast: str = Field(description="Prose description of the period")


class Forecast(BaseModel):
    """The forecast for a location."""

    latitude: float = Field(description="Latitude the forecast is for")
    longitude: float = Field(description="Longitude the forecast is for")
    periods: list[Period] = Field(description="The forecast periods, soonest first")


async def make_nws_request(url: str) -> dict[str, Any] | None:
    """Make a request to the NWS API with proper error handling."""
    headers = {"User-Agent": USER_AGENT, "Accept": "application/geo+json"}
    async with httpx2.AsyncClient() as client:
        try:
            response = await client.get(url, headers=headers, timeout=30.0)
            response.raise_for_status()
            return response.json()
        except Exception:
            return None


def format_alert(alert: Alert) -> str:
    return "\n".join(
        [
            f"Event: {alert.event}",
            f"Area: {alert.area}",
            f"Severity: {alert.severity}",
            f"Description: {alert.description}",
            f"Instructions: {alert.instructions}",
        ]
    )


def format_period(period: Period) -> str:
    return "\n".join(
        [
            f"{period.name}:",
            f"Temperature: {period.temperature}°{period.temperature_unit}",
            f"Wind: {period.wind_speed} {period.wind_direction}",
            f"Forecast: {period.detailed_forecast}",
        ]
    )


# Returning a CallToolResult sends hand-formatted text alongside the structured
# content; returning the model alone would send its JSON as the text.
@mcp.tool(title="Get Weather Alerts", annotations=WEATHER_TOOL_ANNOTATIONS)
async def get_alerts(
    state: Annotated[
        str,
        Field(
            min_length=2,
            max_length=2,
            pattern=r"^[A-Za-z]{2}$",
            description="Two-letter US state code (e.g. CA, NY)",
        ),
    ],
) -> Annotated[CallToolResult, Alerts]:
    """Get weather alerts for a US state."""
    state_code = state.upper()
    url = f"{NWS_API_BASE}/alerts/active/area/{state_code}"
    data = await make_nws_request(url)

    if not data or "features" not in data:
        raise ToolError(f"Unable to fetch alerts for {state_code}.")

    # No alerts is an empty list, not an error.
    #
    # `or` rather than a `get` default: NWS sends these fields as explicit
    # nulls rather than omitting them, and a default only covers a missing key.
    alerts = Alerts(
        alerts=[
            Alert(
                event=props.get("event") or "Unknown",
                area=props.get("areaDesc") or "Unknown",
                severity=props.get("severity") or "Unknown",
                description=props.get("description") or "No description available",
                instructions=props.get("instruction") or "No specific instructions provided",
            )
            for props in (feature["properties"] for feature in data["features"])
        ]
    )

    if alerts.alerts:
        text = "\n---\n".join(format_alert(alert) for alert in alerts.alerts)
    else:
        text = f"No active alerts for {state_code}."
    return CallToolResult(
        content=[TextContent(type="text", text=text)],
        structured_content=alerts.model_dump(mode="json"),
    )


@mcp.tool(title="Get Weather Forecast", annotations=WEATHER_TOOL_ANNOTATIONS)
async def get_forecast(
    latitude: Annotated[float, Field(ge=-90, le=90, description="Latitude of the location")],
    longitude: Annotated[float, Field(ge=-180, le=180, description="Longitude of the location")],
) -> Annotated[CallToolResult, Forecast]:
    """Get weather forecast for a location."""
    # First get the forecast grid endpoint. NWS redirects coordinates with more
    # than 4 decimal places, so round them.
    points_url = f"{NWS_API_BASE}/points/{latitude:.4f},{longitude:.4f}"
    points_data = await make_nws_request(points_url)

    # Get the forecast URL from the points response
    forecast_url = (points_data or {}).get("properties", {}).get("forecast")
    if not forecast_url:
        raise ToolError("Unable to fetch forecast data for this location.")

    forecast_data = await make_nws_request(forecast_url)

    if not forecast_data:
        raise ToolError("Unable to fetch detailed forecast.")

    periods = forecast_data["properties"]["periods"][:5]  # Only show next 5 periods
    if not periods:
        raise ToolError("No forecast periods available.")

    forecast = Forecast(
        latitude=latitude,
        longitude=longitude,
        periods=[
            Period(
                name=period["name"],
                temperature=period["temperature"],
                temperature_unit=period["temperatureUnit"],
                wind_speed=period["windSpeed"],
                wind_direction=period["windDirection"],
                detailed_forecast=period["detailedForecast"],
            )
            for period in periods
        ],
    )

    return CallToolResult(
        content=[TextContent(type="text", text="\n---\n".join(format_period(period) for period in forecast.periods))],
        structured_content=forecast.model_dump(mode="json"),
    )


def main():
    # Initialize and run the server
    mcp.run(transport="stdio")


if __name__ == "__main__":
    main()
