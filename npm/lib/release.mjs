// @ts-check
// Release assets in the user's cache: downloaded once from GitHub Releases, checked every use.

import { createHash } from 'node:crypto';
import { existsSync, mkdirSync, readdirSync, readFileSync, renameSync, rmSync, statSync, writeFileSync } from 'node:fs';
import { homedir } from 'node:os';
import { join } from 'node:path';
import { download } from './fetch.mjs';
import { binaryPrefix, platforms, releaseBase, repository, shortName } from './meta.mjs';

/** @param {Buffer} data */
export function sha256(data) {
	return createHash('sha256').update(data).digest('hex');
}

/**
 * @param {NodeJS.ProcessEnv} env @param {NodeJS.Platform} platform @param {string} [home]
 */
export function cacheRoot(env, platform, home = homedir()) {
	if (platform === 'win32') return join(env.LOCALAPPDATA || join(home, 'AppData', 'Local'), 'system-management-skills', 'Cache');
	if (platform === 'darwin') return join(home, 'Library', 'Caches', 'system-management-skills');
	return join(env.XDG_CACHE_HOME || join(home, '.cache'), 'system-management-skills');
}

/**
 * The binary asset of `r` for this platform.
 * @param {import('./meta.mjs').Release} r @param {string} platform @param {string} arch
 */
export function binaryAsset(r, platform, arch) {
	const goos = platforms[`${platform}/${arch}`];
	const name = goos && `${binaryPrefix(r)}${goos[0]}_${goos[1]}${goos[0] === 'windows' ? '.exe' : ''}`;
	if (!name || !(name in r.assets)) {
		const cmd = `${r.category}${r.variant === 'ro' ? '-ro' : ''}`;
		const mod = repository.replace('https://', '');
		throw new Error(
			`${r.name} ${r.version} has no binary for ${platform}/${arch}. Build it: go install ${mod}/${r.category}/cmd/${cmd}@v${r.version}`
		);
	}
	return name;
}

/**
 * Path of a checked asset: from the cache when its SHA-256 matches, else downloaded from the
 * GitHub release of `r` and checked. A mismatch is deleted and never used.
 * @param {import('./meta.mjs').Release} r
 * @param {string} asset
 * @param {{ root: string, fetch?: typeof globalThis.fetch }} opts
 */
export async function ensureAsset(r, asset, { root, fetch }) {
	const want = r.assets[asset];
	if (!want) throw new Error(`${r.name} ${r.version} lists no asset ${asset}`);
	const dir = join(root, shortName(r.name), r.version);
	const file = join(dir, asset);
	if (existsSync(file)) {
		if (sha256(readFileSync(file)) === want) return file;
		rmSync(file, { force: true });
	}
	const data = await download(`${releaseBase}/${encodeURIComponent(r.tag)}/${asset}`, { fetch });
	if (sha256(data) !== want) throw new Error(`${asset}: SHA-256 does not match ${r.name} ${r.version}; not used`);
	mkdirSync(dir, { recursive: true });
	const tmp = `${file}.tmp-${process.pid}`;
	writeFileSync(tmp, data, { mode: 0o755 });
	renameSync(tmp, file);
	return file;
}

/**
 * Keeps the current and the newest other version of one package in the cache; deletes the rest.
 * @param {string} root @param {import('./meta.mjs').Release} r
 */
export function pruneCache(root, r) {
	const dir = join(root, shortName(r.name));
	if (!existsSync(dir)) return;
	const others = readdirSync(dir)
		.filter((v) => v !== r.version)
		.map((v) => ({ v, t: statSync(join(dir, v)).mtimeMs }))
		.sort((a, b) => b.t - a.t);
	for (const { v } of others.slice(1)) rmSync(join(dir, v), { recursive: true, force: true });
}
