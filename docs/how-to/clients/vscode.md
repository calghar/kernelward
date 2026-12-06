# Use kernelward from VS Code

Read [Connect an MCP client](README.md) first to choose stdio or HTTP.

GitHub Copilot in VS Code reads MCP servers from two files, both with a top-level `mcpServers` object:

- `.mcp.json` at the workspace root, to share the server with a team.
- `~/.copilot/mcp-config.json`, or `$COPILOT_HOME/mcp-config.json`, for every workspace.

The older `.vscode/mcp.json` file with a `servers` object belongs to the deprecated local harness, which VS Code plans to remove in February 2027.

## stdio

```json
{
  "mcpServers": {
    "kernelward": {
      "type": "stdio",
      "command": "kernelward",
      "args": ["serve", "--tetragon", "127.0.0.1:54321"],
      "tools": ["*"]
    }
  }
}
```

## HTTP

```json
{
  "mcpServers": {
    "kernelward": {
      "type": "http",
      "url": "https://kernelward.example.com/mcp",
      "headers": {
        "Authorization": "Bearer ${KERNELWARD_TOKEN}"
      },
      "tools": ["*"]
    }
  }
}
```

Use the braced `${KERNELWARD_TOKEN}` form. VS Code reads a bare `$NAME` as literal text. The variable must be set where VS Code runs, which for a remote or Dev Container session is the remote host.

## First call

Run **Chat: Open Customizations**, select **MCP Servers** and check that kernelward is listed. Then ask Copilot "Call tetragon_overview".

The [VS Code MCP configuration reference](https://code.visualstudio.com/docs/copilot/reference/mcp-configuration) covers the full format.
