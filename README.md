# system-management-skills

Agent skills and MCP servers for system management: Zabbix first, more categories on the way
(`ROADMAP.md`). Every category ships two variants:

- `<category>-ro`: reads only. The binary holds no write tool, and its skills never write.
- `<category>`: reads and writes. Each write asks for confirmation and goes to the audit log.

Pick the variant by what the agent may do. For diagnosis, use `-ro`.

Categories: [`zabbix`](zabbix/README.md).

## Two parts, both needed

1. **Skills**: `SKILL.md` folders (Open Agent Skills format). They tell the agent which tools to
   call and in what order.
2. **MCP server**: the binary that talks to the system. Skills without a connected server stop
   and name the install step.

The npm launcher brings both: it runs the server and, with `--skills-dir`, keeps the skills in that
folder at the server's release. One MCP entry is enough.

## Before anything: the config file

The server reads one TOML file per category. Secrets never go in it: each `*_file` key names a
file with mode 0600 that only the server reads.

| OS      | Default path                                                              |
| ------- | ------------------------------------------------------------------------- |
| Linux   | `~/.config/system-management-skills/<category>.toml` (`$XDG_CONFIG_HOME`) |
| macOS   | `~/Library/Application Support/system-management-skills/<category>.toml`  |
| Windows | `%APPDATA%\system-management-skills\<category>.toml`                      |

Start from the category's example (`zabbix/zabbix.example.toml`) and its README. Another path:
`--config <file>` on install, or `$SMS_CONFIG` for the server.

## Claude Code: the installer

Two installers, run through npx. Both always take `@latest`.

| Command                                      | Installs                        |
| -------------------------------------------- | ------------------------------- |
| `npx -y @system-management-skills/ro@latest` | `-ro` variants only, never full |
| `npx -y system-management-skills@latest`     | both variants                   |

Never `npx system-management-skills/ro`: npx reads `a/b` as the GitHub repository `a/b`.

### Project (default)

```sh
npx -y @system-management-skills/ro@latest install zabbix
```

Writes, in the current folder:

- skills into `.claude/skills/<skill>/`, plus the installer's own skill
  (`system-management-skills-ro`);
- the server into `.mcp.json`:

```json
{
  "mcpServers": {
    "zabbix-ro": {
      "command": "npx",
      "args": [
        "-y",
        "@system-management-skills/zabbix-ro@latest",
        "--config",
        "/home/me/.config/system-management-skills/zabbix.toml",
        "--skills-dir",
        "/home/me/project/.claude/skills"
      ]
    }
  }
}
```

Commit `.mcp.json` and `.claude/skills/` to share them with the team; each person still needs the
config file and the token file on their own machine.

### User-wide

```sh
npx -y @system-management-skills/ro@latest install zabbix --scope user
```

Skills go into `~/.claude/skills/`. The server is added through
`claude mcp add-json --scope user` (into `~/.claude.json`), so the `claude` CLI must be on `PATH`.

### Other commands

Every command takes `--json`, and `--scope user` for the user-wide install.

```
list                     categories, latest version, installed version and variant
show <category>          README of the latest release
install <category...>    skills, own skill, MCP entry; --config <file> for one category
update [category...]     skills of installed categories to latest
remove <category...>     only what this installer wrote
doctor                   installed, outdated, MCP entries, provenance, config file
```

- `-ro` and full of one category cannot both be installed in one scope: `remove` one first.
- The installer touches only skill folders carrying its `.system-management-skills.json` marker and
  only MCP entries it wrote. A same-named folder or entry of someone else is left as it is.

Restart Claude Code after install: skills and MCP servers load at session start. Then run
`/zabbix-mcp-doctor` (or `<category>-doctor`).

## Codex, Cursor, other agents: by hand

The installer supports Claude Code only for now (`--agent claude`). For other agents, add the MCP
entry yourself and let the launcher fill the skills folder through `--skills-dir`. Use absolute
paths: the server's working directory differs per agent.

On first start the launcher writes the skills; restart the agent once so it loads them. Later
releases update them on each server start.

### Codex

Skills folder: `.agents/skills` in the repository, or `~/.agents/skills` for every repository.
MCP: `~/.codex/config.toml`, or `.codex/config.toml` in the project (loaded only for trusted
projects).

```toml
[mcp_servers.zabbix-ro]
command = "npx"
args = [
  "-y", "@system-management-skills/zabbix-ro@latest",
  "--config", "/home/me/.config/system-management-skills/zabbix.toml",
  "--skills-dir", "/home/me/.agents/skills",
]
```

Same through the CLI:

```sh
codex mcp add zabbix-ro -- npx -y @system-management-skills/zabbix-ro@latest \
  --config /home/me/.config/system-management-skills/zabbix.toml \
  --skills-dir /home/me/.agents/skills
```

### Cursor

Skills folder: `.cursor/skills` in the project, or `~/.cursor/skills` for every project (not
`~/.cursor/skills-cursor`, which Cursor keeps for its own skills). MCP: `.cursor/mcp.json` in the
project, or `~/.cursor/mcp.json` for every project. Cursor expands `${userHome}` and
`${workspaceFolder}`.

```json
{
  "mcpServers": {
    "zabbix-ro": {
      "command": "npx",
      "args": [
        "-y",
        "@system-management-skills/zabbix-ro@latest",
        "--config",
        "${userHome}/.config/system-management-skills/zabbix.toml",
        "--skills-dir",
        "${workspaceFolder}/.cursor/skills"
      ]
    }
  }
}
```

For the user-wide file, use `${userHome}/.cursor/skills` as the skills folder.

### Any MCP client

The entry is always the same command; only the file holding it and the skills folder change:

```sh
npx -y @system-management-skills/<category>-ro@latest --config <file> --skills-dir <folder>
```

Without `--skills-dir` the launcher only runs the server. On Windows, use `cmd` as the command
with `/c npx ...` as the arguments.

## Without npm

Binaries and skills zips are on
[GitHub Releases](https://github.com/monobilisim/system-management-skills/releases), tag
`<category>/vX.Y.Z`, signed with cosign, with `SHA256SUMS`. Or build one:

```sh
go install github.com/monobilisim/system-management-skills/zabbix/cmd/zabbix-ro@latest
```

Then point the MCP entry at the binary:

```json
{
  "mcpServers": {
    "zabbix-ro": {
      "command": "/usr/local/bin/zabbix-ro",
      "args": ["--config", "/etc/system-management-skills/zabbix.toml"]
    }
  }
}
```

The binary does not install skills: unzip `<category>-ro-skills_<version>.zip` into the agent's
skills folder yourself.

## What the launcher does

- Downloads the release binary and skills zip from GitHub into the user cache
  (`~/.cache/system-management-skills`, `~/Library/Caches/...`, `%LOCALAPPDATA%\...\Cache`), keeps
  the current and the previous release.
- Checks every file against the SHA-256 listed in the npm package, also from the cache. Mismatch:
  nothing starts. Never falls back to an older release.
- A `-ro` package refuses any full asset and any write skill.
- Platforms: Linux amd64/arm64, Windows amd64/arm64, macOS arm64. Others: `go install`.
- Fetches only the npm registry of your npm config and GitHub release downloads. No telemetry.
  `HTTPS_PROXY` and the system CA store are honoured.

## Development

Rules: `AGENTS.md`. Plan: `ROADMAP.md`. `just build`, `just test`, `just check-readonly`,
`just lint-skills`, `just test-npm`; each takes an optional category.

## License

MIT (`LICENSE`). Skills copied from an upstream keep their own licence in the category folder
(`zabbix`: Apache-2.0, `LICENSE-APACHE` and `NOTICE`).
