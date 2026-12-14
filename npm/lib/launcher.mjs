// @ts-check
// Launcher of `@system-management-skills/<category>[-ro]`: runs the GitHub release its npm version
// names. Standard output belongs to MCP: everything here writes to standard error only.

import { spawn } from 'node:child_process';
import { readFileSync } from 'node:fs';
import { join, resolve } from 'node:path';
import { assertReadOnly, parseRelease, skillsAssetName } from './meta.mjs';
import { binaryAsset, cacheRoot, ensureAsset, pruneCache } from './release.mjs';
import { skillsFromZip, syncSkills } from './skills.mjs';
import { readZip } from './zip.mjs';

/**
 * Removes `--skills-dir <path>` (or `--skills-dir=<path>`) from the arguments; the rest go to the
 * binary unchanged.
 * @param {string[]} argv
 */
export function takeSkillsDir(argv) {
	/** @type {string | undefined} */
	let skillsDir;
	const rest = [];
	for (let i = 0; i < argv.length; i++) {
		const a = argv[i];
		if (a === '--skills-dir') skillsDir = argv[++i];
		else if (a.startsWith('--skills-dir=')) skillsDir = a.slice('--skills-dir='.length);
		else rest.push(a);
	}
	return { skillsDir, rest };
}

/**
 * Checks the package, gets the release binary (and skills), syncs skills, returns the binary path
 * and its arguments. Does not start it.
 * @param {string[]} argv
 * @param {{ packageDir: string, fetch?: typeof globalThis.fetch, env?: NodeJS.ProcessEnv,
 *   platform?: NodeJS.Platform, arch?: string, home?: string, log?: (msg: string) => void }} opts
 */
export async function prepare(argv, opts) {
	const { packageDir, fetch = globalThis.fetch, env = process.env, platform = process.platform, arch = process.arch } = opts;
	const log = opts.log ?? ((m) => process.stderr.write(`system-management-skills: ${m}\n`));
	const r = parseRelease(JSON.parse(readFileSync(join(packageDir, 'package.json'), 'utf8')));
	if (r.variant === 'ro' || r.name.endsWith('-ro')) assertReadOnly(r);
	const root = cacheRoot(env, platform, opts.home);
	const bin = await ensureAsset(r, binaryAsset(r, platform, arch), { root, fetch });
	const { skillsDir, rest } = takeSkillsDir(argv);
	if (skillsDir) {
		// A skills problem is reported, never a reason to keep the server down.
		try {
			const zip = await ensureAsset(r, skillsAssetName(r), { root, fetch });
			const res = syncSkills(resolve(skillsDir), r, skillsFromZip(readZip(readFileSync(zip)), r), log);
			if (res.written || res.removed) log(`skills of ${r.name} ${r.version}: ${res.written} written, ${res.removed} removed`);
		} catch (e) {
			log(`skills not updated: ${e instanceof Error ? e.message : e}`);
		}
	}
	pruneCache(root, r);
	return { bin, args: rest, release: r };
}

/**
 * @param {string[]} argv
 * @param {string} packageDir
 */
export async function main(argv, packageDir) {
	let prepared;
	try {
		prepared = await prepare(argv, { packageDir });
	} catch (e) {
		process.stderr.write(`system-management-skills: ${e instanceof Error ? e.message : e}\n`);
		process.exit(1);
	}
	const child = spawn(prepared.bin, prepared.args, { stdio: 'inherit' });
	for (const sig of /** @type {const} */ (['SIGINT', 'SIGTERM', 'SIGHUP'])) {
		process.on(sig, () => child.kill(sig));
	}
	child.on('error', (e) => {
		process.stderr.write(`system-management-skills: ${prepared.bin}: ${e.message}\n`);
		process.exit(1);
	});
	child.on('exit', (code, signal) => process.exit(code ?? (signal ? 1 : 0)));
}
