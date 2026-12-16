# system-management-skills roadmap

The one repository for server management: agent skills and Go MCP servers for every system we run,
from Linux and Windows hosts to web servers, containers, directories, monitoring and firewalls. One
folder per category. Each category is released on its own. Repository:
`github.com/monobilisim/system-management-skills`.

Status (2026-12-14): P0 core, justfile, `check-readonly` and `lint-skills` built and tested. `zabbix-ro`:
54 read tools; `zabbix`: the same plus 25 write tools; every tool the 46 skills call exists. Nothing
released.
npm distribution (P2b): launcher, installers, pack script, CI workflow and tests built, nothing
published. Upstream checked on 2026-12-14.

Every server ships as two variants: `<category>-ro` (reads only, for diagnosis) and `<category>`
(reads and writes). Both are built and released for every category. Rules: `AGENTS.md`.

## Decision: many small MCP servers, not one big one

One Go repository, one shared core module, **one MCP server binary per category**. Every category
has our own server, also where a vendor publishes one, so every system gets the same read-only lock,
secret rule, audit log and release process.

Why small servers:

- **Tool count.** Agents pick tools worse as the list grows, and every tool definition costs context.
  The Zabbix API alone maps to 256 tools in initMAX's server. Twelve categories in one server would
  load hundreds of tools into every session, most of them unused.
- **Least privilege (ISO/IEC 27001).** Each server holds only its own credentials: the Zabbix token,
  the AD bind account, the WinRM account, the SSH key. One big server holds all of them in one
  process: one bug or one prompt injection reaches every system.
- **Independent releases.** A category ships, versions and rolls back without touching the others.
  This is the release model already chosen.
- **Different runtimes.** Windows targets go over WinRM, Linux and Docker hosts over SSH, Zabbix
  over HTTPS, Kubernetes through its API. A user who runs only Linux installs no Windows code.
- **Smaller failure scope (ISO 22301).** A crash or hang in one server does not take the others down.

Cost of small servers, and how the core removes it:

- Repeated bootstrap, config, logging and auth code: lives once in `core/`.
- Several entries in the MCP client config: each category README gives a copy-paste block; all
  servers read the same config shape.

## Two variants per server: full and `-ro`

Every category ships two servers, each its own binary and its own release artefact:

| Full               | Read-only             |
| ------------------ | --------------------- |
| `zabbix`           | `zabbix-ro`           |
| `active-directory` | `active-directory-ro` |
| `microsoft-graph`  | `microsoft-graph-ro`  |
| `linux`            | `linux-ro`            |
| `windows-server`   | `windows-server-ro`   |
| `microsoft-iis`    | `microsoft-iis-ro`    |
| `nginx`            | `nginx-ro`            |
| `caddy`            | `caddy-ro`            |
| `php`              | `php-ro`              |
| `docker`           | `docker-ro`           |
| `kubernetes`       | `kubernetes-ro`       |
| `checkpoint`       | `checkpoint-ro`       |

- `-ro`: reads only. Built without the `dcwrite` tag, so the binary holds no write tool and nothing
  can turn one on. For diagnosis: a person who wants an agent that looks but never touches installs
  only `-ro`.
- Full: reads and writes. Built with `-tags dcwrite`. Every write asks for confirmation through MCP
  elicitation and goes to the audit log.
- People choose what they allow by choosing the binary, not by trusting a config flag.
- Same reads, same arguments, same output in both variants. Both follow the secret rule (`AGENTS.md`).
- Skills: the `-ro` plugin carries `skills/` only. The full plugin carries `skills/` and
  `skills-write/`.
- Both variants ship in every release of a category, under one tag and one version.
- Credentials: the `-ro` variant is meant for read-only accounts (read-only Zabbix role, `view`
  ClusterRole, read-only Check Point profile, `*.Read.All` Graph permissions). Each category README
  gives that setup, so the read-only promise also holds on the target side.

Not planned: a single "all categories" binary. Add it only if a real user needs one process, and then
as a thin wrapper that imports the category packages, never as the main build.

## Categories

| Category           | Official MCP server                                                                                                                                                                                               | Our Go server                                | Source for the skills                                                      |
| ------------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------- | -------------------------------------------------------------------------- |
| `zabbix`           | None from Zabbix SIA. Partner server: `initMAX/zabbix-mcp-server` (Zabbix premium partner).                                                                                                                       | Yes: `zabbix`, `zabbix-ro`                   | `initMAX/zabbix-ai-skills`, all 46 copied unchanged (17 write), Apache-2.0 |
| `active-directory` | None (on-premises AD).                                                                                                                                                                                            | Yes: LDAP(S) + WinRM                         | Written by us                                                              |
| `microsoft-graph`  | Yes: Microsoft MCP Server for Enterprise (`https://mcp.svc.cloud.microsoft/enterprise`, read-only Entra), Agent 365 servers (Mail, Calendar, Teams, Admin Center), Microsoft Learn MCP. Catalog: `microsoft/mcp`. | Yes: `microsoft-graph`, `microsoft-graph-ro` | Written by us                                                              |
| `linux`            | Red Hat's `rhel-lightspeed/linux-mcp-server` (read-only, SSH, RHEL family, Apache-2.0).                                                                                                                           | Yes: `linux`, `linux-ro`                     | Written by us. RHEL, Debian, Ubuntu (Oracle Linux later)                   |
| `windows-server`   | None.                                                                                                                                                                                                             | Yes: WinRM                                   | Written by us                                                              |
| `microsoft-iis`    | None.                                                                                                                                                                                                             | Yes: WinRM                                   | Written by us                                                              |
| `nginx`            | None for managing nginx. `nginx/nginx-mcp-js` routes MCP traffic through nginx; it does not manage nginx.                                                                                                         | Yes: SSH                                     | Written by us                                                              |
| `caddy`            | None.                                                                                                                                                                                                             | Yes: SSH + admin API                         | Written by us                                                              |
| `php`              | None for operations. The PHP MCP SDK builds servers; it does not operate PHP.                                                                                                                                     | Yes: SSH / WinRM                             | Written by us                                                              |
| `docker`           | None for managing the Docker Engine. `docker/hub-mcp` covers Docker Hub; `docker/mcp-gateway` runs MCP servers in containers.                                                                                     | Yes: SSH + Engine API                        | Written by us                                                              |
| `kubernetes`       | None from the Kubernetes project. Community and cloud servers: `containers/kubernetes-mcp-server` (Go, Apache-2.0), `Azure/mcp-kubernetes` (Go, MIT), `GoogleCloudPlatform/gke-mcp`, `awslabs/mcp` (EKS).         | Yes: Kubernetes API                          | Written by us                                                              |
| `checkpoint`       | Yes: `CheckPointSW/mcp-servers`, npm `@chkp/*` (management, management-logs, threat-prevention, https-inspection, gaia, gw-cli, documentation and more).                                                          | Yes: `checkpoint`, `checkpoint-ro`           | Written by us                                                              |

Every category gets our own server (Q2, Q5). A vendor server is named in the category README as an
alternative only, never as a dependency of our skills.

## Licences of the sources

We copy skills only, never code, from any source. Our servers are written from scratch, from the
skills and the vendor's API docs.

- `initMAX/zabbix-ai-skills`: Apache-2.0. Skills and `tools/tool-catalog.txt` copied unchanged.
  `zabbix/LICENSE-APACHE` and `zabbix/NOTICE` are upstream's files. Commit in `zabbix/README.md`.
- Our licence: MIT (`LICENSE`). Copied skills stay Apache-2.0, unchanged, with upstream's
  `LICENSE-APACHE` and `NOTICE` next to them in the category folder. Everything else is MIT.
- A new skill source is added here only when we copy skills from it, with its licence checked
  first.

## Layout

```
system-management-skills/
  justfile
  go.work
  NOTICE
  .claude-plugin/marketplace.json     one plugin per category
  core/                               shared Go module
    mcpserver/                        bootstrap on modelcontextprotocol/go-sdk, stdio + streamable HTTP
    config/                           one config shape: env + file, secrets from file paths only
    guard/                            write confirmation (elicitation) for dcwrite builds
    audit/                            JSON audit log of every tool call
    redact/                           secrets removed from every output
    transport/ssh/                    golang.org/x/crypto/ssh
    transport/winrm/                  WinRM client, NTLM/Kerberos, HTTPS
    hostos/                           /etc/os-release detection: rhel, debian, ubuntu (ol later)
    secretguard/                      deny-lists for secret paths, fields, attributes (AGENTS.md)
  <category>/
    README.md                         install, client config block, vendor server as alternative
    CHANGELOG.md
    .claude-plugin/plugin.json
    skills/<category>-<job>/SKILL.md  Agent Skills format
    skills-write/<name>/SKILL.md      write skills, full variant only
    upstream/                         copied upstream reference files (tool catalog)
    LICENSE-APACHE, NOTICE            only in categories with copied Apache-2.0 files
    go.mod
    cmd/<category>/main.go            full variant (dcwrite)
    cmd/<category>-ro/main.go         read-only variant
    internal/tools/
  npm/                                npm distribution (see "npm distribution"): JavaScript (ESM,
                                      `// @ts-check`), no dependencies, no build step
    bin/launcher.mjs                  bin of the category packages
    bin/installer.mjs                 bin of `system-management-skills` (both variants)
    bin/installer-ro.mjs              bin of `@system-management-skills/ro` (`-ro` only)
    lib/                              shared code: meta, fetch, zip, skills, release, registry,
                                      agents, launcher, installer
    skill/full/, skill/ro/            each installer's own skill
    pack.mjs                          writes the packages into dist/npm/
    test/                             node --test, fakes only
  .github/workflows/release.yml       tag <name>/vX.Y.Z: GitHub release and npm
  .github/workflows/push.yml          tests on every push
```

- Each category is its own Go module, so tags stay per category.
- Built npm packages go to `dist/npm/`, never committed.
- npm code is plain JavaScript: Node does not strip TypeScript types under `node_modules`, and
  without a build step npm ships exactly the reviewed source.

## Skill format

- Open Agent Skills format: `SKILL.md` with `name`, `description`, `argument-hint`. Works in Claude
  Code, Codex, Copilot and Gemini CLI.
- Name: `<category>-<job>` (`zabbix-status`, `iis-app-pool-recycle`). The job is in the name.
- Copied skills (`zabbix`) stay byte for byte as upstream. Update only by copying again from a newer
  upstream commit, and record the commit in the category README.
- Body: Input, Steps (exact tool names, order, arguments), Output (what to show, what to leave out).
- Every category has one `<category>-doctor` skill: checks the server is connected, lists missing
  permissions, names the fix.
- A skill whose server is not connected stops and names the install step. It never improvises with
  shell commands.
- `just lint-skills` validates front matter, unique names, and that every tool named in a skill
  exists in that category's server.

## Server rules (all categories)

- Go 1.27, `CGO_ENABLED=0`, static binaries. MCP through `github.com/modelcontextprotocol/go-sdk`.
- Write tools exist only in `dcwrite` build-tag files, so only the full variant holds them
  (`AGENTS.md`). Every read tool sets `readOnlyHint: true`. Each write asks for confirmation
  through MCP elicitation.
- Credentials come from config or secret files only. Never a tool argument, never in output, never in
  the audit log.
- No tool reads a secret, in any way (`AGENTS.md`, "Secrets"). Secret paths, fields and attributes
  are refused or removed before output, through `core/secretguard`. A person may paste a secret
  into the chat by hand; no tool fetches one.
- Every call goes to the audit log: time, tool, target host, arguments without secrets, result
  status. Needed for ISO/IEC 27001 evidence.
- No free-form command tool. Each tool runs one fixed command or API call with typed, validated
  arguments. PowerShell and shell commands are built from fixed templates; arguments are
  escaped, never concatenated.
- Allow-list of target hosts per server. A host not in the list is refused.
- Timeouts and output size caps on every tool.
- Tests use fakes for SSH, WinRM, LDAP and HTTP. No test reaches a live system.

## justfile recipes

```
just build [category]                  both variants for this machine; no category: all
just test [category]                   core and category tests, both variants; no category: all
just format [category]                gofmt -w; no category: all
just lint [category]                   gofmt, go vet, staticcheck, lint-skills; no category: all
just lint-skills [category]            fails when a skill in skills/ names a write tool
just check-readonly [category]         <category>-ro binary: every tool must be readOnlyHint
just test-writes [category]            write tools, -tags dcwrite, fakes only
just run <category>                    stdio, local config
just dist <category> <version>         check-readonly, lint, test, release files of both variants
                                       into dist/<category>/v<version>/; no signing, no tag
just test-npm                          npm launcher and installers, fakes only
just pack-npm <category> <version>     both npm packages of a release into dist/npm/
just pack-installer <version>          both installer packages into dist/npm/
```

## Releasing

Push a tag `<name>/vX.Y.Z` on a commit of `main`. `.github/workflows/release.yml` does the rest;
nobody builds, signs or publishes by hand.

- `<category>/vX.Y.Z`: `just dist`, keyless cosign signature on `SHA256SUMS`
  (`SHA256SUMS.sigstore.json`), GitHub release with all files, then both npm packages.
- `installer/vX.Y.Z`: `just test-npm`, GitHub release (notes only), both installer packages.
- `core/vX.Y.Z`: Go module tag only, no release.
- Tag not on `main`, bad version, or no package of that name: the workflow stops before building.
- No secret in the repository: cosign signs and npm publishes with the workflow's GitHub OIDC
  identity. Verify a release:
  `cosign verify-blob --bundle SHA256SUMS.sigstore.json --certificate-identity https://github.com/monobilisim/system-management-skills/.github/workflows/release.yml@refs/tags/<tag> --certificate-oidc-issuer https://token.actions.githubusercontent.com SHA256SUMS`.
- Rerun after a failed step: an existing GitHub release is never rebuilt; its `SHA256SUMS` is
  downloaded and verified again. npm versions already published are skipped.
- `.github/workflows/push.yml`: `just test` and `just test-npm` on every push to a branch. Nothing
  else.

Release artefacts per category:

- Binaries per variant (`<category>`, `<category>-ro`): `linux/amd64`, `linux/arm64`,
  `windows/amd64`, `windows/arm64`, `darwin/arm64`.
- Skills bundle (zip) and Claude Code plugin entry per variant. `-ro`: `skills/` only. Full: `skills/`
  and `skills-write/`.
- `SHA256SUMS`, SBOM (CycloneDX), `SHA256SUMS.sigstore.json` (keyless cosign signature).
- `CHANGELOG.md` section of that version.
- Published as the GitHub release `<category>/vX.Y.Z`: the only source of binaries and skills.
  npm mirrors it (see "npm distribution").

Tag scheme: `<category>/vX.Y.Z` (`zabbix/v0.1.0`). This is also the Go submodule tag convention, so
`go install github.com/monobilisim/system-management-skills/<category>/cmd/<category>-ro@v0.1.0`
works (full variant: `cmd/<category>`). Both variants share one tag and one version. Module path
per category: `github.com/monobilisim/system-management-skills/<category>`.

## npm distribution

GitHub Releases of `github.com/monobilisim/system-management-skills` are the only source of
binaries and skills. npm mirrors them: every release gets an npm version with the same number.
The npm package holds no binary and no skill, only a launcher and the list of that release's
files with their SHA-256. People and agents find and run the latest release through npm.

| Entry point (npx)              | Lists and installs                                                                                                  | Never installs   |
| ------------------------------ | ------------------------------------------------------------------------------------------------------------------- | ---------------- |
| `system-management-skills`     | every category, both variants: `@system-management-skills/<category>` and `@system-management-skills/<category>-ro` | installers       |
| `@system-management-skills/ro` | only `@system-management-skills/<category>-ro`                                                                      | any full variant |

- Read-only entry point is `@system-management-skills/ro` (Q8). Never `system-management-skills/ro`:
  npx reads `a/b` as the GitHub repository `github.com/a/b` and runs whatever that repository holds.
- Always latest (Q9): docs, skills and MCP entries call `@latest`
  (`npx system-management-skills@latest`, `npx @system-management-skills/ro@latest`). Never a
  pinned version.
- The read-only entry point is its own package. Its code has no path that installs a full
  variant, the same rule as the `-ro` binary: people choose by package, not by a flag.

### Packages on npm

| Package                                   | Holds                                                            |
| ----------------------------------------- | ---------------------------------------------------------------- |
| `system-management-skills`                | installer, both variants; one skill: `system-management-skills`  |
| `@system-management-skills/ro`            | installer, `-ro` only; one skill: `system-management-skills-ro`  |
| `@system-management-skills/<category>`    | launcher; `package.json` lists the full assets and their SHA-256 |
| `@system-management-skills/<category>-ro` | launcher; `package.json` lists the `-ro` assets only             |

- Two npm packages per category, one per variant. Version = release version: tag `zabbix/v0.1.0`
  gives `@system-management-skills/zabbix@0.1.0` and `@system-management-skills/zabbix-ro@0.1.0`.
  Installer packages have their own tag, `installer/vX.Y.Z`.
- Each category package's `package.json` carries
  `"systemManagementSkills": { "kind": "category", "category", "variant": "full" | "ro", "tag", "assets" }`.
  `assets`: asset name to SHA-256, copied from the release's cosign-verified `SHA256SUMS`. Full:
  `<category>_<version>_<os>_<arch>[.exe]`, `<category>-skills_<version>.zip`. `-ro`:
  `<category>-ro_<version>_<os>_<arch>[.exe]`, `<category>-ro-skills_<version>.zip`. The names
  `just dist` writes; SBOMs are not listed. Installers carry `"kind": "installer"`.
- The registry shows `package.json`, so the installers check assets before downloading anything.
- Licence field: MIT. The packages hold only our code; copied skills come in the release's skills
  zip with their `LICENSE-APACHE` and `NOTICE`, and each installed skill folder gets them.

### Launcher: runs the latest release from GitHub

`npx -y @system-management-skills/zabbix-ro@latest` resolves the newest npm version, which is the
newest `zabbix-ro` release. The launcher then:

1. Picks the asset for this platform from `assets`: `linux`/`amd64`, `linux`/`arm64`,
   `windows`/`amd64`, `windows`/`arm64`, `darwin`/`arm64`. Other platform: exits, names it and the
   `go install` line.
2. Downloads the binary and the skills zip from
   `https://github.com/monobilisim/system-management-skills/releases/download/<tag>/<asset>`, only
   when they are not in its cache (`<user cache dir>/system-management-skills/<tag>/`).
3. Checks each file's SHA-256 against `assets`, also when it comes from the cache. Mismatch: deletes the file, exits, starts
   nothing.
4. Syncs the skills (below), then runs the binary, stdio passed through.

- Hosts: `github.com` and the GitHub asset host its redirect points to, nothing else. Proxy and CA
  from `HTTPS_PROXY` and the system store. No GitHub API call, so no API rate limit.
- GitHub not reachable and the release not in cache: exits and names the host. It never falls back
  to an older cached release: npm said which release is latest.
- `-ro` launcher: refuses any asset whose name does not start with `<category>-ro_` or
  `<category>-ro-skills_`, and a skills zip with any `skills-write/` entry. A full asset never
  reaches disk on a `-ro` install.
- Cache keeps the current and the previous release per category; older ones are deleted on start.
- No `postinstall` script (bun and pnpm block them): everything happens at start.
- A skills problem (download, hash, write skill in a `-ro` zip) is written to standard error and
  skips the skill sync; the server still starts. A binary problem stops the start. Standard output
  belongs to MCP: the launcher never writes to it.

### Discovery: always the latest

- The installer reads the npm registry at run time: both packages of every planned category
  (`categories` in `npm/lib/meta.mjs`) by name, plus what the scope search
  (`/-/v1/search?text=scope:system-management-skills`) finds, then each package's `latest`
  dist-tag. A planned category not published yet (404) is skipped. npmjs.com ignores `scope:`
  (seen 2026-12-15), so there only the planned list works: a category outside it needs an
  installer release. A registry whose search honours the scope shows it without one.
- A package counts only when name and `systemManagementSkills` agree. The read-only entry point
  takes a package only when its name ends in `-ro`, `variant` is `ro`, and its `assets` list
  only `-ro` assets. Anything else is refused and named in the output. No flag changes this.
- Registry, proxy and CA come from the user's npm config, so an npm mirror or Verdaccio works.
- No telemetry. Installer and launcher send nothing but registry reads and release downloads.

### Installer commands

Same commands and arguments in both entry points. Every command takes `--json` for agents.

```
list                                   categories, latest version, installed version and variant
show <category>                        README summary, tools, skills, account setup for -ro
install <category...> --agent <a>      skills into the agent's skills folder, MCP config entry
        [--scope project|user]
update [category...]                   skills of installed categories to latest
remove <category...>                   only what the installer wrote
doctor                                 installed, outdated, MCP entries, provenance, config file
```

- Agents: Claude Code now (`--agent claude`, the default). Project scope: skills in
  `.claude/skills/`, server in `.mcp.json`. User scope: skills in `~/.claude/skills/`, server through
  `claude mcp add-json --scope user` (Claude Code owns `~/.claude.json`). Codex, Copilot and Gemini
  CLI later: skills folder and MCP config taken from each agent's docs, tested against fakes.
- MCP config entry always takes the latest release (Q9):
  `{ "command": "npx", "args": ["-y", "@system-management-skills/zabbix-ro@latest", "--config", "<path>", "--skills-dir", "<path>"] }`.
  A new release reaches every agent at its next start without a step on the user's side.
- The entry holds the config file path only (`--config`). The installer never writes a credential
  into an MCP config, never asks for one, never reads a secret file.
- Each installed skill folder gets `.system-management-skills.json` (package, version, variant).
  `update`, `remove` and the launcher touch only folders with that marker. A folder without it is
  never overwritten.
- Skills follow the server. On start, the launcher compares its version with the markers in
  `--skills-dir`. Older: it replaces those skill folders from the release's skills zip, adds new
  ones, removes the ones the release dropped. Agents read skills at session start, so new skills
  show from the next session. A `-ro` launcher has only the `-ro` skills zip, so it can only write
  read skills.
- `update` does the same by hand for every installed category; `doctor` reports skills behind the
  server.
- One variant per category per scope. Full installed and `@system-management-skills/ro` asked for
  the same category: refused, names `remove` first. Switching variants is `remove` then `install`.
- The installer's own skill tells the agent: run `list --json`, `show`, `install`; never edit MCP
  config or skill folders by hand; never install a full variant through `@system-management-skills/ro`.

### Mirroring a release to npm (supply chain, ISO/IEC 27001)

- Same job as the GitHub release (`release.yml`, see "Releasing"): after the release it verifies
  the cosign signature of `SHA256SUMS`, writes the asset hashes into each variant's
  `package.json`, publishes the two packages. Signature fails: nothing is published.
- Publish only from that job, with npm trusted publishing (OIDC) and `--provenance`. No
  long-lived npm token. npm org members use 2FA.
- Chain: keyless cosign signature on `SHA256SUMS`, bound to `release.yml` and the tag, checked by
  CI; hashes in `package.json`, inside an npm
  package with provenance from this repository; launcher checks every download against them.
- The installer refuses a package without a provenance attestation from
  `github.com/monobilisim/system-management-skills`. Agent starts go through npx, not the
  installer, so they do not check provenance: there the protection is CI-only publishing, 2FA and
  the hash check. `doctor` runs the provenance check on what is installed.
- Always latest means a release reaches every agent at once. The release gate is the review step:
  `just dist` stops on any failing `check-readonly`, `lint` (with `lint-skills`) or test (both
  variants).
- `just pack-npm` and `just pack-installer` only write `dist/npm/`. `npm publish` runs only in
  `.github/workflows/release.yml`; never publish by hand unasked.
- Never unpublish from npm, never delete or replace a GitHub release asset (hashes would no longer
  match). Rollback (ISO 22301): move the `latest` dist-tag of both packages back to the last good
  version (`npm dist-tag add @system-management-skills/<package>@<good> latest`), `npm deprecate`
  the broken one, then release a fix. Agents take the good version at their next start.
- Tests: fake registry and fake GitHub release host (local HTTP servers), fake agent folders. No
  test reaches npmjs.com or github.com.

## Phases

### P0: foundation

- `go.work`, `core/` module, justfile, `lint-skills`, `NOTICE`, root `marketplace.json`.
- `core`: bootstrap, config, guard, audit, redact, secretguard. SSH and WinRM transports come with
  the first category that needs them.
- Release pipeline for one dummy category, end to end, with checksums and SBOM.
- Done: `go.work`, `core/` (config, secretguard, audit, guard, mcpserver), `check-readonly`,
  `lint-skills`, justfile with `dist`, `release.yml`, `push.yml`. Write confirmation uses MCP multi round-trip input
  requests (SDK falls back to elicitation for older clients), state signed and bound to the exact
  arguments, 5 minutes.
- Done: `core/v0.1.0` tagged; `zabbix/go.mod` requires it, no `replace`.
- Open: `marketplace.json` and plugin files.
- Done when: a pushed test tag gives a signed GitHub release.

### P1: API family: checkpoint, microsoft-graph

- `checkpoint` (`checkpoint`): Management API (`/web_api/`), API key from a secret file, login
  with `read-only: true` and an admin profile that is read-only. Policy packages, access and NAT
  rulebases, objects (hosts, networks, groups, services), gateways and clusters, threat prevention
  and HTTPS inspection policies, sessions, tasks, logs (`show-logs`). Write (full variant): add,
  set, delete, publish, install policy. Never `show-api-keys` or any field that holds a key, password or
  pre-shared secret.
- `microsoft-graph` (`microsoft-graph`): app registration with application permissions that
  only read (`*.Read.All`), certificate credential from a secret file. Users, groups, members,
  devices, licences, sign-in and audit logs, conditional access policies, roles, service health.
  Never LAPS passwords (`deviceLocalCredentials`), BitLocker recovery keys, app credentials, mail,
  chat or file content. Write (full variant): group membership, user enable and disable.
- Done when: both released, each with its doctor skill.

### P2: zabbix

- Done: all 46 initMAX skills copied unchanged. 29 read skills in `zabbix/skills/`. 17 write skills
  (`ack`, `add-check`, `add-host`, `cleanup`, `correlate`, `create-user`, `dashboard-create`,
  `maintenance`, `mass-update`, `migrate`, `move-proxy`, `offboard-host`, `report`, `tag-manager`,
  `template-import-git`, `template-upgrade`, `trigger-tuning`) in `zabbix/skills-write/`.
- `zabbix` (Go 1.27): every read tool the 29 skills call, with the same names, arguments and
  response fields, composite tools included (`infrastructure_summary_get`, `problem_active_get`…).
  Zabbix API token from a secret file, HTTPS, multi-server (`server` argument) as the skills expect.
- Done: 25 write tools for the 17 write skills, only in `dcwrite` files (`tools_write.go`), full
  variant only; `read_only` per server; `graph_render` (frontend login from a secret file);
  `report_generate` (PDF in memory as an MCP resource, no disk, no mail). `lint-skills`,
  `check-readonly`, staticcheck clean.
- No secrets: media type passwords and webhook parameter values are removed, also from
  `configuration_export`; secret and vault macros never show a value; API tokens are never listed.
  A `zabbix-backup` export therefore does not restore those values.
- `lint-skills`: every tool a `skills/` skill names exists in `zabbix` and is read-only.
- Tests: one recorded Zabbix API fake per supported release (5.0, 6.0, 7.0, 8.0).
- Done when: `zabbix/v0.1.0` released with `zabbix` and the 29 read skills.

### P2b: npm distribution (with `zabbix/v0.1.0`)

- Reserve on npmjs.com first: org `system-management-skills` and unscoped `system-management-skills`.
- Done: `npm/` launcher and installers (Claude Code), `pack.mjs`, `just test-npm`,
  `just pack-npm`, `just pack-installer`, npm steps in `.github/workflows/release.yml`. Pack
  checked against a fake release with `npm pack --dry-run`. Workflow actions pinned to commit SHAs
  (checkout v7.0.1, mise-action v5.6.1, cosign-installer v4.1.4).
- Open: reserve the npm names; npm trusted publishing is set per package on npmjs.com, so check
  whether a new package's first version must be published by an org member (2FA) before CI can
  publish it; Codex, Copilot and Gemini CLI; check with the first real release that GitHub serves
  `releases/download/<category>%2Fv<version>/<asset>` (tag `/` sent as `%2F`).
- Launcher tests: hash mismatch starts nothing; a `-ro` launcher refuses a full asset name and a
  skills zip with `skills-write/`; cached release not downloaded again; no fallback to an older
  release; skill sync touches only marked folders; same version, no write.
- `@system-management-skills/ro` tests: refuses a `-ro` package naming full assets, a package
  without our provenance; lists only `-ro` packages.
- Rules in `AGENTS.md` ("npm packages").
- Done when: `npx system-management-skills@latest install zabbix --agent claude` and
  `npx @system-management-skills/ro@latest install zabbix --agent claude` work from npmjs.com, and
  `list` shows the new category without an installer release.

### P3: SSH family: linux, nginx, caddy, php

- `core/transport/ssh`: key auth, known_hosts check, host allow-list.
- `linux` (`linux`): RHEL 8, 9, 10; Debian 12, 13; Ubuntu 22.04, 24.04, 26.04 LTS. Read from
  `/etc/os-release` (`ID`, `VERSION_ID`). Any other distribution or release is refused, named in the
  message. Oracle Linux (`ol`) comes later, releases not chosen yet.
  - Common: system info, CPU, memory, disks, block devices, services, journal, log files from an
    allow-list, processes, network interfaces, connections, listening ports, users and sudoers,
    cron and systemd timers, time sync.
  - Packages: `rpm`/`dnf` on RHEL, `dpkg`/`apt` on Debian and Ubuntu. Installed
    packages, pending updates, security advisories. Local cache only (`dnf --cacheonly`,
    `apt list --upgradable`): reads never refresh repository metadata.
  - Security: SELinux on RHEL, AppArmor on Debian and Ubuntu. Firewall: firewalld,
    or ufw / nftables.
  - Per distribution: RHEL subscription status; Ubuntu Livepatch status. Oracle Linux UEK kernel
    and Ksplice status when Oracle Linux comes.
  - Never read: `/etc/shadow`, `/etc/gshadow`, SSH private and host keys, TLS private keys,
    keytabs, `.env` files, shell histories, any path on the secret deny-list.
  - Tests: fakes for each of the eight supported releases.
- `nginx`: `nginx -t` / `nginx -T` config view, stub_status, error and access log tail, upstream
  health. Write (full variant): reload after a passing `nginx -t`.
- `caddy`: admin API (`/config/`, `/reverse_proxy/upstreams`) through an SSH tunnel, never exposed,
  certificate status, logs. Write (full variant): config load after validation.
- `php`: version and modules, effective `php.ini`, PHP-FPM pool status, slow log, error log,
  `composer audit`. Write (full variant): PHP-FPM reload.
- `nginx -T` and the caddy config are passed through `secretguard`: credentials in headers,
  `auth_basic_user_file` contents and DNS provider tokens are removed.
- Done when: four tags released, each with its doctor skill, `linux` tested on all eight releases.

### P4: Windows family: windows-server, microsoft-iis, active-directory

- `core/transport/winrm`: HTTPS only, Kerberos first, NTLM fallback, JEA endpoint support.
- `windows-server`: system info, event log query, services, top processes, boot and crash history,
  disks, installed updates, scheduled tasks, roles and features. No GPU, DirectX or sensors: desktop
  features, not server ones.
- `microsoft-iis`: sites, bindings, app pools and their state, worker processes, request queue,
  certificate bindings, IIS logs. Write (full variant): app pool recycle, start and stop, site
  start and stop.
- `active-directory`: LDAPS reads (users, groups, members, computers, OUs, locked and expired
  accounts, password policy, replication state through WinRM). Write (full variant): group membership,
  account unlock, enable and disable. Never requested: LAPS (`ms-Mcs-AdmPwd`,
  `msLAPS-Password`, `msLAPS-EncryptedPassword`), BitLocker (`msFVE-RecoveryPassword`), gMSA
  (`msDS-ManagedPassword`), `unicodePwd`, `supplementalCredentials`.
- `windows-server`: never reads LSA secrets, the credential manager, SAM, or registry values on the
  secret deny-list.
- Done when: three tags released, each with its doctor skill.

### P5: containers: docker, kubernetes

- `docker` (`docker`): Engine API over SSH (`docker system dial-stdio`), never TCP 2375/2376
  exposed. Containers, inspect, logs, stats, events, images, volumes, networks, Compose projects,
  disk usage (`system df`). Write (full variant): start, stop, restart, pull, prune.
  - Docker socket access is root on that host, and Docker has no read-only role. The host guide
    puts a GET-only socket proxy in front of the socket for the account `docker` uses.
  - Container environment values, Docker secrets and Swarm configs are never returned: inspect
    shows environment variable names only.
- `kubernetes` (`kubernetes`): `client-go`, kubeconfig from a secret file, allow-list of
  contexts. Namespaces, nodes, pods, deployments, statefulsets, daemonsets, jobs, services,
  ingresses, events, pod logs, resource usage (`metrics.k8s.io`). Write (full variant): rollout
  restart, scale, pod delete, cordon, uncordon, drain.
  - RBAC: a shipped read-only ClusterRole based on `view`, with no verb on `secrets`. The client
    never requests Secrets. No Helm reads (Q7): Helm keeps releases in Secrets.
  - ConfigMap values and pod environment values are not returned: names and keys only.
- Done when: two tags released, each with its doctor skill.

### P6: hardening and next categories

- Run every server under a JEA or least-privilege account guide per category.
- Prompt-injection tests: tool output that carries instructions must not trigger writes.
- Write tests: every write asks for confirmation; a refused confirmation changes nothing.
- New categories follow the same checklist: official server check, skills (licence check only
  when copied), server, doctor skill, release.

## Decisions

- **Q1. Decided.** Our own Go server, `zabbix`, with initMAX's tool names and shapes so the
  unchanged skills work. initMAX's server is not used: its exports return media type passwords.
- **Q2. Decided.** Our own server, `linux`, for every distribution, managed in this repository.
  nginx, caddy and php reuse its SSH transport. Red Hat's server is named in the README as an
  alternative only.
- **Q3. Decided.** Graph writes live in the full `microsoft-graph` variant, like every other write.
- **Q4. Decided.** MIT licence; repository `github.com/monobilisim/system-management-skills`.
- **Q5. Decided.** Our own servers for `checkpoint` and `microsoft-graph` too. Vendor servers are
  named only as alternatives.
- **Q6. Decided.** RHEL 8, 9, 10; Debian 12, 13; Ubuntu 22.04, 24.04, 26.04 LTS. Oracle Linux later.
- **Q7. Decided.** No Helm reads. Helm keeps releases in Secrets, and no tool reads Secrets.
- **Q8. Decided.** Read-only entry point: `@system-management-skills/ro`
  (`npx @system-management-skills/ro@latest`), its own package. `system-management-skills/ro` cannot
  be run with npx (read as a GitHub repository).
- **Q9. Decided.** Always latest: MCP entries and docs use `@latest`, never a pinned version; the
  launcher keeps installed skills at its own version. That is the point of the npm distribution.
  Review happens at the release gate; rollback moves the `latest` dist-tag.
- **Q10. Decided.** npm mirrors GitHub Releases. GitHub Releases is the only source of binaries
  and skills; the npm package of a variant holds a launcher and the release's hashes, downloads
  that release from GitHub and checks it.
