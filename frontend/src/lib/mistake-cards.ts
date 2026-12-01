/* N1 «Қателерді карточкаға»: a finished quiz attempt's wrong answers -> flashcards in one deck per quiz (FSRS queue picks
   them up as new cards). Pure: no DOM, no storage. The deck id is stable (`dk-qz<quizId>`), so pressing the button again
   only adds cards that are not in the deck yet (same cardKey). */
import type { Answer, QuestionType, ReviewedAnswer } from './quiz-api';
import type { Card, Deck } from './types';
import { cardKey } from './srs';

export const MAX_TEXT = 300;
/** types whose correct answer can be written as one short text */
export const SUPPORTED: QuestionType[] = ['mcq', 'mcq_multi', 'true_false', 'dropdown', 'fill_blank'];

export type Say = (kk: string, ru: string) => string;

export const mistakeDeckId = (quizId: number) => `dk-qz${quizId}`;

const cut = (s: string) => {
  const t = s.replace(/\s+/g, ' ').trim();
  return t.length > MAX_TEXT ? t.slice(0, MAX_TEXT - 1).trimEnd() + '…' : t;
};

/** the correct answer as text, or '' when it cannot be shown */
export function correctText(a: ReviewedAnswer, say: Say): string {
  const c: Answer = a.correct;
  const opt = (i: unknown) => (typeof i === 'number' && Number.isInteger(i) ? a.view.options?.[i] ?? '' : '');
  switch (a.type) {
    case 'mcq':
    case 'dropdown':
      return opt(c);
    case 'mcq_multi':
      return Array.isArray(c) ? (c as unknown[]).map(opt).filter(Boolean).join(', ') : '';
    case 'true_false':
      return typeof c === 'boolean' ? (c ? say('Дұрыс', 'Верно') : say('Бұрыс', 'Неверно')) : '';
    case 'fill_blank':
      if (typeof c === 'string') return c;
      return Array.isArray(c) ? (c as unknown[]).filter((x): x is string => typeof x === 'string' && !!x.trim()).join(', ') : '';
    default:
      return '';
  }
}


/** wrong, graded answers -> cards; `skipped` = wrong answers of a type that has no short text answer (or no key) */
export function cardsFromAnswers(answers: ReviewedAnswer[], say: Say = (kk) => kk): { cards: Card[]; skipped: number } {
  const cards: Card[] = [];
  const seen = new Set<string>();
  let skipped = 0;
  for (const a of answers) {
    if (a.graded === false || a.isCorrect) continue;
    const prompt = typeof a.prompt === 'string' ? a.prompt.trim() : '';
    const ans = SUPPORTED.includes(a.type) ? correctText(a, say).trim() : '';
    if (!prompt || !ans) { skipped++; continue; }
    const expl = typeof a.explanation === 'string' ? a.explanation.trim() : '';
    const back = cut(ans) + (expl ? '\n' + cut(expl) : '');
    const card: Card = { q: cut(prompt), a: back };
    const k = cardKey('x', card.q, card.a);
    if (seen.has(k)) continue;
    seen.add(k);
    cards.push(card);
  }
  return { cards, skipped };
}

/** how many wrong answers there are (graded ones), for the «Қателер: N» line */
export const wrongCount = (answers: ReviewedAnswer[]) => answers.filter(a => a.graded !== false && !a.isCorrect).length;

/** adds `cards` to the quiz's deck (creating it); returns how many were really new. Mutates `decks` (call inside update()). */
export function ensureMistakeDeck(decks: Deck[], quizId: number, title: string, cards: Card[], subject?: string): { id: string; added: number } {
  const id = mistakeDeckId(quizId);
  let deck = decks.find(d => d.id === id);
  if (!deck) {
    deck = { id, name: cut(title) || `Quiz ${quizId}`, cards: [] };
    if (subject) deck.subject = subject;
    decks.push(deck);
  }
  const have = new Set(deck.cards.map(c => cardKey(id, c.q, c.a)));
  let added = 0;
  for (const c of cards) {
    const k = cardKey(id, c.q, c.a);
    if (have.has(k)) continue;
    have.add(k);
    deck.cards.push({ q: c.q, a: c.a });
    added++;
  }
  return { id, added };
}

const fold = (s: string) => s.toLocaleLowerCase('ru').replace(/ё/g, 'е').trim();
/** the «Пәндер» subject whose name equals the quiz's subject, else undefined (the deck then links by name only) */
export function subjectIdFor(list: { id: string; names: string[] }[], quizSubject: string | undefined): string | undefined {
  const t = fold(quizSubject || '');
  if (!t) return undefined;
  return list.find(s => s.names.some(n => fold(n) === t))?.id;
}
