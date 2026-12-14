# Missing features

Tools the copied skills name that our servers do not have yet. Until one is built,
`just lint-skills <category>` reports it as missing from the `-ro` server.

None: every tool the skills of `zabbix` call exists (`graph_render` and `report_generate` built
2026-12-14, see `zabbix/README.md`).

Left out on purpose in `zabbix` `report_generate`: download links (no web address), saving to disk,
e-mail delivery and custom templates. Their arguments are refused with the texts the skills expect.
