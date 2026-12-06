# Use kernelward with a local model in LM Studio

Read [Connect an MCP client](README.md) first to choose stdio or HTTP.

LM Studio 0.3.17 and later act as an MCP host for local models. A local model reaches MCP only through function calling, so it sees the kernelward tools and nothing else. kernelward exposes tools only, which fits this case.

## Configure

In LM Studio, open the **Program** tab in the right sidebar and select **Install > Edit mcp.json**. The file uses the same `mcpServers` format as Cursor.

stdio:

```json
{
  "mcpServers": {
    "kernelward": {
      "command": "/usr/local/bin/kernelward",
      "args": ["serve", "--tetragon", "127.0.0.1:54321", "--profile", "local"]
    }
  }
}
```

HTTP:

```json
{
  "mcpServers": {
    "kernelward": {
      "url": "https://kernelward.example.com/mcp",
      "headers": {
        "Authorization": "Bearer <your token>"
      }
    }
  }
}
```

The LM Studio documentation shows the token written into the file. Keep `mcp.json` readable by your user only.

## Keep responses small

A local model often has an 8k or smaller context. The `local` profile is built for it:

- Each response stays under 2000 tokens, and a call defaults to 1200.
- Searches return 10 rows by default and cover the last 15 minutes.
- `list_tracing_policies` is left out, so the tool list is shorter.

For an HTTP server shared with cloud models, set `context.profile: local` on a second deployment, or ask the model to pass a small `max_tokens`.

Ask the model to start with `tetragon_overview`, then narrow with `search_events` filters such as `namespace` and `since`.
