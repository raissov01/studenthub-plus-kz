/* «Файлдан оқу»: the wire types of POST /api/quiz/generate/study-from-files and the pure helpers that turn its answer
   into the student's own data — flashcards for an SRS deck (lib/srs.ts), a summary note (lib/notes.ts) and the
   «б. 3» citation labels. No DOM, no storage, no React. Backend: backend/internal/quiz/study.go. */
import { block, newId, type Note } from './notes';
import type { Card, Deck, Lang } from './types';

export type StudyOutput = 'cards' | 'summary' | 'quiz';
export const STUDY_OUTPUTS: StudyOutput[] = ['cards', 'summary', 'quiz'];

export interface StudyFile { name: string; kind: string; pages: number; chars: number }
export interface StudyCard { q: string; a: string; sourceQuote: string; page?: number; file?: number }
export interface StudyPoint { text: string; sourceQuote: string; page?: number; file?: number; missing?: boolean }
export interface StudyResult {
  files: StudyFile[];
  truncated: boolean;
  lang: Lang;
  cards?: StudyCard[];
  summary?: { title: string; points: StudyPoint[] };
  quiz?: { id: number; generated: number; dropped: number; quiz: { id: number; title: string } };
  /** outputs that failed (their unit was refunded): output → error code */
  errors?: Partial<Record<StudyOutput, string>>;
}

const PAGE: Record<Lang, string> = { kk: 'б.', ru: 'с.', en: 'p.' };

/** «б. 3» / «с. 3» / «p. 3»; with several files the file name goes first («slides.pdf, б. 3»). A file without pages
    (DOCX, TXT) is cited by its name only; an unknown place gives ''. */
export function citeLabel(page: number | undefined, fileName: string, manyFiles: boolean, lang: Lang): string {
  const p = page && page > 0 ? `${PAGE[lang] ?? PAGE.kk} ${page}` : '';
  const f = fileName.trim();
  if (manyFiles || !p) return [f, p].filter(Boolean).join(', ');
  return p;
}

/** the label of a card / point: `file` is the 1-based index into `files` (0 or missing = not located) */
export function citeOf(x: { page?: number; file?: number }, files: StudyFile[], lang: Lang): string {
  if (!x.file || x.file < 1 || x.file > files.length) return '';
  return citeLabel(x.page, files[x.file - 1].name, files.length > 1, lang);
}

/** cards for the deck: empty ones dropped, each keeps its citation in `src` (shown on the back, not part of the SRS key) */
export function studyCards(cards: { q: string; a: string; src?: string }[]): Card[] {
  return cards
    .map(c => ({ q: c.q.trim().slice(0, 300), a: c.a.trim().slice(0, 600), ...(c.src?.trim() ? { src: c.src.trim().slice(0, 140) } : {}) }))
    .filter(c => c.q && c.a);
}

export function newDeck(name: string, cards: Card[], subject: string, now: number): Deck {
  return { id: 'dk' + now.toString(36) + Math.floor(Math.random() * 1296).toString(36), name: name.trim().slice(0, 120) || 'Deck', cards, ...(subject ? { subject } : {}) };
}

const SUMMARY_HEAD: Record<Lang, string> = { kk: 'Қысқаша мазмұны', ru: 'Краткое содержание', en: 'Summary' };
const SOURCE_HEAD: Record<Lang, string> = { kk: 'Дереккөз', ru: 'Источник', en: 'Source' };

/** a «lecture» note holding the summary: one list item per point, each ending with its citation in brackets */
export function summaryNote(
  s: { title: string; points: { text: string; cite: string }[] },
  files: StudyFile[], subject: string, lang: Lang, now: number, date: string,
): Note {
  const items = s.points.filter(p => p.text.trim()).map(p => block('li', p.text.trim() + (p.cite ? ` (${p.cite})` : '')));
  const blocks = [block('h', SUMMARY_HEAD[lang]), ...items];
  if (files.length) blocks.push(block('h', SOURCE_HEAD[lang]), ...files.map(f => block('li', f.name)));
  return { id: newId('n'), subject, template: 'lecture', title: s.title.trim().slice(0, 300), blocks, date, classT: '', created: now, updated: now };
}

/** what the student may upload: the same limits the server enforces (5 files, 10 MB each, 4 MB in total after photos
    are shrunk — checked in quiz-api); returns an error key or '' */
export function checkFiles(files: { name: string; size: number; type: string }[]): '' | 'none' | 'many' | 'big' | 'type' {
  if (!files.length) return 'none';
  if (files.length > 5) return 'many';
  for (const f of files) {
    if (f.size > 10 * 1024 * 1024) return 'big';
    const ok = /^(application\/pdf|image\/(jpeg|png|webp)|text\/plain|application\/vnd\.openxmlformats-officedocument\.(wordprocessingml\.document|presentationml\.presentation))$/.test(f.type)
      || /\.(pdf|jpe?g|png|webp|txt|docx|pptx)$/i.test(f.name);
    if (!ok) return 'type';
  }
  return '';
}
