'use client';
/* «Менің кітаптарым → Жүктеу»: the student's own PDFs and notes for «Кітаптан сұра» (FEATURE_NOTEBOOK). Private: only
   the owner sees them (RLS); «Өшіру» removes the file and everything indexed from it. A citation opens the own file in
   the browser's PDF viewer at the page. */
import { useCallback, useEffect, useRef, useState } from 'react';
import { useApp } from '@/components/app';
import { Icon, SectionHead } from '@/components/ui';
import { useAccount } from '@/lib/account';
import { useDialog } from '@/lib/use-dialog';
import { updatedLabel } from '@/lib/offline';
import { deleteUpload, openUpload, uploadBook, uploads, ApiError, type Uploads as UploadsResp } from './api';
import { AskPanel } from './AskPanel';
import type { BookState, Cite } from './logic';
import './notebook.css';

export function MyUploads() {
  const { tt, lang, toast, go } = useApp();
  const acc = useAccount();
  const [data, setData] = useState<UploadsResp | null>(null);
  const [busy, setBusy] = useState(false);
  const [open, setOpen] = useState<BookState | null>(null);
  const input = useRef<HTMLInputElement>(null);
  /** when the list last loaded; a failed refresh keeps the list and this time instead of an empty list */
  const [okAt, setOkAt] = useState(0);
  const [stale, setStale] = useState(false);
  const [retry, setRetry] = useState(0);
  const load = useCallback(() => uploads(lang).then(
    d => { setData(d); setOkAt(Date.now()); setStale(false); },
    () => { setData(prev => prev ?? { items: [], max: 10, maxMB: 20, maxPages: 300 }); setStale(true); setRetry(n => n + 1); },
  ), [lang]);
  useEffect(() => { if (acc.user) void load(); }, [acc.user, load]);
  // a new upload is indexed in the background: refresh until it is ready
  useEffect(() => {
    if (!data?.items.some(b => b.status === 'pending' || b.status === 'indexing')) return;
    const t = setTimeout(() => void load(), 3000);
    return () => clearTimeout(t);
  }, [data, retry, load]);

  if (!acc.loaded) return null;
  if (!acc.user) {
    return (
      <section aria-labelledby="nbUpH" className="nb-up">
        <SectionHead title={<span id="nbUpH">{tt('Өз PDF-ім', 'Мои PDF')}</span>} />
        <p className="small muted">{tt('Өз конспектіңізді не кітабыңызды жүктеп, ИИ-ден тек сол файл бойынша сұраңыз. Алдымен аккаунтқа кіріңіз.', 'Загрузите свой конспект или книгу и спрашивайте ИИ только по этому файлу. Сначала войдите в аккаунт.')}</p>
        <button className="btn secondary" type="button" onClick={() => go('profile')}>{tt('Кіру', 'Войти')}</button>
      </section>
    );
  }

  const pick = async (f: File | undefined) => {
    if (!f || busy) return;
    if (data && f.size > data.maxMB * 1024 * 1024) { toast(tt(`Файл тым үлкен: ең көбі ${data.maxMB} МБ`, `Файл слишком большой: до ${data.maxMB} МБ`)); return; }
    setBusy(true);
    try {
      await uploadBook(f, lang);
      toast(tt('Жүктелді. Кітап іздеуге дайындалып жатыр.', 'Загружено. Книга готовится к поиску.'));
      await load();
    } catch (e) {
      toast(e instanceof ApiError ? e.message : tt('Жүктеу мүмкін болмады.', 'Не удалось загрузить.'));
    } finally {
      setBusy(false);
      if (input.current) input.current.value = '';
    }
  };
  const remove = async (b: BookState) => {
    if (!window.confirm(tt(`«${b.title}» өшірілсін бе? Файл мен оның бар ізі жойылады.`, `Удалить «${b.title}»? Файл и всё, что из него сделано, удалятся.`))) return;
    try { await deleteUpload(b.book, lang); toast(tt('Өшірілді', 'Удалено')); await load(); }
    catch (e) { toast(e instanceof ApiError ? e.message : tt('Өшіру мүмкін болмады.', 'Не удалось удалить.')); }
  };
  const onCite = (c: Cite) => { void openUpload(c.book, c.page, lang).catch(() => toast(tt('Файл ашылмады.', 'Файл не открылся.'))); };
  const statusText = (b: BookState) => b.status === 'ready' ? tt(`${b.pages} бет · дайын`, `${b.pages} стр. · готово`)
    : b.status === 'failed' ? tt('Дайындалмады', 'Не удалось подготовить')
    : tt(`Дайындалып жатыр… ${b.donePages}/${b.pages || '…'}`, `Готовится… ${b.donePages}/${b.pages || '…'}`);

  return (
    <section aria-labelledby="nbUpH" className="nb-up" id="nbUploads">
      <SectionHead title={<span id="nbUpH">{tt('Өз PDF-ім', 'Мои PDF')}</span>} />
      <p className="small muted">{tt(`Өз конспектіңізді не кітабыңызды жүктеңіз (PDF ≤ ${data?.maxMB ?? 20} МБ, ${data?.maxPages ?? 300} бетке дейін, не .txt / .md). Тек сізге көрінеді; ИИ тек сол файлдан жауап береді.`,
        `Загрузите свой конспект или книгу (PDF до ${data?.maxMB ?? 20} МБ и ${data?.maxPages ?? 300} страниц или .txt / .md). Видно только вам; ИИ отвечает только по этому файлу.`)}</p>
      <input ref={input} id="nbFile" type="file" accept="application/pdf,.pdf,.txt,.md,text/plain" hidden onChange={e => void pick(e.target.files?.[0])} />
      <button className="btn" type="button" id="nbUpload" disabled={busy || (!!data && data.items.length >= data.max)} onClick={() => input.current?.click()}>
        <Icon n="plus" s={18} /> {busy ? tt('Жүктелуде…', 'Загружается…') : tt('Жүктеу', 'Загрузить')}
      </button>
      {stale ? (
        <p className="small muted" role="status">
          {okAt ? tt(`Тізімді жаңарту мүмкін болмады. Соңғы жаңарту: ${updatedLabel(okAt, okAt)}.`, `Не удалось обновить список. Последнее обновление: ${updatedLabel(okAt, okAt)}.`) : tt('Тізім жүктелмеді.', 'Список не загрузился.')}
          {' '}<button className="link-btn" type="button" onClick={() => void load()}>{tt('Қайта көру', 'Попробовать снова')}</button>
        </p>
      ) : null}
      {data?.items.map(b => (
        <div key={b.book} className="nb-up-row" data-book={b.book}>
          <span><b>{b.title}</b><small className="num">{statusText(b)}</small></span>
          <button className="btn secondary" type="button" disabled={b.status !== 'ready'} onClick={() => setOpen(b)}>{tt('Сұрау', 'Спросить')}</button>
          <button className="btn ghost" type="button" aria-label={tt(`«${b.title}» өшіру`, `Удалить «${b.title}»`)} onClick={() => void remove(b)}><Icon n="trash" s={18} /></button>
        </div>
      ))}
      {open ? <AskDialog book={open} onClose={() => setOpen(null)} onCite={onCite} /> : null}
    </section>
  );
}

/** «Сұрау» dialog: focus moves in, Tab stays inside, Escape closes, focus returns to the button that opened it */
function AskDialog({ book, onClose, onCite }: { book: BookState; onClose: () => void; onCite: (c: Cite) => void }) {
  const { tt } = useApp();
  const { ref: dlgRef, onKeyDown: dlgKey } = useDialog<HTMLDivElement>(onClose);
  return (
    <div className="nb-dialog" onClick={e => { if (e.target === e.currentTarget) onClose(); }}>
      <div role="dialog" aria-modal="true" aria-labelledby="nbDlgH" ref={dlgRef} tabIndex={-1} onKeyDown={dlgKey}>
        <header><h2 id="nbDlgH">{tt(`Кітаптан сұра: ${book.title}`, `Спросить у книги: ${book.title}`)}</h2>
          <button className="btn ghost" type="button" aria-label={tt('Жабу', 'Закрыть')} onClick={onClose}><Icon n="x" s={18} /></button></header>
        <AskPanel book={book.book} name={book.title} pages={book.pages} page={1} onCite={onCite} />
      </div>
    </div>
  );
}
