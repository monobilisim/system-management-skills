// @ts-check
// Skill folders in an agent's skills directory. Only folders with our marker are ever changed.

import { existsSync, mkdirSync, readdirSync, readFileSync, renameSync, rmSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { isName, markerFile } from './meta.mjs';

/**
 * @typedef {{ rel: string, data: Buffer }} File
 * @typedef {{ skills: Map<string, File[]>, legal: File[] }} Bundle
 * @typedef {{ package: string, version: string, variant?: string, category?: string }} Marker
 */

/**
 * Skills of a release's skills zip. Layout from `just release`: `<category>/skills/<skill>/…`,
 * `<category>/skills-write/<skill>/…` (full only), `LICENSE`, `<category>/LICENSE-APACHE`,
 * `<category>/NOTICE`. A `-ro` bundle with any `skills-write` entry is refused.
 * @param {{ path: string, data: Buffer }[]} entries
 * @param {import('./meta.mjs').Release} r
 * @returns {Bundle}
 */
export function skillsFromZip(entries, r) {
	/** @type {Map<string, File[]>} */
	const skills = new Map();
	/** @type {Map<string, Buffer>} */
	const legal = new Map();
	for (const { path, data } of entries) {
		const parts = path.split('/');
		if (r.variant === 'ro' && parts.includes('skills-write')) {
			throw new Error(`${r.name}: skills zip holds a write skill (${path}); refused`);
		}
		if (parts[0] === r.category && (parts[1] === 'skills' || parts[1] === 'skills-write') && parts.length >= 4) {
			const name = parts[2];
			if (!isName(name)) throw new Error(`${r.name}: bad skill folder "${name}"`);
			const files = skills.get(name) ?? [];
			files.push({ rel: parts.slice(3).join('/'), data });
			skills.set(name, files);
		} else if (path === 'LICENSE' || path === `${r.category}/LICENSE-APACHE` || path === `${r.category}/NOTICE`) {
			legal.set(parts[parts.length - 1], data);
		} else {
			throw new Error(`${r.name}: unexpected file in skills zip: ${path}`);
		}
	}
	for (const [name, files] of skills) {
		if (!files.some((f) => f.rel === 'SKILL.md')) throw new Error(`${r.name}: skill ${name} has no SKILL.md`);
	}
	// Copied Apache-2.0 skills carry upstream's licence and notice; our own skills carry LICENSE.
	const names = legal.has('LICENSE-APACHE') ? ['LICENSE-APACHE', 'NOTICE'] : ['LICENSE'];
	const legalFiles = names.filter((n) => legal.has(n)).map((n) => ({ rel: n, data: /** @type {Buffer} */ (legal.get(n)) }));
	return { skills, legal: legalFiles };
}

/**
 * Our skill folders in `dir`: folder name to marker. Folders without a valid marker are not ours.
 * @param {string} dir
 * @returns {Map<string, Marker>}
 */
export function readMarkers(dir) {
	/** @type {Map<string, Marker>} */
	const out = new Map();
	if (!existsSync(dir)) return out;
	for (const ent of readdirSync(dir, { withFileTypes: true })) {
		if (!ent.isDirectory()) continue;
		try {
			const m = JSON.parse(readFileSync(join(dir, ent.name, markerFile), 'utf8'));
			if (typeof m?.package === 'string' && typeof m?.version === 'string') out.set(ent.name, m);
		} catch {
			// no marker or not ours
		}
	}
	return out;
}

/**
 * Writes one folder through a temporary folder, then swaps it in.
 * @param {string} dir @param {string} name @param {File[]} files @param {Marker} marker
 */
function writeFolder(dir, name, files, marker) {
	const tmp = join(dir, `.${name}.tmp-${process.pid}`);
	rmSync(tmp, { recursive: true, force: true });
	for (const f of files) {
		const p = join(tmp, f.rel);
		mkdirSync(dirname(p), { recursive: true });
		writeFileSync(p, f.data);
	}
	writeFileSync(join(tmp, markerFile), `${JSON.stringify(marker)}\n`);
	rmSync(join(dir, name), { recursive: true, force: true });
	renameSync(tmp, join(dir, name));
}

/**
 * Brings the skills of one package in `dir` to release `r`: writes new and older folders, removes
 * folders the release dropped. Never touches a folder without our marker or of another package.
 * Same version everywhere: writes nothing.
 * @param {string} dir
 * @param {import('./meta.mjs').Release} r
 * @param {Bundle} bundle
 * @param {(msg: string) => void} [log]
 */
export function syncSkills(dir, r, bundle, log = () => {}) {
	mkdirSync(dir, { recursive: true });
	const markers = readMarkers(dir);
	const mine = [...markers].filter(([, m]) => m.package === r.name);
	let written = 0;
	let removed = 0;
	for (const [name, files] of bundle.skills) {
		const marker = markers.get(name);
		if (!marker && existsSync(join(dir, name))) {
			log(`${join(dir, name)} was not written by system-management-skills; left as it is`);
			continue;
		}
		if (marker && marker.package !== r.name) {
			log(`${join(dir, name)} belongs to ${marker.package}; left as it is`);
			continue;
		}
		if (marker?.version === r.version) continue;
		const own = new Set(files.map((f) => f.rel));
		const all = [...files, ...bundle.legal.filter((f) => !own.has(f.rel))];
		writeFolder(dir, name, all, { package: r.name, category: r.category, variant: r.variant, version: r.version });
		written++;
	}
	for (const [name] of mine) {
		if (!bundle.skills.has(name)) {
			rmSync(join(dir, name), { recursive: true, force: true });
			removed++;
		}
	}
	return { written, removed };
}

/**
 * Removes every folder in `dir` whose marker names `pkg`.
 * @param {string} dir @param {string} pkg
 */
export function removeSkills(dir, pkg) {
	let removed = 0;
	for (const [name, m] of readMarkers(dir)) {
		if (m.package !== pkg) continue;
		rmSync(join(dir, name), { recursive: true, force: true });
		removed++;
	}
	return removed;
}

/**
 * Writes the installer's own skill (one folder, one SKILL.md) with our marker.
 * @param {string} dir @param {string} name @param {Buffer} skillMd @param {string} pkg @param {string} version
 */
export function writeOwnSkill(dir, name, skillMd, pkg, version) {
	mkdirSync(dir, { recursive: true });
	const marker = readMarkers(dir).get(name);
	if (!marker && existsSync(join(dir, name))) return false;
	if (marker && (marker.package !== pkg || marker.version === version)) return false;
	writeFolder(dir, name, [{ rel: 'SKILL.md', data: skillMd }], { package: pkg, version });
	return true;
}
