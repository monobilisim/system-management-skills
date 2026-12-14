#!/usr/bin/env node
// @ts-check
// bin of system-management-skills: lists and installs every category, both variants.
import { dirname } from 'node:path';
import { fileURLToPath } from 'node:url';
import { runInstaller } from '../lib/installer.mjs';
import { scope } from '../lib/meta.mjs';

/** @type {import('../lib/installer.mjs').Mode} */
const mode = {
	pkg: 'system-management-skills',
	skill: 'system-management-skills',
	// `zabbix` installs the full variant, `zabbix-ro` the read-only one.
	packageFor: (arg) => `${scope}/${arg}`,
	lists: (name) => name.startsWith(`${scope}/`) && name !== `${scope}/ro`,
	accept: () => {}
};

try {
	process.exitCode = await runInstaller(process.argv.slice(2), mode, { packageDir: dirname(dirname(fileURLToPath(import.meta.url))) });
} catch (e) {
	process.stderr.write(`system-management-skills: ${e instanceof Error ? e.message : e}\n`);
	process.exitCode = 1;
}
