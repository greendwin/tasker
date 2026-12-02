# Migration guide from mcp-tasker — design

Date: 2026-11-29
Status: approved
Size: small change (README only)

## Intent

The Go `tasker` and the Python `mcp-tasker` both install a command named `tasker`, so
whichever comes first on `PATH` silently hides the other. The Go tool is the successor
and keeps the name. Users coming from mcp-tasker need to know how to switch, and how to
keep using repositories that still hold a `.tasker/` tree until `tasker upgrade` exists.

## Approaches

1. **Swap now, keep the old tool runnable on demand** — uninstall mcp-tasker, Go owns
   `tasker`, the old tool runs through `uvx` (optionally via a `tasker-legacy` wrapper).
   **Picked:** the cutover happens today, nothing is installed globally for the old tool,
   and it works on Windows too.
2. Build migration (slice 9) first, then swap — one clean cutover, but the collision
   stays until the importer exists, and MCP is still missing either way.
3. Give the Go binary a temporary name — no disruption now, but a second rename later
   breaks whatever was written against the temporary name.

## Design

A new README section, **"Coming from mcp-tasker"**, right after "Installing":

1. Why both cannot coexist; uninstall the old one (`uv tool uninstall mcp-tasker` /
   `pipx uninstall mcp-tasker`); put Go's bin directory on `PATH`
   (`$(go env GOPATH)/bin`, `%USERPROFILE%\go\bin` on Windows).
2. Repositories with `.tasker/`: the Go tool does not read them; run the old tool with
   `uvx --from mcp-tasker==1.8.1 tasker …`, plus a `tasker-legacy` wrapper for sh and for
   Windows `.cmd`.
3. Agent configs: `.mcp.json` entries and `claude mcp add` lines that run `tasker mcp`
   must point at the legacy command — the Go tool has no MCP server yet.
4. Importing: `tasker upgrade` is planned, not built; nothing is converted meanwhile, so
   the old data stays intact.

## Non-goals

- A command-by-command mapping table.
- Making the Go tool detect `.tasker/` and point here (code change, separate request).
