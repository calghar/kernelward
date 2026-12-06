# Use kernelward from Claude Desktop

Read [Connect an MCP client](README.md) first to choose stdio or HTTP.

Open Claude Desktop, go to **Settings > Developer** and select **Edit Config**. This opens `claude_desktop_config.json`:

- macOS: `~/Library/Application Support/Claude/claude_desktop_config.json`
- Windows: `%APPDATA%\Claude\claude_desktop_config.json`
- Linux: `~/.config/Claude/claude_desktop_config.json`

Restart Claude Desktop after each change.

## stdio

Use the absolute path of the binary, as the [MCP guide for Claude Desktop](https://modelcontextprotocol.io/docs/develop/connect-local-servers) advises.

```json
{
  "mcpServers": {
    "kernelward": {
      "command": "/usr/local/bin/kernelward",
      "args": ["serve", "--tetragon", "127.0.0.1:54321"]
    }
  }
}
```

## HTTP

The config file starts local commands. To reach an HTTP endpoint with a bearer token, start the [`mcp-remote`](https://www.npmjs.com/package/mcp-remote) bridge from it. The bridge runs as a local stdio server, needs Node.js, and forwards every request to the endpoint.

Write the header to a file that only you can read:

```bash
printf 'Authorization: Bearer %s\n' "$KERNELWARD_TOKEN" > ~/.kernelward-headers
chmod 0600 ~/.kernelward-headers
```

```json
{
  "mcpServers": {
    "kernelward": {
      "command": "npx",
      "args": [
        "-y", "mcp-remote", "https://kernelward.example.com/mcp",
        "--header-file", "/Users/<you>/.kernelward-headers"
      ]
    }
  }
}
```

The header file keeps the token out of the process list. For a plain `http://` URL, such as a port-forward, also add `--allow-http`.

## Logs

Claude Desktop writes the server's stderr to `mcp-server-kernelward.log` in its log folder: `~/Library/Logs/Claude` on macOS, `%APPDATA%\Claude\logs` on Windows. kernelward logs its startup line there, with the profile and the tool names.

## First call

Start a chat and ask "Call tetragon_overview". The answer lists each agent with its version and health, and the buffer size.
