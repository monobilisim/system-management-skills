// @ts-check
import assert from 'node:assert/strict';
import { existsSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import { test } from 'node:test';
import { runInstaller } from '../lib/installer.mjs';
import { assertReadOnly } from '../lib/meta.mjs';
import { assetUrl, fakeFetch, fakeRelease, packageDir, registryRoutes, tmp } from './helpers.mjs';

const scope = '@system-management-skills';
/** Same Mode as bin/installer-ro.mjs. @type {import('../lib/installer.mjs').Mode} */
const roMode = {
	pkg: `${scope}/ro`,
	skill: 'system-management-skills-ro',
	packageFor: (arg) => `${scope}/${arg.endsWith('-ro') ? arg : `${arg}-ro`}`,
	lists: (name) => name.startsWith(`${scope}/`) && name.endsWith('-ro'),
	accept: assertReadOnly
};

/** @param {Record<string, any>} routes */
function deps(routes) {
	const cwd = tmp();
	const out = /** @type {string[]} */ ([]);
	const f = fakeFetch(routes);
	return {
		cwd,
		out,
		calls: f.calls,
		d: {
			fetch: f.fetch,
			env: { XDG_CACHE_HOME: join(cwd, 'cache'), XDG_CONFIG_HOME: join(cwd, 'config') },
			cwd,
			home: cwd,
			platform: /** @type {const} */ ('linux'),
			packageDir: packageDir({ name: `${scope}/ro`, version: '1.0.0' }),
			out: (/** @type {string} */ t) => out.push(t),
			run: () => assert.fail('no command expected')
		}
	};
}

/** @param {{ manifest: any, files: Record<string, Buffer> }} rel */
const assetRoutes = (rel) => Object.fromEntries(Object.entries(rel.files).map(([n, b]) => [assetUrl(rel.manifest.version, n), b]));

test('ro install: skills, own skill and MCP entry; remove takes them away', async () => {
	const rel = fakeRelease('ro');
	const t = deps({ ...registryRoutes(rel.manifest), ...assetRoutes(rel) });
	assert.equal(await runInstaller(['install', 'zabbix', '--json'], roMode, t.d), 0);
	const mcp = JSON.parse(readFileSync(join(t.cwd, '.mcp.json'), 'utf8'));
	assert.deepEqual(mcp.mcpServers['zabbix-ro'].args.slice(0, 2), ['-y', `${scope}/zabbix-ro@latest`]);
	assert.ok(existsSync(join(t.cwd, '.claude', 'skills', 'zabbix-status', 'SKILL.md')));
	assert.ok(existsSync(join(t.cwd, '.claude', 'skills', 'system-management-skills-ro', 'SKILL.md')));

	assert.equal(await runInstaller(['remove', 'zabbix'], roMode, t.d), 0);
	assert.deepEqual(JSON.parse(readFileSync(join(t.cwd, '.mcp.json'), 'utf8')).mcpServers, {});
	assert.ok(!existsSync(join(t.cwd, '.claude', 'skills', 'zabbix-status')));
	assert.ok(!existsSync(join(t.cwd, '.claude', 'skills', 'system-management-skills-ro')));
});

test('ro install refuses a -ro package naming full assets, and one without our provenance', async () => {
	const full = fakeRelease('full');
	const ro = fakeRelease('ro');
	const mixed = { ...ro.manifest, systemManagementSkills: { ...ro.manifest.systemManagementSkills, assets: full.manifest.systemManagementSkills.assets } };
	const a = deps(registryRoutes(mixed));
	assert.equal(await runInstaller(['install', 'zabbix', '--json'], roMode, a.d), 1);
	assert.match(a.out.join(''), /refused/);

	const b = deps(registryRoutes(ro.manifest, 'https://github.com/someone/else'));
	assert.equal(await runInstaller(['install', 'zabbix', '--json'], roMode, b.d), 1);
	assert.match(b.out.join(''), /someone\/else/);
	assert.ok(!existsSync(join(b.cwd, '.mcp.json')));
	assert.ok(!Object.keys(b.calls).some((u) => u.startsWith('https://github.com/monobilisim')), 'nothing downloaded');
});

test('ro list shows only published -ro packages, also when the search ignores the scope', async () => {
	const ro = fakeRelease('ro');
	const full = fakeRelease('full');
	const t = deps({
		// npmjs.com ignores `scope:` and answers with unrelated packages.
		'https://registry.npmjs.org/-/v1/search?text=scope:system-management-skills&size=250': {
			objects: ['posthog-js', 'skills'].map((name) => ({ package: { name } }))
		},
		...registryRoutes(ro.manifest),
		...registryRoutes(full.manifest)
	});
	assert.equal(await runInstaller(['list', '--json'], roMode, t.d), 0);
	assert.deepEqual(JSON.parse(t.out[0]).map((/** @type {any} */ r) => r.package), [`${scope}/zabbix-ro`]);
});
