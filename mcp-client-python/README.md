# An LLM-Powered Chatbot MCP Client written in Python

An interactive chatbot MCP client: it launches an MCP server over stdio, lists its tools, and hands them to Claude, which can call them while answering your questions.

This example accompanies the [Build an MCP client](https://modelcontextprotocol.io/docs/develop/build-client) tutorial.

## Prerequisites

- Python 3.10+
- [uv](https://docs.astral.sh/uv/)
- An [Anthropic API key](https://console.anthropic.com/) (optional — see below)

## Setup

Put your API key in a `.env` file (or export `ANTHROPIC_API_KEY` in your shell):

```bash
cp .env.example .env
# then edit .env and add your key
```

## Run the client

Pass the command that starts the server, and its arguments:

```bash
uv run client.py uv --directory ../weather-server-python run weather.py
```

or, against the TypeScript server (build it first — see its README):

```bash
uv run client.py node ../weather-server-typescript/build/index.js
```

Type a question (for example, "What's the weather in Sacramento?") and Claude answers using the server's tools. The client keeps the conversation for the whole session, so a follow-up such as "And the alerts for that state?" works. Type `clear` to start a new conversation, or `quit` (or press Ctrl-D) to exit and shut the server down cleanly. Ctrl-C stops the client at once.

Without an `ANTHROPIC_API_KEY`, the client still connects, prints the server's tools, and exits — useful for verifying the MCP wiring without credentials.

## Protocol negotiation

`Client(server_params, mode="auto")` launches the server from its `StdioServerParameters`, then probes `server/discover` for `2026-07-28` and falls back to the `2025-11-25` `initialize` handshake. `auto` is the SDK's default; the client passes it anyway, so the choice is visible. `client.protocol_version` reports which revision you got. See [Protocol versions](https://py.sdk.modelcontextprotocol.io/v2/protocol-versions/).

## Structured content

`call_tool` validates every result against the tool's declared output schema, so the spec's client-side SHOULD needs no code here.

The two channels go to different readers: `content` is forwarded to the model, while `structured_content` is used as data — when a tool returns an array, the client counts its items rather than re-reading the prose. See [Structured Content](https://modelcontextprotocol.io/specification/2026-07-28/server/tools#structured-content).

Before a tool result goes to the model, the client converts it to the Messages API's block types. Text stays text, a PNG, JPEG, GIF or WebP image becomes an image block, and a text resource becomes its text. Anything else, such as audio, becomes a placeholder like `[unsupported result type: audio]`, so the model knows something was there. Empty text is dropped, because the Messages API rejects empty text blocks. A result with structured content and no text is sent as its JSON. A call the server rejects goes back to the model as a failed tool result, so it can correct itself, rather than ending the query.

Every request sends the same short system prompt. When a reply stops early, the client says so: `[Reply cut off at the max_tokens limit]` when it ran out of tokens, and `[The model declined to answer; the query is not kept in history]` when the model refused. A reply that was cut off, refused, empty or stopped at the tool-turn limit is not added to the history, and a query that fails with an error is dropped from it, so the next request stays valid.
