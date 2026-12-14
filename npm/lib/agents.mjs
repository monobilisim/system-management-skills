// @ts-check
// Where each agent keeps skills and MCP servers. Claude Code only for now; Codex, Copilot and
// Gemini CLI come after their docs are checked (ROADMAP.md, P2b).

import { existsSync, readFileSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';

/**
 * @typedef {{ cwd: string, home: string, run: (cmd: string, args: string[]) => void }} Ctx
 * @typedef {{ command: string, args: string[] }} Entry
 * @typedef {object} Agent
 * @property {(scope: string, ctx: Ctx) => string} skillsDir
 * @property {(scope: string, ctx: Ctx) => Record<string, any>} mcpServers
 * @property {(scope: string, key: string, entry: Entry, ctx: Ctx) => void} addServer
 * @property {(scope: string, key: string, ctx: Ctx) => void} removeServer
 */

/** @param {string} file */
function readJson(file) {
	return existsSync(file) ? JSON.parse(readFileSync(file, 'utf8')) : {};
}

/** @type {Agent} */
const claude = {
	skillsDir: (scope, { cwd, home }) => join(scope === 'user' ? home : cwd, '.claude', 'skills'),
	// Project: `.mcp.json`, written here. User: `~/.claude.json`, read here but changed only
	// through `claude mcp`, which owns that file.
	mcpServers: (scope, { cwd, home }) => readJson(scope === 'user' ? join(home, '.claude.json') : join(cwd, '.mcp.json')).mcpServers ?? {},
	addServer(scope, key, entry, ctx) {
		if (scope === 'user') {
			ctx.run('claude', ['mcp', 'add-json', '--scope', 'user', key, JSON.stringify({ type: 'stdio', ...entry })]);
			return;
		}
		const file = join(ctx.cwd, '.mcp.json');
		const doc = readJson(file);
		doc.mcpServers = { ...doc.mcpServers, [key]: entry };
		writeFileSync(file, `${JSON.stringify(doc, null, 2)}\n`);
	},
	removeServer(scope, key, ctx) {
		if (scope === 'user') {
			ctx.run('claude', ['mcp', 'remove', '--scope', 'user', key]);
			return;
		}
		const file = join(ctx.cwd, '.mcp.json');
		const doc = readJson(file);
		if (!doc.mcpServers?.[key]) return;
		delete doc.mcpServers[key];
		writeFileSync(file, `${JSON.stringify(doc, null, 2)}\n`);
	}
};

/** @type {Record<string, Agent>} */
export const agents = { claude };

/**
 * MCP entry that runs the latest release of `pkg` through npx.
 * @param {string} pkg @param {string} config @param {string} skillsDir @param {NodeJS.Platform} platform
 * @returns {Entry}
 */
export function serverEntry(pkg, config, skillsDir, platform) {
	const args = ['-y', `${pkg}@latest`, '--config', config, '--skills-dir', skillsDir];
	return platform === 'win32' ? { command: 'cmd', args: ['/c', 'npx', ...args] } : { command: 'npx', args };
}

/** Our entry for `pkg`: never touch an entry someone else wrote under the same key. @param {any} entry @param {string} pkg */
export function isOurEntry(entry, pkg) {
	return Array.isArray(entry?.args) && entry.args.includes(`${pkg}@latest`);
}
