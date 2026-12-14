---
name: system-management-skills
description: List, install, update and remove system-management-skills categories (Zabbix, Linux, Windows, Active Directory and more): their skills and MCP servers, full or read-only variant. Use when a needed category is missing, outdated, or its MCP server is not connected.
argument-hint: list | show <category> | install <category> | update | remove <category> | doctor
---

# system-management-skills

Install and update categories through the installer only. Never edit MCP config or skill folders
by hand.

## Steps

1. `npx -y system-management-skills@latest list --json`: categories, variants, latest and
   installed versions.
2. `npx -y system-management-skills@latest show <category> --json`: what a category does and the
   account it needs.
3. Ask the person which variant: `<category>-ro` reads only (diagnosis); `<category>` reads and
   writes. Default to `-ro` when they do not say.
4. `npx -y system-management-skills@latest install <package> --json`, `<package>` being
   `<category>` or `<category>-ro`. Add `--scope user` only when the person asks for every project.
5. The config file it names must exist before the server works. Show its path and point to the
   category README. Never write credentials into it or anywhere: they go in secret files the
   person creates.
6. Tell the person to restart the agent session: new skills and MCP servers load at start.

Other commands: `update [category...]`, `remove <category...>`, `doctor`. All take `--json`.

## Never

- Never read, print or ask for a token, password or key.
- Never install a package from outside `@system-management-skills`.
- Never switch a category's variant without the person asking: `remove` then `install`.
