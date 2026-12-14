#!/usr/bin/env node
// @ts-check
// bin of @system-management-skills/ro: lists and installs read-only variants only. Nothing here
// can name or install a full variant (AGENTS.md).
import { dirname } from 'node:path';
import { fileURLToPath } from 'node:url';
import { runInstaller } from '../lib/installer.mjs';
import { assertReadOnly, scope } from '../lib/meta.mjs';

/** @type {import('../lib/installer.mjs').Mode} */
const mode = {
	pkg: `${scope}/ro`,
	skill: 'system-management-skills-ro',
	// `zabbix` and `zabbix-ro` both mean @system-management-skills/zabbix-ro.
	packageFor: (arg) => `${scope}/${arg.endsWith('-ro') ? arg : `${arg}-ro`}`,
	lists: (name) => name.startsWith(`${scope}/`) && name.endsWith('-ro'),
	accept: assertReadOnly
};

try {
	process.exitCode = await runInstaller(process.argv.slice(2), mode, { packageDir: dirname(dirname(fileURLToPath(import.meta.url))) });
} catch (e) {
	process.stderr.write(`system-management-skills: ${e instanceof Error ? e.message : e}\n`);
	process.exitCode = 1;
}
