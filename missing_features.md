# Missing features

Tools the copied skills name that our servers do not have yet. Until one is built,
`just lint-skills <category>` reports it as missing from the `-ro` server.

## zabbix

### `graph_render`

Draws a Zabbix graph as an image.

- Used by: `zabbix-graph`, `zabbix-investigate`, `zabbix-postmortem`, `zabbix-mcp-doctor`.
- Why missing: Zabbix draws graph images only through its web frontend (`chart2.php`,
  `chart.php`), not through the JSON-RPC API. An API token is not enough.
- Needs: a frontend login. Username and password come from a secret file (mode 0600), read only by
  the server process, like `api_token_file`. Example keys under `[zabbix.<name>]`:
  `frontend_username`, `frontend_password_file`.
- Secret rules: the session cookie and password never reach the agent, never go to the audit log,
  never appear in an error text. Only the image goes out.
- Read-only: yes. Rendering a graph changes nothing. The frontend login creates a session; log out
  after each render, or reuse one session per process.
- Output: MCP image content (PNG). Skills also ask for `output: "image"`; match the initMAX
  argument names.
- Without it: skills fall back to `history_get` / `trend_get` numbers.

### `report_generate`

Builds a PDF report and returns it.

- Used by: `zabbix-capacity`, `zabbix-sla-report`, `zabbix-mcp-doctor` (read skills);
  `zabbix-report` (write skill, `skills-write/`).
- Why missing: in initMAX it is an optional add-on (`install.sh --with-reporting`), not a Zabbix
  API call. We would write our own PDF builder.
- Report types the skills use: `availability` (`hostgroupid`, `period` such as `30d`: gauge plus a
  per-host table, computed from problems), capacity, and the types `zabbix-report` lists.
- Open questions:
  - Return format: initMAX returns a link. We have no web storage. Options: MCP embedded resource
    (PDF bytes), or a file written to a configured local folder.
  - Variant: generating a PDF changes nothing in Zabbix, so it can be a read tool in `-ro`. If it
    writes a file to disk, decide whether that still counts as read-only.
- Without it: skills answer in chat instead. They already handle the tool being absent.
