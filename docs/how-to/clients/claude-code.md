# Use kernelward from Claude Code

Read [Connect an MCP client](README.md) first to choose stdio or HTTP.

## stdio

```bash
claude mcp add kernelward -- kernelward serve --tetragon 127.0.0.1:54321
claude mcp get kernelward
```

Everything after `--` is the command Claude Code runs. Drop `--tetragon` to use the local unix socket, or add `--profile cloud` for larger responses.

## HTTP

Add the server to `.mcp.json` at the project root, so the token stays in your environment:

```json
{
  "mcpServers": {
    "kernelward": {
      "type": "http",
      "url": "https://kernelward.example.com/mcp",
      "headers": {
        "Authorization": "Bearer ${KERNELWARD_TOKEN}"
      }
    }
  }
}
```

```bash
export KERNELWARD_TOKEN=<your token>
claude mcp get kernelward
```

Claude Code asks you to approve a project server the first time it starts in that folder.

The command form works too, but it writes the token into your Claude Code configuration:

```bash
claude mcp add --transport http kernelward https://kernelward.example.com/mcp \
  --header "Authorization: Bearer ${KERNELWARD_TOKEN}"
```

## First call

Start `claude` and ask "Call tetragon_overview". The answer lists each agent with its version and health, and the buffer size. If an agent line shows `error=`, see [troubleshooting](../troubleshooting.md).

The [Claude Code MCP documentation](https://code.claude.com/docs/en/mcp) covers scopes and approval.
