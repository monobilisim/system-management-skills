// @ts-check
import assert from 'node:assert/strict';
import { existsSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { test } from 'node:test';
import { prepare } from '../lib/launcher.mjs';
import { assetUrl, fakeFetch, fakeRelease, packageDir, tmp } from './helpers.mjs';

/** @param {{ manifest: any, files: Record<string, Buffer> }} rel @param {Record<string, Buffer>} [override] */
function setup(rel, override = {}) {
	const files = { ...rel.files, ...override };
	const routes = Object.fromEntries(Object.entries(files).map(([n, b]) => [assetUrl(rel.manifest.version, n), b]));
	const home = tmp();
	const logs = /** @type {string[]} */ ([]);
	const f = fakeFetch(routes);
	const opts = { packageDir: packageDir(rel.manifest), fetch: f.fetch, env: { XDG_CACHE_HOME: join(home, 'cache') }, platform: /** @type {const} */ ('linux'), arch: 'x64', home, log: (/** @type {string} */ m) => logs.push(m) };
	return { opts, calls: f.calls, home, logs };
}

test('runs the release binary, syncs skills once, keeps unmarked folders', async () => {
	const rel = fakeRelease('ro');
	const { opts, calls, home } = setup(rel);
	const skills = join(home, 'skills');
	mkdirSync(join(skills, 'mine'), { recursive: true });
	writeFileSync(join(skills, 'mine', 'SKILL.md'), 'hand written');

	const first = await prepare(['--config', 'c.toml', '--skills-dir', skills], opts);
	assert.deepEqual(first.args, ['--config', 'c.toml']);
	assert.equal(readFileSync(first.bin, 'utf8'), rel.files['zabbix-ro_0.1.0_linux_amd64'].toString());
	assert.equal(readFileSync(join(skills, 'zabbix-status', 'SKILL.md'), 'utf8'), 'status 0.1.0');
	assert.ok(existsSync(join(skills, 'zabbix-status', 'LICENSE-APACHE')));

	await prepare(['--skills-dir', skills], opts);
	assert.ok(Object.values(calls).every((n) => n === 1), 'cached release is not downloaded again');
	assert.equal(readFileSync(join(skills, 'mine', 'SKILL.md'), 'utf8'), 'hand written');
});

test('newer release replaces its skills and drops removed ones', async () => {
	const home = tmp();
	const skills = join(home, 'skills');
	const v1 = setup(fakeRelease('ro'));
	await prepare(['--skills-dir', skills], v1.opts);
	const v2 = setup(fakeRelease('ro', { version: '0.2.0', zip: { 'zabbix/skills/zabbix-health/SKILL.md': 'health' } }));
	await prepare(['--skills-dir', skills], v2.opts);
	assert.ok(!existsSync(join(skills, 'zabbix-status')));
	assert.equal(readFileSync(join(skills, 'zabbix-health', 'SKILL.md'), 'utf8'), 'health');
});

test('SHA-256 mismatch: nothing is kept, nothing runs', async () => {
	const rel = fakeRelease('ro');
	const { opts, home } = setup(rel, { 'zabbix-ro_0.1.0_linux_amd64': Buffer.from('tampered') });
	await assert.rejects(prepare([], opts), /SHA-256 does not match/);
	assert.ok(!existsSync(join(home, 'cache', 'system-management-skills', 'zabbix-ro', '0.1.0', 'zabbix-ro_0.1.0_linux_amd64')));
});

test('-ro package refuses full assets and write skills', async () => {
	const full = fakeRelease('full');
	const ro = fakeRelease('ro');
	const mixed = { ...ro.manifest, systemManagementSkills: { ...ro.manifest.systemManagementSkills, assets: { ...ro.manifest.systemManagementSkills.assets, ...full.manifest.systemManagementSkills.assets } } };
	await assert.rejects(prepare([], setup({ manifest: mixed, files: ro.files }).opts), /not a ro asset/);

	const writes = fakeRelease('ro', { zip: { 'zabbix/skills-write/zabbix-ack/SKILL.md': 'ack' } });
	const { opts, home, logs } = setup(writes);
	await prepare(['--skills-dir', join(home, 'skills')], opts);
	assert.ok(!existsSync(join(home, 'skills', 'zabbix-ack')));
	assert.match(logs.join('\n'), /holds a write skill/);
});
