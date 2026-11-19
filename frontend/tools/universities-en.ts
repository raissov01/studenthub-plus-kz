/* Adds the English text into every {"kk", "ru"} object of src/features/journey/data/universities.ts, from the English
   dictionary (src/lib/i18n/en.ts, filled by tools/i18n-translate.mjs) or from an extra JSON file of kk -> en.
   The university texts then carry their own `en` (lt() reads it first): the i18n extractor skips them, so they live
   in the catalog's lazy chunk and not in the English dictionary.

     npx tsx tools/universities-en.ts [extra.json]      # exits 1 when a text has no English */
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { EN } from '../src/lib/i18n/en';

const FILE = path.join(path.dirname(fileURLToPath(import.meta.url)), '..', 'src', 'features', 'journey', 'data', 'universities.ts');
const extra: Record<string, string> = process.argv[2] ? JSON.parse(fs.readFileSync(process.argv[2], 'utf8')) : {};
let src = fs.readFileSync(FILE, 'utf8');
const missing = new Set<string>();
// {"kk": "…", "ru": "…"} without "en": JSON strings, so JSON.parse reads them back exactly
src = src.replace(/\{"kk": ("(?:[^"\\]|\\.)*"), "ru": ("(?:[^"\\]|\\.)*")\}/g, (all, kkJ: string, ruJ: string) => {
  const kk = JSON.parse(kkJ) as string;
  // no Cyrillic (a price, «IELTS 6.5, CV»): the same text in English
  const en = extra[kk] ?? EN[kk] ?? (/[Ѐ-ӿ]/.test(kk) ? undefined : kk);
  if (!en) { missing.add(kk); return all; }
  return `{"kk": ${kkJ}, "ru": ${ruJ}, "en": ${JSON.stringify(en)}}`;
});
src = src.replace('export type L = { kk: string; ru: string };', 'export type L = { kk: string; ru: string; en?: string };');
fs.writeFileSync(FILE, src);
if (missing.size) {
  console.error(`${missing.size} texts without English:\n` + [...missing].map(s => JSON.stringify(s)).join('\n'));
  process.exit(1);
}
console.log('universities.ts: every text has English');
