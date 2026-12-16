// @ts-check
// Names, release shape and the read-only rule shared by the launcher and the installers.

export const scope = '@system-management-skills';
export const repository = 'https://github.com/monobilisim/system-management-skills';
export const releaseBase = `${repository}/releases/download`;
export const markerFile = '.system-management-skills.json';

/**
 * Planned categories (ROADMAP.md). `list` reads their packages by name: npm's search ignores
 * `scope:`, so the scope search alone finds nothing. A category missing here still shows up when
 * a registry's search finds it.
 */
export const categories = [
	'zabbix',
	'active-directory',
	'microsoft-graph',
	'linux',
	'windows-server',
	'microsoft-iis',
	'nginx',
	'caddy',
	'php',
	'docker',
	'kubernetes',
	'checkpoint'
];

/** Node platform/arch to the Go os/arch of the release binaries. */
export const platforms = /** @type {Record<string, [string, string]>} */ ({
	'linux/x64': ['linux', 'amd64'],
	'linux/arm64': ['linux', 'arm64'],
	'win32/x64': ['windows', 'amd64'],
	'win32/arm64': ['windows', 'arm64'],
	'darwin/arm64': ['darwin', 'arm64']
});

/**
 * @typedef {object} Release
 * @property {string} name      npm package name, `@system-management-skills/<category>[-ro]`
 * @property {string} version   X.Y.Z, same as the GitHub release
 * @property {string} category
 * @property {'full' | 'ro'} variant
 * @property {string} tag       `<category>/v<version>`
 * @property {Record<string, string>} assets  asset name to SHA-256 (hex)
 */

/** @param {string} s */
export function isName(s) {
	if (typeof s !== 'string' || s.length === 0 || s.length > 64) return false;
	if (!(s[0] >= 'a' && s[0] <= 'z') || s.endsWith('-')) return false;
	for (const ch of s) {
		if (!((ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') || ch === '-')) return false;
	}
	return true;
}

/** @param {string} s */
function isVersion(s) {
	if (typeof s !== 'string') return false;
	const parts = s.split('.');
	return parts.length === 3 && parts.every((p) => p.length > 0 && p.length <= 9 && [...p].every((c) => c >= '0' && c <= '9'));
}

/** @param {string} s */
function isSha256(s) {
	return typeof s === 'string' && s.length === 64 && [...s].every((c) => (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f'));
}

/** @param {string} name */
export function shortName(name) {
	return name.startsWith(`${scope}/`) ? name.slice(scope.length + 1) : name;
}

/** @param {Pick<Release, 'category' | 'variant' | 'version'>} r */
export function binaryPrefix(r) {
	return r.variant === 'ro' ? `${r.category}-ro_${r.version}_` : `${r.category}_${r.version}_`;
}

/** @param {Pick<Release, 'category' | 'variant' | 'version'>} r */
export function skillsAssetName(r) {
	return r.variant === 'ro' ? `${r.category}-ro-skills_${r.version}.zip` : `${r.category}-skills_${r.version}.zip`;
}

/** @param {Pick<Release, 'category' | 'variant' | 'version'>} r @param {string} asset */
function isAssetOf(r, asset) {
	if (asset === skillsAssetName(r)) return true;
	const prefix = binaryPrefix(r);
	if (!asset.startsWith(prefix)) return false;
	const target = asset.slice(prefix.length);
	return Object.values(platforms).some(([os, arch]) => target === `${os}_${arch}${os === 'windows' ? '.exe' : ''}`);
}

/**
 * Reads the `systemManagementSkills` field of a category package. Throws when name, variant, tag
 * and assets do not agree: a package that fails here is never run or installed.
 * @param {any} manifest package.json, or one version of a registry packument
 * @returns {Release}
 */
export function parseRelease(manifest) {
	const label = typeof manifest?.name === 'string' ? manifest.name : 'package';
	/** @param {string} why @returns {never} */
	const fail = (why) => {
		throw new Error(`${label}: ${why}; refused`);
	};
	const m = manifest?.systemManagementSkills;
	if (!m || m.kind !== 'category') fail('not a system-management-skills category package');
	const { category, variant, tag, assets } = m;
	const version = manifest.version;
	if (!isName(category) || category.endsWith('-ro')) fail(`bad category "${category}"`);
	if (variant !== 'full' && variant !== 'ro') fail(`bad variant "${variant}"`);
	if (!isVersion(version)) fail(`bad version "${version}"`);
	const expected = `${scope}/${category}${variant === 'ro' ? '-ro' : ''}`;
	if (manifest.name !== expected) fail(`name does not match variant ${variant} (expected ${expected})`);
	if (tag !== `${category}/v${version}`) fail(`tag "${tag}" does not match version ${version}`);
	if (!assets || typeof assets !== 'object' || Array.isArray(assets)) fail('no assets');
	const r = /** @type {Release} */ ({ name: expected, version, category, variant, tag, assets: {} });
	for (const [asset, sha] of Object.entries(assets)) {
		if (!isAssetOf(r, asset)) fail(`asset "${asset}" is not a ${variant} asset of ${category} ${version}`);
		if (!isSha256(sha)) fail(`asset "${asset}" has no valid SHA-256`);
		r.assets[asset] = sha;
	}
	if (!(skillsAssetName(r) in r.assets)) fail(`no ${skillsAssetName(r)}`);
	return r;
}

/**
 * The read-only rule, checked on its own on top of parseRelease: a `-ro` package names only
 * `-ro` assets. A full asset never reaches disk through a `-ro` package or the `ro` installer.
 * @param {Release} r
 */
export function assertReadOnly(r) {
	const ok =
		r.variant === 'ro' &&
		r.name === `${scope}/${r.category}-ro` &&
		Object.keys(r.assets).every((a) => a.startsWith(`${r.category}-ro_`) || a.startsWith(`${r.category}-ro-skills_`));
	if (!ok) throw new Error(`${r.name}: not a read-only package; refused`);
}
