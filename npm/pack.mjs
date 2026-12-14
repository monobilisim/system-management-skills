#!/usr/bin/env node
// @ts-check
// Writes npm packages into dist/npm/. Publishing is CI's job (.github/workflows/release.yml).
//
//   node npm/pack.mjs category <category> <version>   both variants of a release, from
//                                                     dist/<category>/v<version>/SHA256SUMS
//   node npm/pack.mjs installer <version>             system-management-skills and @system-management-skills/ro

import { copyFileSync, existsSync, mkdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { binaryPrefix, isName, parseRelease, repository, scope, skillsAssetName } from './lib/meta.mjs';

const npmDir = dirname(fileURLToPath(import.meta.url));
const repoRoot = dirname(npmDir);
const outRoot = join(repoRoot, 'dist', 'npm');

const common = {
	license: 'MIT',
	type: 'module',
	repository: { type: 'git', url: `git+${repository}.git`, directory: 'npm' },
	homepage: repository,
	engines: { node: '>=22' },
	publishConfig: { access: 'public', provenance: true }
};

/** @param {string} v */
function checkVersion(v) {
	const parts = (v ?? '').split('.');
	if (parts.length !== 3 || !parts.every((p) => p !== '' && [...p].every((c) => c >= '0' && c <= '9'))) {
		throw new Error(`version must be X.Y.Z, got "${v}"`);
	}
}

/**
 * @param {string} dir @param {Record<string, unknown>} pkg @param {string[]} files npm/-relative
 * @param {string} readme @param {Record<string, string>} [renames] npm/-relative source to package path
 */
function writePackage(dir, pkg, files, readme, renames = {}) {
	rmSync(dir, { recursive: true, force: true });
	for (const f of files) {
		const to = join(dir, renames[f] ?? f);
		mkdirSync(dirname(to), { recursive: true });
		copyFileSync(join(npmDir, f), to);
	}
	copyFileSync(join(repoRoot, 'LICENSE'), join(dir, 'LICENSE'));
	writeFileSync(join(dir, 'README.md'), readme);
	writeFileSync(join(dir, 'package.json'), `${JSON.stringify(pkg, null, 2)}\n`);
	console.log(`wrote ${dir}`);
}

/** @param {string} category @param {string} version */
function packCategory(category, version) {
	if (!isName(category) || category.endsWith('-ro') || category === 'installer') throw new Error(`bad category "${category}"`);
	checkVersion(version);
	const sums = join(repoRoot, 'dist', category, `v${version}`, 'SHA256SUMS');
	if (!existsSync(sums)) throw new Error(`${sums} not found: run just dist ${category} ${version} first`);
	/** @type {Record<string, string>} */
	const all = {};
	for (const line of readFileSync(sums, 'utf8').split('\n')) {
		// sha256sum format: 64 hex characters, two spaces (or space and *), file name
		const sha = line.slice(0, 64);
		let name = line.slice(64).trim();
		if (name.startsWith('*')) name = name.slice(1);
		if (sha.length === 64 && name) all[name] = sha;
	}
	const launcherFiles = ['bin/launcher.mjs', 'lib/meta.mjs', 'lib/fetch.mjs', 'lib/release.mjs', 'lib/skills.mjs', 'lib/zip.mjs', 'lib/launcher.mjs'];
	for (const variant of /** @type {const} */ (['full', 'ro'])) {
		const short = variant === 'ro' ? `${category}-ro` : category;
		const r = { category, variant, version };
		/** @type {Record<string, string>} */
		const assets = {};
		for (const [name, sha] of Object.entries(all)) {
			if (name === skillsAssetName(r) || (name.startsWith(binaryPrefix(r)) && !name.endsWith('.json'))) assets[name] = sha;
		}
		const pkg = {
			name: `${scope}/${short}`,
			version,
			description: `${category} MCP server and skills, ${variant === 'ro' ? 'reads only' : 'reads and writes'}: runs GitHub release ${category}/v${version}`,
			...common,
			bin: { [short]: 'bin/launcher.mjs' },
			systemManagementSkills: { kind: 'category', category, variant, tag: `${category}/v${version}`, assets }
		};
		parseRelease(pkg); // the launcher refuses what fails here, so the pack does too
		const readme = `# ${pkg.name}

${pkg.description}.

Install through the installer: \`npx system-management-skills@latest install ${short}\`${variant === 'ro' ? ` or \`npx @system-management-skills/ro@latest install ${category}\`` : ''}.

This package holds no binary and no skill. At start it downloads the files of GitHub release
\`${category}/v${version}\` from ${repository}/releases, checks each against the SHA-256 in
\`package.json\`, and runs the binary. Setup and config: ${repository}/tree/main/${category}.
`;
		writePackage(join(outRoot, short), pkg, launcherFiles, readme);
	}
}

/** @param {string} version */
function packInstallers(version) {
	checkVersion(version);
	const lib = ['meta', 'fetch', 'release', 'skills', 'zip', 'registry', 'agents', 'installer'].map((m) => `lib/${m}.mjs`);
	const full = {
		name: 'system-management-skills',
		version,
		description: 'Lists and installs the latest system-management-skills categories: skills and MCP servers, full or read-only.',
		...common,
		bin: { 'system-management-skills': 'bin/installer.mjs' },
		systemManagementSkills: { kind: 'installer' }
	};
	writePackage(join(outRoot, 'system-management-skills'), full, ['bin/installer.mjs', 'skill/full/SKILL.md', ...lib], `# system-management-skills

${full.description}

\`\`\`
npx system-management-skills@latest list
npx system-management-skills@latest install zabbix-ro
\`\`\`

Read-only only: \`@system-management-skills/ro\`. Source: ${repository}.
`, { 'skill/full/SKILL.md': 'skill/SKILL.md' });
	const ro = {
		name: `${scope}/ro`,
		version,
		description: 'Lists and installs the latest read-only system-management-skills categories. Never installs a variant that writes.',
		...common,
		bin: { 'system-management-skills-ro': 'bin/installer-ro.mjs' },
		systemManagementSkills: { kind: 'installer' }
	};
	writePackage(join(outRoot, 'ro'), ro, ['bin/installer-ro.mjs', 'skill/ro/SKILL.md', ...lib], `# @system-management-skills/ro

${ro.description}

\`\`\`
npx @system-management-skills/ro@latest list
npx @system-management-skills/ro@latest install zabbix
\`\`\`

Source: ${repository}.
`, { 'skill/ro/SKILL.md': 'skill/SKILL.md' });
}

const [kind, ...args] = process.argv.slice(2);
try {
	if (kind === 'category' && args.length === 2) packCategory(args[0], args[1]);
	else if (kind === 'installer' && args.length === 1) packInstallers(args[0]);
	else throw new Error('usage: pack.mjs category <category> <version> | pack.mjs installer <version>');
} catch (e) {
	console.error(e instanceof Error ? e.message : e);
	process.exitCode = 1;
}
