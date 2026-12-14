# zabbix

Zabbix skills from initMAX, all 46, unchanged: 29 read, 17 write. Zabbix SIA has no official MCP
server, so the skills run on our own Go servers: `zabbix-ro` (reads only) and `zabbix` (reads and
writes). Both ship in every release.

## Source

- Upstream: [initMAX/zabbix-ai-skills](https://github.com/initMAX/zabbix-ai-skills), Apache-2.0.
- Commit: `6cb36d0cc51f4c48ccb1447f0d2ba5d1ba760a27` (upstream plugin version 2.0.2), copied
  2026-12-14.
- Every file is byte for byte upstream's: the skills, `LICENSE-APACHE`, `NOTICE` and
  `upstream/tool-catalog.txt`. Do not edit them here: copy again from a newer upstream commit and
  update the commit above.

## Folders

- `skills/`: 29 skills that only read from Zabbix. Shipped with both variants.
- `skills-write/`: 17 skills that create, change or delete in Zabbix. Shipped with `zabbix` only,
  never with `zabbix-ro`.
- `upstream/tool-catalog.txt`: the 256 tool names of initMAX's server that the skills are written
  against.

`zabbix-ro` keeps agents away from writes twice: it ships without the write skills, and its binary
holds no write tool (built without the `dcwrite` tag). A write skill loaded by hand still finds no
tool to call.

## Our servers: `zabbix-ro` and `zabbix`

- Go 1.27, on the shared `core/` module (`../ROADMAP.md`).
- Same tool names, arguments and response fields as the skills use, so the unchanged skills work.
  Composite tools the skills call (`infrastructure_summary_get`, `hostgroup_overview_get`,
  `problem_active_get` and others) are built too, from the fields each skill describes.
- Built from the skills and the Zabbix API documentation only. initMAX's server is AGPL-3.0: never
  copy its code.
- `zabbix-ro`: read tools only, built without `dcwrite`. For diagnosis.
- `zabbix`: reads and writes, built with `dcwrite`. Each write asks for confirmation and goes to
  the audit log.
- Pair `zabbix-ro` with a Zabbix API token of a read-only role.
- No secrets (`../AGENTS.md`): media type passwords, webhook parameter values, secret and vault macro
  values and API tokens never leave the server, not even in `configuration_export`.

Zabbix 5.0 to 8.0.

[initMAX's server](https://github.com/initMAX/zabbix-mcp-server) runs the same skills, but it
returns media type passwords in exports, so it breaks our secret rule. Do not connect agents to it.

## Skills in `skills/`

`zabbix-anomaly`, `zabbix-audit`, `zabbix-audit-security`, `zabbix-backup`, `zabbix-capacity`,
`zabbix-changelog`, `zabbix-compare-hosts`, `zabbix-db-query`, `zabbix-diff-config`,
`zabbix-export-template`, `zabbix-graph`, `zabbix-health`, `zabbix-incident-history`,
`zabbix-inventory`, `zabbix-investigate`, `zabbix-mcp-doctor`, `zabbix-multi-server`,
`zabbix-nodata`, `zabbix-notification-test`, `zabbix-oncall-report`, `zabbix-postmortem`,
`zabbix-sla-report`, `zabbix-status`, `zabbix-support`, `zabbix-template-to-git`, `zabbix-top`,
`zabbix-unsupported-items`, `zabbix-upgrade-check`, `zabbix-why-alerting`.

Two of them write files on the local machine, not in Zabbix:

- `zabbix-backup`: export files and a git commit. Both variants remove media type passwords and
  webhook parameter values, so a restore needs them entered again by hand.
- `zabbix-template-to-git`: template export files and a git commit.

## Skills in `skills-write/`

`zabbix-ack`, `zabbix-add-check`, `zabbix-add-host`, `zabbix-cleanup`, `zabbix-correlate`,
`zabbix-create-user`, `zabbix-dashboard-create`, `zabbix-maintenance`, `zabbix-mass-update`,
`zabbix-migrate`, `zabbix-move-proxy`, `zabbix-offboard-host`, `zabbix-report`,
`zabbix-tag-manager`, `zabbix-template-import-git`, `zabbix-template-upgrade`,
`zabbix-trigger-tuning`.
