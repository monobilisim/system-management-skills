#!/usr/bin/env node
// @ts-check
// bin of @system-management-skills/<category>[-ro]: runs the GitHub release this npm version names.
import { dirname } from 'node:path';
import { fileURLToPath } from 'node:url';
import { main } from '../lib/launcher.mjs';

await main(process.argv.slice(2), dirname(dirname(fileURLToPath(import.meta.url))));
