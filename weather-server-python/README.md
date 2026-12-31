# A Simple MCP Weather Server written in Python

A minimal MCP server that exposes US weather data from the [National Weather Service API](https://www.weather.gov/documentation/services-web-api) as two tools:

- `get_forecast` – get the forecast for a location (takes `latitude` and `longitude`)
- `get_alerts` – get active weather alerts for a US state (takes a two-letter state code)

This example accompanies the [Build an MCP server](https://modelcontextprotocol.io/docs/develop/build-server) tutorial.

## Prerequisites

- Python 3.11+
- [uv](https://docs.astral.sh/uv/)

## Run the server

```bash
uv run weather.py
```

`uv run` creates the virtual environment and installs dependencies on first use.

The server communicates over stdio, so running it directly just waits for a client on stdin. To see it in action, launch it from one of the client examples in this repository, for example:

```bash
cd ../mcp-client-python
uv run client.py uv --directory ../weather-server-python run weather.py
```

## Connect to Claude Desktop

To use the server from Claude Desktop, add it to `claude_desktop_config.json` and restart Claude Desktop. The [Build an MCP server](https://modelcontextprotocol.io/docs/develop/build-server) tutorial shows where the file is on each platform.

```json
{
  "mcpServers": {
    "weather": {
      "command": "uv",
      "args": ["--directory", "/ABSOLUTE/PATH/TO/quickstart-resources/weather-server-python", "run", "weather.py"]
    }
  }
}
```

Replace `/ABSOLUTE/PATH/TO/quickstart-resources` with the absolute path to your clone of this repository. On Windows, write the path with double backslashes (`\\`) or forward slashes.

## Tool annotations

Both tools declare the same [annotations](https://modelcontextprotocol.io/specification/2026-07-28/schema#toolannotations): `readOnlyHint: true`, `destructiveHint: false`, `idempotentHint: true` and `openWorldHint: true`. They tell a host that the tools only read data, and that they read it from an outside service (the NWS API), so a host can, for example, run them without asking the user to confirm each call. Annotations are hints, not guarantees: a host should rely on them only for servers it trusts.

## Structured content

Both tools declare an output schema and return `structured_content`, and both return an object: `get_alerts` returns `{"alerts": [...]}`, with an empty list when there are none.

Each tool returns a `CallToolResult` annotated with its model, such as `Annotated[CallToolResult, Forecast]`, so that the text block carries the same formatted text as the other four servers. A tool that returns only the model gets that model's JSON as its text.

Revision `2026-07-28` is the first to allow a top-level array as the root of an output schema (see [Structured Content](https://modelcontextprotocol.io/specification/2026-07-28/server/tools#structured-content) in the spec), but `2025-11-25` and earlier require an object, and that is still the revision most clients negotiate. This SDK would cope with an array: from version 2.4.0 it wraps one as `{"result": [...]}` for a `2025-11-25` client. The Go, Rust and Ruby SDKs send it as written, which older clients reject, and the five examples should behave the same. So all five servers wrap the list in an object, and a `2025-11-25` client sees the same `get_alerts` as a `2026-07-28` one. They can return a bare array once every SDK converts it for older clients; see [#272](https://github.com/modelcontextprotocol/quickstart-resources/issues/272).

## Errors

A failed call returns an error result with the same message as the other four servers, such as `Unable to fetch alerts for ZZ.`. The SDK puts `Error executing tool get_alerts: ` in front of the message raised in a `ToolError`.

## Capabilities

The server has only tools, but `MCPServer` always advertises the `prompts` and `resources` capabilities as well, and has no option to turn them off, so a client that lists them gets empty lists. The other four servers advertise `tools` only. `subscriptions=False` keeps the server from claiming to send list-change notifications, which it never does.
