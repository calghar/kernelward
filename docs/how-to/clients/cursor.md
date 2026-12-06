# Use kernelward from Cursor

Read [Connect an MCP client](README.md) first to choose stdio or HTTP.

Cursor reads `mcp.json` from `.cursor/mcp.json` in a project, or from `~/.cursor/mcp.json` for every project.

## stdio

```json
{
  "mcpServers": {
    "kernelward": {
      "type": "stdio",
      "command": "kernelward",
      "args": ["serve", "--tetragon", "127.0.0.1:54321"]
    }
  }
}
```

The `command` must be on your `PATH`, or an absolute path.

## HTTP

```json
{
  "mcpServers": {
    "kernelward": {
      "url": "https://kernelward.example.com/mcp",
      "headers": {
        "Authorization": "Bearer ${env:KERNELWARD_TOKEN}"
      }
    }
  }
}
```

Cursor resolves `${env:KERNELWARD_TOKEN}` from the environment it was started in, so set the variable in your shell profile.

## First call

Open the agent chat and ask "Call tetragon_overview". The answer lists each agent with its version and health, and the buffer size.

The [Cursor MCP documentation](https://cursor.com/docs/context/mcp) covers the full file format.
