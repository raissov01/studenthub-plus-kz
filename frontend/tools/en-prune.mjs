#!/usr/bin/env node
/* Removes from src/lib/i18n/en.ts the entries that no string in the code uses any more, limited to the keys added
   after a given commit (older entries are never touched), and adds the entries of an optional JSON file.

     node tools/en-prune.mjs <base-commit> [add.json]

   Used when a data file got its own `en` texts (features/journey/data/universities.ts) and its dictionary entries
   became dead weight in the English chunk. */
import fs from 'node:fs';
import path from 'node:path';
import { execFileSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';
import { extractAll } from './i18n-extract.mjs';

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const FILE = path.join(ROOT, 'src', 'lib', 'i18n', 'en.ts');
const [base, addFile] = process.argv.slice(2);
if (!base) { console.error('usage: node tools/en-prune.mjs <base-commit> [add.json]'); process.exit(2); }

const keyOf = line => { const m = /^ {2}("(?:[^"\\]|\\.)*"): /.exec(line); return m ? JSON.parse(m[1]) : null; };
const old = new Set(execFileSync('git', ['show', `${base}:frontend/src/lib/i18n/en.ts`], { cwd: ROOT, encoding: 'utf8' }).split('\n').map(keyOf).filter(k => k !== null));
const used = new Set(extractAll().map(p => p.kk));
const add = addFile ? JSON.parse(fs.readFileSync(addFile, 'utf8')) : {};

const lines = fs.readFileSync(FILE, 'utf8').split('\n');
let removed = 0;
const kept = lines.filter(l => {
  const k = keyOf(l);
  if (k === null || old.has(k) || used.has(k)) return true;
  removed++;
  return false;
});
const end = kept.lastIndexOf('};');
const have = new Set(kept.map(keyOf).filter(k => k !== null));
const extra = Object.entries(add).filter(([k]) => !have.has(k)).map(([k, v]) => `  ${JSON.stringify(k)}: ${JSON.stringify(v)},`);
kept.splice(end, 0, ...extra);
fs.writeFileSync(FILE, kept.join('\n'));
console.log(`en.ts: removed ${removed} unused entries added after ${base}, added ${extra.length}`);
