// @ts-check
// Installer shared by `system-management-skills` and `@system-management-skills/ro`. What an entry
// point may list and install comes from its Mode, fixed in its own bin file.

import { spawnSync } from 'node:child_process';
import { existsSync, readFileSync } from 'node:fs';
import { homedir } from 'node:os';
import { join } from 'node:path';
import { agents, isOurEntry, serverEntry } from './agents.mjs';
import { registryUrl } from './fetch.mjs';
import { parseRelease, scope, shortName, skillsAssetName } from './meta.mjs';
import { latest, provenanceProblem, scopePackages } from './registry.mjs';
import { cacheRoot, ensureAsset } from './release.mjs';
import { readMarkers, removeSkills, skillsFromZip, syncSkills, writeOwnSkill } from './skills.mjs';
import { readZip } from './zip.mjs';

/**
 * @typedef {object} Mode
 * @property {string} pkg                               this installer's npm package
 * @property {string} skill                             this installer's own skill folder
 * @property {(arg: string) => string} packageFor       category argument to package name
 * @property {(name: string) => boolean} lists          package names this entry point handles
 * @property {(r: import('./meta.mjs').Release) => void} accept   throws when it must not install r
 *
 * @typedef {object} Deps
 * @property {typeof globalThis.fetch} fetch
 * @property {NodeJS.ProcessEnv} env
 * @property {string} cwd
 * @property {string} home
 * @property {NodeJS.Platform} platform
 * @property {string} packageDir                        this installer's package folder
 * @property {(text: string) => void} out
 * @property {(cmd: string, args: string[]) => void} run
 */

const usage = `Usage:
  list                                   categories, latest version, installed version and variant
  show <category>                        README of the latest release
  install <category...> [--scope project|user] [--config <file>]
  update [category...]                   installed categories to latest
  remove <category...>                   only what this installer wrote
  doctor                                 installed, outdated, MCP entries, provenance, config file
Options: --agent claude (default), --scope project (default) | user, --json`;

/** @param {string[]} argv */
function parseArgs(argv) {
	/** @type {{ command?: string, names: string[], json: boolean, agent: string, scope: string, config?: string }} */
	const o = { names: [], json: false, agent: 'claude', scope: 'project' };
	for (let i = 0; i < argv.length; i++) {
		const a = argv[i];
		if (a === '--json') o.json = true;
		else if (a === '--agent') o.agent = argv[++i];
		else if (a === '--scope') o.scope = argv[++i];
		else if (a === '--config') o.config = argv[++i];
		else if (a.startsWith('--')) throw new Error(`unknown option ${a}\n${usage}`);
		else if (!o.command) o.command = a;
		else o.names.push(a);
	}
	if (!agents[o.agent]) throw new Error(`agent "${o.agent}" is not supported yet; supported: ${Object.keys(agents).join(', ')}`);
	if (o.scope !== 'project' && o.scope !== 'user') throw new Error(`--scope is project or user`);
	return o;
}

/** @param {string} category @param {Deps} d */
function defaultConfig(category, d) {
	const base =
		d.platform === 'win32'
			? d.env.APPDATA || join(d.home, 'AppData', 'Roaming')
			: d.platform === 'darwin'
				? join(d.home, 'Library', 'Application Support')
				: d.env.XDG_CONFIG_HOME || join(d.home, '.config');
	return join(base, 'system-management-skills', `${category}.toml`);
}

/** @param {unknown} e */
const message = (e) => (e instanceof Error ? e.message : String(e));

/**
 * @param {string[]} argv
 * @param {Mode} mode
 * @param {Partial<Deps>} [deps]
 * @returns {Promise<number>} exit code
 */
export async function runInstaller(argv, mode, deps = {}) {
	/** @type {Deps} */
	const d = {
		fetch: globalThis.fetch,
		env: process.env,
		cwd: process.cwd(),
		home: homedir(),
		platform: process.platform,
		packageDir: '.',
		out: (t) => process.stdout.write(`${t}\n`),
		run: (cmd, args) => {
			const res = spawnSync(cmd, args, { stdio: 'inherit', shell: process.platform === 'win32' });
			if (res.status !== 0) throw new Error(`${cmd} ${args.slice(0, 2).join(' ')} failed`);
		},
		...deps
	};
	const o = parseArgs(argv);
	const agent = agents[o.agent];
	const ctx = { cwd: d.cwd, home: d.home, run: d.run };
	const registry = registryUrl(d.env);
	const skillsDir = agent.skillsDir(o.scope, ctx);
	const root = cacheRoot(d.env, d.platform, d.home);
	const own = JSON.parse(readFileSync(join(d.packageDir, 'package.json'), 'utf8'));
	/** @param {unknown} value @param {() => string} text */
	const print = (value, text) => d.out(o.json ? JSON.stringify(value, null, 2) : text());

	/** Latest checked release of `name`: parsed, allowed by this entry point, provenance from us. @param {string} name */
	const checkedLatest = async (name) => {
		const { manifest, readme } = await latest(registry, name, d.fetch);
		const r = parseRelease(manifest);
		mode.accept(r);
		const problem = await provenanceProblem(manifest, d.fetch);
		if (problem) throw new Error(`${problem}; refused`);
		return { r, manifest, readme };
	};

	/** Category packages installed in this scope that this entry point handles. */
	const installed = () => {
		/** @type {Map<string, string>} */
		const out = new Map();
		for (const [, m] of readMarkers(skillsDir)) {
			if (m.category && mode.lists(m.package)) out.set(m.package, m.version);
		}
		return out;
	};

	/** @param {import('./meta.mjs').Release} r */
	const syncFrom = async (r) => {
		const zip = await ensureAsset(r, skillsAssetName(r), { root, fetch: d.fetch });
		return syncSkills(skillsDir, r, skillsFromZip(readZip(readFileSync(zip)), r));
	};

	const refreshOwnSkill = () => {
		const md = readFileSync(join(d.packageDir, 'skill', 'SKILL.md'));
		writeOwnSkill(skillsDir, mode.skill, md, mode.pkg, own.version);
	};

	switch (o.command) {
		case 'list': {
			const have = installed();
			const names = (await scopePackages(registry, d.fetch)).filter(mode.lists);
			const found = await Promise.all(
				names.map(async (name) => {
					try {
						const { manifest } = await latest(registry, name, d.fetch);
						if (manifest?.systemManagementSkills?.kind !== 'category') return [];
						const r = parseRelease(manifest);
						mode.accept(r);
						return [{ package: name, category: r.category, variant: r.variant, latest: r.version, installed: have.get(name) ?? null }];
					} catch (e) {
						// A planned category not published yet.
						if (/** @type {{ status?: number }} */ (e).status === 404) return [];
						return [{ package: name, refused: message(e) }];
					}
				})
			);
			const rows = found.flat();
			print(rows, () =>
				rows.length
					? rows
							.map((r) =>
								'refused' in r
									? `${r.package}  refused: ${r.refused}`
									: `${r.package}  ${r.variant}  latest ${r.latest}  installed ${r.installed ?? '-'}`
							)
							.join('\n')
					: 'no categories published yet'
			);
			return 0;
		}
		case 'show': {
			if (o.names.length !== 1) throw new Error(`show takes one category\n${usage}`);
			const { r, manifest, readme } = await checkedLatest(mode.packageFor(o.names[0]));
			print({ package: r.name, version: r.version, variant: r.variant, description: manifest.description ?? '', readme }, () =>
				[`${r.name} ${r.version} (${r.variant})`, manifest.description ?? '', '', readme].join('\n')
			);
			return 0;
		}
		case 'install': {
			if (o.names.length === 0) throw new Error(`install takes one or more categories\n${usage}`);
			if (o.config && o.names.length > 1) throw new Error('--config goes with one category at a time');
			const results = [];
			let code = 0;
			for (const arg of o.names) {
				try {
					const { r } = await checkedLatest(mode.packageFor(arg));
					const sibling = r.variant === 'ro' ? `${scope}/${r.category}` : `${scope}/${r.category}-ro`;
					const servers = agent.mcpServers(o.scope, ctx);
					if ([...readMarkers(skillsDir).values()].some((m) => m.package === sibling) || isOurEntry(servers[shortName(sibling)], sibling)) {
						throw new Error(`${sibling} is installed in this scope; run remove ${shortName(sibling)} first`);
					}
					const key = shortName(r.name);
					if (servers[key] && !isOurEntry(servers[key], r.name)) {
						throw new Error(`MCP server "${key}" exists and was not written by this installer; left as it is`);
					}
					const sync = await syncFrom(r);
					refreshOwnSkill();
					const config = o.config ?? defaultConfig(r.category, d);
					agent.addServer(o.scope, key, serverEntry(r.name, config, skillsDir, d.platform), ctx);
					results.push({ package: r.name, version: r.version, skills: sync, config, configExists: existsSync(config) });
				} catch (e) {
					code = 1;
					results.push({ package: arg, error: message(e) });
				}
			}
			print(results, () =>
				results
					.map((x) =>
						'error' in x
							? `${x.package}: ${x.error}`
							: `${x.package} ${x.version} installed: ${x.skills.written} skills written. Config: ${x.config}${x.configExists ? '' : ' (missing: create it from the category README)'}`
					)
					.join('\n')
			);
			return code;
		}
		case 'update': {
			const wanted = new Set(o.names.map(mode.packageFor));
			const results = [];
			let code = 0;
			for (const [name, version] of installed()) {
				if (wanted.size && !wanted.has(name)) continue;
				try {
					const { r } = await checkedLatest(name);
					const sync = await syncFrom(r);
					results.push({ package: name, from: version, to: r.version, skills: sync });
				} catch (e) {
					code = 1;
					results.push({ package: name, error: message(e) });
				}
			}
			if (results.length) refreshOwnSkill();
			print(results, () =>
				results.length
					? results.map((x) => ('error' in x ? `${x.package}: ${x.error}` : `${x.package} ${x.from} -> ${x.to}`)).join('\n')
					: 'nothing installed'
			);
			return code;
		}
		case 'remove': {
			if (o.names.length === 0) throw new Error(`remove takes one or more categories\n${usage}`);
			const results = [];
			for (const arg of o.names) {
				const name = mode.packageFor(arg);
				const skills = removeSkills(skillsDir, name);
				const key = shortName(name);
				const entry = agent.mcpServers(o.scope, ctx)[key];
				const server = isOurEntry(entry, name);
				if (server) agent.removeServer(o.scope, key, ctx);
				results.push({ package: name, skillsRemoved: skills, serverRemoved: server });
			}
			if (installed().size === 0) removeSkills(skillsDir, mode.pkg);
			print(results, () => results.map((x) => `${x.package}: ${x.skillsRemoved} skills removed, MCP server ${x.serverRemoved ? 'removed' : 'not found'}`).join('\n'));
			return 0;
		}
		case 'doctor': {
			const servers = agent.mcpServers(o.scope, ctx);
			const rows = [];
			let code = 0;
			for (const [name, version] of installed()) {
				const entry = servers[shortName(name)];
				const row = { package: name, installed: version, latest: /** @type {string | null} */ (null), server: isOurEntry(entry, name), config: /** @type {string | null} */ (null), configExists: false, problems: /** @type {string[]} */ ([]) };
				if (row.server) {
					const i = entry.args.indexOf('--config');
					row.config = i >= 0 ? entry.args[i + 1] : null;
					row.configExists = row.config ? existsSync(row.config) : false;
				}
				try {
					const { r } = await checkedLatest(name);
					row.latest = r.version;
				} catch (e) {
					row.problems.push(message(e));
				}
				if (!row.server) row.problems.push('MCP server entry missing: run install again');
				if (row.config && !row.configExists) row.problems.push(`config file missing: ${row.config}`);
				if (row.latest && row.latest !== version) row.problems.push(`skills behind: run update`);
				if (row.problems.length) code = 1;
				rows.push(row);
			}
			print(rows, () =>
				rows.length
					? rows.map((x) => `${x.package} ${x.installed} (latest ${x.latest ?? '?'}): ${x.problems.length ? x.problems.join('; ') : 'ok'}`).join('\n')
					: 'nothing installed'
			);
			return code;
		}
		default:
			d.out(usage);
			return o.command ? 1 : 0;
	}
}
