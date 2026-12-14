# AGENTS.md

Rules for every agent that works in this repository. Plan and categories: `ROADMAP.md`.

## Two variants: `-ro` and full

Every category ships two variants, both built and released every time:

- `<category>-ro`: reads only. The binary holds no write tool.
- `<category>`: reads and writes.

People choose what an agent may do by choosing the binary. "Agent" means both the coding agent
changing this repository and the AI agent calling our MCP servers.

### How `-ro` stays read-only

- Write tools live only in files with the build tag `dcwrite` (`//go:build dcwrite`), named
  `*_write.go`. Their registration is in `register_write.go` (`//go:build dcwrite`). Builds without
  the tag use `register_nowrite.go` (`//go:build !dcwrite`), which registers nothing.
- `cmd/<category>-ro` is never built with `-tags dcwrite`. A binary built without the tag does not
  contain write tools: no config value, environment variable, flag or tool call can enable them.
- `cmd/<category>` (full) is always built with `-tags dcwrite`.
- Every read tool sets the MCP annotations `readOnlyHint: true` and `destructiveHint: false`. Every
  write tool sets `readOnlyHint: false`, and `destructiveHint: true` when it deletes or overwrites.
- `just check-readonly <category>` builds `<category>-ro`, calls `tools/list`, and fails when any
  tool lacks `readOnlyHint: true`. `just dist` runs it first and stops on failure.
- `just lint-skills` fails when a skill in `skills/` names a write tool, ours or a vendor's. Write
  skills live in `skills-write/`.
- Write tools are tested with `just test-writes <category>` (`-tags dcwrite`), against fakes only.

### Writes in the full variant

- Every write asks for confirmation through MCP elicitation before it runs: what changes, on which
  target. No confirmation, no write.
- Every write goes to the audit log.
- No free-form command tool, also in the full variant: each write is one fixed, typed operation.

### What a coding agent must not do

- Never build a `-ro` variant with `-tags dcwrite`, and never add write tools to it in any other way.
- Never register a write tool in a file without the `dcwrite` tag.
- Never mark a write tool `readOnlyHint: true`, and never give a write tool a read-like name to pass
  the check. A tool that changes any state (restart, recycle, reload, unlock, acknowledge, create,
  update, delete, run) is a write tool.
- Never put a write skill in `skills/`, and never ship `skills-write/` with a `-ro` variant.
- Never skip the write confirmation.
- Never weaken, skip or delete `check-readonly`, `lint-skills` or their tests.

### Vendor servers

Every category has our own server. A vendor's MCP server (Check Point, Microsoft, initMAX) is named
in the category README as an alternative only. Our skills never depend on one, and never call its
write tools. A vendor server that can return a secret (see "Secrets") is named only with "do not
connect agents to it" (initMAX: media type passwords in exports).

### Copied upstream skills

Some categories carry skills copied unchanged from an Apache-2.0 upstream (`zabbix`: initMAX).

- Never edit a copied skill. Update it only by copying again from a newer upstream commit, and
  record that commit in the category README.
- Copy every upstream skill. One that only reads goes to `<category>/skills/`. One that creates,
  changes or deletes goes to `<category>/skills-write/`.
- `skills/` ships with both variants. `skills-write/` ships with the full variant only.
- Keep upstream's `LICENSE-APACHE` and `NOTICE` in the category folder, unchanged.
- Copy skills only, never code, from any source. Our Go servers are written from scratch: they
  reimplement the tool names and shapes the copied skills use, from the skills and the vendor's
  API docs.

## npm packages

npm mirrors GitHub Releases (`ROADMAP.md`, "npm distribution"). Code: `npm/`.

- GitHub Releases is the only source of binaries and skills. An npm package never holds a binary or
  a skill: only the launcher or installer and the release's asset names with their SHA-256.
- A `-ro` package lists only `<category>-ro_*` and `<category>-ro-skills_*` assets. `meta.mjs`
  (`parseRelease`, `assertReadOnly`) refuses anything else; never weaken it.
- `@system-management-skills/ro` (`bin/installer-ro.mjs`) never lists, installs or updates a full
  variant. Never give it a flag, option or fallback that does.
- The launcher checks every file against its SHA-256 before use, also from the cache. A mismatch
  is never run. It never falls back to an older release.
- The launcher and installers touch only skill folders with the `.system-management-skills.json`
  marker of their package, and only MCP entries they wrote.
- Standard output of the launcher belongs to MCP: write only to standard error.
- No runtime dependencies, no build step, no `postinstall`. Plain JavaScript with `// @ts-check`.
- Fetches: the npm registry of the user's npm config and GitHub release downloads only. No
  telemetry.
- `npm publish` runs only in `.github/workflows/release.yml`. Never publish by hand unasked.
- Tests: `just test-npm`, fakes only; no test reaches npmjs.com or github.com.

## Secrets: never read by any agent

No agent reads a secret in any way. A secret reaches an agent only when a person pastes it into the
conversation by hand. This rule holds for both variants and has no exception.

A secret is any value that grants access or decrypts: passwords and their hashes, private keys, API
keys and tokens, pre-shared keys, recovery keys, session cookies, connection strings with
credentials, and values stored as Secrets.

- No tool returns a secret, not even masked in part, not to "check" it. No tool reads one into
  memory to pass on elsewhere.
- `core/secretguard` holds the deny-lists: paths (`/etc/shadow`, private keys, keytabs, `.env`,
  shell histories), API fields, LDAP attributes, registry values. A request for a listed path is
  refused; a listed field is removed before output. The lists only grow.
- Config dumps (`nginx -T`, caddy config, Zabbix exports, container inspect, ConfigMaps, pod specs)
  go through `secretguard` before output. Environment variables: names only, never values.
- Kubernetes: no RBAC verb on `secrets`; the client never requests them; no Helm reads.
- Docker: no environment values, no Docker secrets, no Swarm configs.
- Active Directory: never request LAPS, BitLocker recovery, gMSA password, `unicodePwd` or
  `supplementalCredentials` attributes.
- Microsoft Graph: never request LAPS passwords, BitLocker keys or app credentials; no mail, chat or
  file content.
- Windows: no LSA secrets, SAM, credential manager or registry values on the deny-list.
- Check Point: no API keys, passwords or pre-shared secrets.
- Zabbix: no media type passwords, webhook parameter values, secret or vault macro values, API
  tokens.
- Our own credentials (SSH keys, WinRM accounts, API tokens, kubeconfig) are read only by the
  server process from secret files, never shown to the agent, never logged.
- Never write a tool, skill, test fixture or example that breaks this rule. Never shorten a
  deny-list. Tests assert that each listed path, field and attribute is refused or removed.

## Build and test

- Go 1.27, one Go workspace (`go.work`): `core/` plus one module per category.
- `just build`, `just test` (both variants), `just test-writes`, `just check-readonly`,
  `just format` (`gofmt`), `just lint-skills`, `just lint`: each takes an optional category;
  without one it runs on every category. `just dist <category> <version>` writes release files
  into `dist/`, unsigned.
- Releases: push a tag `<name>/vX.Y.Z`; `.github/workflows/release.yml` builds, signs (keyless
  cosign) and publishes to GitHub and npm. Never push a release tag, create a release or publish
  unasked. `.github/workflows/push.yml` runs `just test` and `just test-npm` on every push, nothing
  else.
- Tests use fakes only (`httptest`, in-memory MCP transports). No test, script or command reaches
  a live system.
