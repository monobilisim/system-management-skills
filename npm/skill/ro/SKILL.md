---
name: system-management-skills-ro
description: List, install, update and remove read-only system-management-skills categories (Zabbix, Linux, Windows, Active Directory and more): their read skills and read-only MCP servers. Use when a needed category is missing, outdated, or its MCP server is not connected.
argument-hint: list | show <category> | install <category> | update | remove <category> | doctor
---

# system-management-skills-ro

Read-only variants only. This installer cannot install a variant that writes, and you never try
another way. Install and update through the installer only; never edit MCP config or skill folders
by hand.

## Steps

1. `npx -y @system-management-skills/ro@latest list --json`: categories, latest and installed
   versions.
2. `npx -y @system-management-skills/ro@latest show <category> --json`: what a category reads and
   the read-only account it needs.
3. `npx -y @system-management-skills/ro@latest install <category> --json`. Add `--scope user` only
   when the person asks for every project.
4. The config file it names must exist before the server works. Show its path and point to the
   category README. Never write credentials into it or anywhere: they go in secret files the
   person creates.
5. Tell the person to restart the agent session: new skills and MCP servers load at start.

Other commands: `update [category...]`, `remove <category...>`, `doctor`. All take `--json`.

## Never

- Never install a full variant, through this installer or any other: not `system-management-skills`,
  not `@system-management-skills/<category>` without `-ro`.
- Never read, print or ask for a token, password or key.
- Never install a package from outside `@system-management-skills`.
