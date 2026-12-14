// @ts-check
// Minimal zip reader for the skills bundles `just release` writes (stored or deflate, no zip64).

import { inflateRawSync } from 'node:zlib';

const maxTotal = 64 * 1024 * 1024;

/** @param {string} name */
function checkPath(name) {
	if (name.startsWith('/') || name.includes('\\') || name.includes('\0') || name.includes(':')) {
		throw new Error(`zip entry "${name}" has an unsafe path`);
	}
	for (const part of name.split('/')) {
		if (part === '' || part === '.' || part === '..') throw new Error(`zip entry "${name}" has an unsafe path`);
	}
}

/**
 * Files of a zip, directories left out. Paths are checked: no absolute path, no `..`.
 * @param {Buffer} buf
 * @returns {{ path: string, data: Buffer }[]}
 */
export function readZip(buf) {
	let eocd = -1;
	for (let i = buf.length - 22; i >= Math.max(0, buf.length - 65_557); i--) {
		if (buf.readUInt32LE(i) === 0x06054b50) {
			eocd = i;
			break;
		}
	}
	if (eocd < 0) throw new Error('not a zip file');
	const count = buf.readUInt16LE(eocd + 10);
	let p = buf.readUInt32LE(eocd + 16);
	let total = 0;
	const out = [];
	for (let n = 0; n < count; n++) {
		if (buf.readUInt32LE(p) !== 0x02014b50) throw new Error('broken zip central directory');
		const method = buf.readUInt16LE(p + 10);
		const csize = buf.readUInt32LE(p + 20);
		const usize = buf.readUInt32LE(p + 24);
		const nameLen = buf.readUInt16LE(p + 28);
		const local = buf.readUInt32LE(p + 42);
		const name = buf.toString('utf8', p + 46, p + 46 + nameLen);
		p += 46 + nameLen + buf.readUInt16LE(p + 30) + buf.readUInt16LE(p + 32);
		if (name.endsWith('/')) continue;
		checkPath(name);
		total += usize;
		if (total > maxTotal) throw new Error(`zip is larger than ${maxTotal} bytes unpacked`);
		if (buf.readUInt32LE(local) !== 0x04034b50) throw new Error(`broken zip entry ${name}`);
		const start = local + 30 + buf.readUInt16LE(local + 26) + buf.readUInt16LE(local + 28);
		const raw = buf.subarray(start, start + csize);
		let data;
		if (method === 0) data = Buffer.from(raw);
		else if (method === 8) data = inflateRawSync(raw, { maxOutputLength: Math.max(1, usize) });
		else throw new Error(`zip entry ${name} uses compression method ${method}`);
		if (data.length !== usize) throw new Error(`zip entry ${name} has the wrong size`);
		out.push({ path: name, data });
	}
	return out;
}
