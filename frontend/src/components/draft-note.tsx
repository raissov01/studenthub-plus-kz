'use client';
/* the «your unsent text was restored» line under a form that autosaves (lib/draft.ts) */
import { useApp } from '@/components/app';
import type { DraftState } from '@/lib/draft';

export function DraftNote({ d, onDiscard }: { d: DraftState; onDiscard: () => void }) {
  const { tt } = useApp();
  if (!d.restored) return null;
  return (
    <p className="tiny muted draft-note" role="status">
      {tt('Жіберілмеген мәтін қалпына келтірілді.', 'Неотправленный текст восстановлен.')}{' '}
      <button className="link-btn" type="button" onClick={() => { d.clear(); onDiscard(); }}>{tt('Тазалау', 'Очистить')}</button>
    </p>
  );
}
