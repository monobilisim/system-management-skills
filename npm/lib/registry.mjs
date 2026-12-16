// @ts-check
// npm registry reads: our packages, latest version, provenance.

import { getJson } from './fetch.mjs';
import { categories, repository, scope } from './meta.mjs';

/**
 * Package names of our scope: the planned categories (both variants) and what the registry's
 * search finds. A failed search leaves the planned ones.
 * @param {string} registry @param {typeof globalThis.fetch} fetch @returns {Promise<string[]>}
 */
export async function scopePackages(registry, fetch) {
	const planned = categories.flatMap((c) => [`${scope}/${c}`, `${scope}/${c}-ro`]);
	const found = await searchScope(registry, fetch).catch(() => []);
	return [...new Set([...planned, ...found])].sort();
}

/** @param {string} registry @param {typeof globalThis.fetch} fetch @returns {Promise<string[]>} */
async function searchScope(registry, fetch) {
	const body = await getJson(`${registry}-/v1/search?text=scope:${scope.slice(1)}&size=250`, fetch);
	const names = (body?.objects ?? []).map((/** @type {any} */ o) => o?.package?.name);
	return [...new Set(names.filter((/** @type {unknown} */ n) => typeof n === 'string' && n.startsWith(`${scope}/`)))].sort();
}

/**
 * The `latest` version of a package: its manifest and the packument's README.
 * @param {string} registry @param {string} name @param {typeof globalThis.fetch} fetch
 */
export async function latest(registry, name, fetch) {
	const doc = await getJson(`${registry}${encodeURIComponent(name).replace('%40', '@')}`, fetch);
	const version = doc?.['dist-tags']?.latest;
	const manifest = version && doc.versions?.[version];
	if (!manifest) throw new Error(`${name}: no latest version on the registry`);
	return { manifest, readme: typeof doc.readme === 'string' ? doc.readme : '' };
}

/**
 * Undefined when the npm provenance of `manifest` names this repository and this package version;
 * else why not. The registry checked the Sigstore signature when the version was published.
 * @param {any} manifest @param {typeof globalThis.fetch} fetch
 */
export async function provenanceProblem(manifest, fetch) {
	const label = `${manifest?.name} ${manifest?.version}`;
	const url = manifest?.dist?.attestations?.url;
	if (typeof url !== 'string') return `${label} has no provenance attestation`;
	const body = await getJson(url, fetch);
	for (const a of body?.attestations ?? []) {
		if (!String(a?.predicateType ?? '').startsWith('https://slsa.dev/provenance/')) continue;
		let statement;
		try {
			statement = JSON.parse(Buffer.from(a.bundle.dsseEnvelope.payload, 'base64').toString('utf8'));
		} catch {
			continue;
		}
		const subject = (statement?.subject ?? []).some(
			(/** @type {any} */ s) => typeof s?.name === 'string' && decodeURIComponent(s.name) === `pkg:npm/${manifest.name}@${manifest.version}`
		);
		if (!subject) return `${label}: provenance is for another package`;
		const repo = statement?.predicate?.buildDefinition?.externalParameters?.workflow?.repository;
		return repo === repository ? undefined : `${label} was built from ${repo ?? 'an unknown repository'}, not ${repository}`;
	}
	return `${label} has no SLSA provenance`;
}
