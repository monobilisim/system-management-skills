// @ts-check
// Downloads from GitHub Releases and JSON reads from the npm registry. Nothing else is fetched.

/** Hosts a release download may touch: github.com and the asset hosts it redirects to. */
export const releaseHosts = new Set(['github.com', 'objects.githubusercontent.com', 'release-assets.githubusercontent.com']);

const maxRedirects = 5;

/**
 * Downloads one release asset. Follows redirects by hand so every hop is checked against `hosts`.
 * @param {string} url
 * @param {{ fetch?: typeof globalThis.fetch, hosts?: Set<string>, maxBytes?: number, timeoutMs?: number }} [opts]
 */
export async function download(url, opts = {}) {
	const { fetch = globalThis.fetch, hosts = releaseHosts, maxBytes = 256 * 1024 * 1024, timeoutMs = 300_000 } = opts;
	let current = new URL(url);
	for (let hop = 0; hop <= maxRedirects; hop++) {
		if (current.protocol !== 'https:' || !hosts.has(current.hostname)) {
			throw new Error(`download from ${current.host} refused: only ${[...hosts].join(', ')}`);
		}
		const res = await fetch(current, { redirect: 'manual', signal: AbortSignal.timeout(timeoutMs) });
		if (res.status >= 300 && res.status < 400) {
			const location = res.headers.get('location');
			if (!location) throw new Error(`${current.host} redirected without a location`);
			current = new URL(location, current);
			continue;
		}
		if (!res.ok) throw new Error(`${current.host} answered ${res.status} for ${url}`);
		if (Number(res.headers.get('content-length') ?? 0) > maxBytes) throw new Error(`${url} is larger than ${maxBytes} bytes`);
		const data = Buffer.from(await res.arrayBuffer());
		if (data.length > maxBytes) throw new Error(`${url} is larger than ${maxBytes} bytes`);
		return data;
	}
	throw new Error(`${url}: more than ${maxRedirects} redirects`);
}

/**
 * The npm registry of the user's npm config. npm and npx pass it to child processes as
 * `npm_config_registry`.
 * @param {NodeJS.ProcessEnv} env
 */
export function registryUrl(env) {
	const url = env.npm_config_registry || 'https://registry.npmjs.org/';
	return url.endsWith('/') ? url : `${url}/`;
}

/**
 * @param {string} url
 * @param {typeof globalThis.fetch} fetch
 */
export async function getJson(url, fetch) {
	const res = await fetch(url, { headers: { accept: 'application/json' }, signal: AbortSignal.timeout(60_000) });
	if (!res.ok) throw Object.assign(new Error(`${new URL(url).host} answered ${res.status} for ${url}`), { status: res.status });
	return res.json();
}
