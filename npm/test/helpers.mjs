// @ts-check
// Fakes for the npm tests: zip writer, release, registry and GitHub. Nothing reaches a network.

import { createHash } from 'node:crypto';
import { mkdtempSync, mkdirSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { deflateRawSync } from 'node:zlib';

/** @param {Buffer} b */
export const sha = (b) => createHash('sha256').update(b).digest('hex');

export const tmp = () => mkdtempSync(join(tmpdir(), 'sms-npm-'));

/** Zip with deflate entries (CRC left 0: our reader does not check it). @param {Record<string, string>} files */
export function makeZip(files) {
	const locals = [];
	const centrals = [];
	let offset = 0;
	for (const [path, text] of Object.entries(files)) {
		const name = Buffer.from(path);
		const data = Buffer.from(text);
		const comp = deflateRawSync(data);
		const local = Buffer.alloc(30);
		local.writeUInt32LE(0x04034b50, 0);
		local.writeUInt16LE(8, 8);
		local.writeUInt32LE(comp.length, 18);
		local.writeUInt32LE(data.length, 22);
		local.writeUInt16LE(name.length, 26);
		const central = Buffer.alloc(46);
		central.writeUInt32LE(0x02014b50, 0);
		central.writeUInt16LE(8, 10);
		central.writeUInt32LE(comp.length, 20);
		central.writeUInt32LE(data.length, 24);
		central.writeUInt16LE(name.length, 28);
		central.writeUInt32LE(offset, 42);
		locals.push(local, name, comp);
		centrals.push(central, name);
		offset += 30 + name.length + comp.length;
	}
	const cd = Buffer.concat(centrals);
	const end = Buffer.alloc(22);
	end.writeUInt32LE(0x06054b50, 0);
	end.writeUInt16LE(Object.keys(files).length, 8);
	end.writeUInt16LE(Object.keys(files).length, 10);
	end.writeUInt32LE(cd.length, 12);
	end.writeUInt32LE(offset, 16);
	return Buffer.concat([...locals, cd, end]);
}

/**
 * Release files of one variant and the package.json that names them.
 * @param {'full' | 'ro'} variant @param {{ version?: string, zip?: Record<string, string> }} [o]
 */
export function fakeRelease(variant, o = {}) {
	const version = o.version ?? '0.1.0';
	const short = variant === 'ro' ? 'zabbix-ro' : 'zabbix';
	const bin = Buffer.from(`#!/bin/sh\necho ${short} ${version}\n`);
	const zip = makeZip(
		o.zip ?? {
			LICENSE: 'MIT',
			'zabbix/LICENSE-APACHE': 'Apache',
			'zabbix/NOTICE': 'notice',
			'zabbix/skills/zabbix-status/SKILL.md': `status ${version}`,
			...(variant === 'full' ? { 'zabbix/skills-write/zabbix-ack/SKILL.md': 'ack' } : {})
		}
	);
	/** @type {Record<string, Buffer>} */
	const files = { [`${short}_${version}_linux_amd64`]: bin, [`${short}-skills_${version}.zip`]: zip };
	const manifest = {
		name: `@system-management-skills/${short}`,
		version,
		systemManagementSkills: {
			kind: 'category',
			category: 'zabbix',
			variant,
			tag: `zabbix/v${version}`,
			assets: Object.fromEntries(Object.entries(files).map(([n, b]) => [n, sha(b)]))
		}
	};
	return { manifest, files };
}

/** @param {any} manifest */
export function packageDir(manifest) {
	const dir = tmp();
	mkdirSync(join(dir, 'skill'));
	writeFileSync(join(dir, 'package.json'), JSON.stringify(manifest));
	writeFileSync(join(dir, 'skill', 'SKILL.md'), 'installer skill');
	return dir;
}

/**
 * fetch over in-memory routes; counts calls per URL.
 * @param {Record<string, Buffer | object>} routes
 */
export function fakeFetch(routes) {
	/** @type {Record<string, number>} */
	const calls = {};
	/** @type {typeof globalThis.fetch} */
	const fetch = async (input) => {
		const url = String(input);
		calls[url] = (calls[url] ?? 0) + 1;
		const body = routes[url];
		if (body === undefined) return new Response('not found', { status: 404 });
		return Buffer.isBuffer(body) ? new Response(body) : Response.json(body);
	};
	return { fetch, calls };
}

/** Release download URL of an asset. @param {string} version @param {string} asset */
export const assetUrl = (version, asset) =>
	`https://github.com/monobilisim/system-management-skills/releases/download/zabbix%2Fv${version}/${asset}`;

/**
 * Registry packument with provenance for a manifest.
 * @param {any} manifest @param {string} [repo]
 */
export function registryRoutes(manifest, repo = 'https://github.com/monobilisim/system-management-skills') {
	const att = `https://registry.npmjs.org/-/npm/v1/attestations/${manifest.name}@${manifest.version}`;
	const statement = {
		subject: [{ name: `pkg:npm/${manifest.name.replace('@', '%40')}@${manifest.version}` }],
		predicate: { buildDefinition: { externalParameters: { workflow: { repository: repo } } } }
	};
	return {
		[`https://registry.npmjs.org/${manifest.name.replace('/', '%2F')}`]: {
			'dist-tags': { latest: manifest.version },
			versions: { [manifest.version]: { ...manifest, dist: { attestations: { url: att } } } },
			readme: 'readme'
		},
		[att]: {
			attestations: [
				{
					predicateType: 'https://slsa.dev/provenance/v1',
					bundle: { dsseEnvelope: { payload: Buffer.from(JSON.stringify(statement)).toString('base64') } }
				}
			]
		}
	};
}
