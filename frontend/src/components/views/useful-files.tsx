'use client';
/* «Файлдар кітапханасы»: the files attached to the posts of the owner's Telegram channel (lib/data/files-swr), grouped by exam
   or topic. «Жүктеу» downloads from our server when the file is hosted (path set), «Telegram-да ашу» opens the post (fallback),
   «Оқу» opens a hosted PDF in the in-app reader (/read/<id>, FEATURE_READER). The hosted files are licensed and served to
   signed-in accounts only (features/reader/files.ts): a visitor sees the whole list, and «Жүктеу» / «Оқу» open the
   sign-in sheet. «Менің кітаптарым»: the books opened last, with the page reached (this device + the account). */
import { useEffect, useState } from 'react';
import dynamic from 'next/dynamic';
import { useApp } from '@/components/app';
import { Chip, Empty, Icon, SectionHead, ViewLink } from '@/components/ui';
import { FILES, FILE_GROUPS, fileUrl, telegramUrl, type FileGroup, type FileItem } from '@/lib/data/files-swr';
import { matches } from '@/lib/search';
import { askSignIn, useAccount, useDeviceSession, type DeviceSession } from '@/lib/account';
import { SignInCard } from '@/components/views/common';
import { SignInSheet } from '@/components/views/account';
import { useConfig } from '@/lib/config';
import { bookById, bookIdOf } from '@/features/reader/books';
import { FileLink } from '@/features/reader/FileLink';
import { readerData, type Recent } from '@/features/reader/sync';

/** «Кітаптан сұра» own uploads (FEATURE_NOTEBOOK): its own chunk, loaded only on the «Менің кітаптарым» tab */
const MyUploads = dynamic(() => import('@/features/notebook/Uploads').then(m => m.MyUploads), { ssr: false });

const SHOWN = 5;
const PAGE = 40;

/** a card with at least one PDF the in-app reader opens */
const readable = (f: FileItem) => f.files.some(e => !!bookIdOf(e));

/** a visitor's «Оқу» / «Жүктеу», or a session that ran out: the sign-in sheet (the «sign in again» layer when the device
    still thinks it is signed in) */
function useFilesSignIn() {
  const { openSheet } = useApp();
  const acc = useAccount();
  return () => { if (acc.user) askSignIn(); else openSheet(<SignInSheet />); };
}

function FileCard({ f, reader }: { f: FileItem; reader: boolean }) {
  const { tt, L } = useApp();
  const acc = useAccount();
  const signIn = useFilesSignIn();
  const [all, setAll] = useState(false);
  const names = all ? f.files : f.files.slice(0, SHOWN);
  return (
    <article className="card">
      <div className="badges">
        <span className="badge b-sky">{L(FILE_GROUPS[f.group])}</span>
        {f.period ? <span className="badge b-sun">{tt('Болжам', 'Прогноз')} · {f.period}</span> : null}
        {f.size ? <span className="badge b-line">{f.size}</span> : null}
        {f.files.length > 1 ? <span className="badge b-line">{tt(`${f.files.length} файл`, `Файлов: ${f.files.length}`)}</span> : null}
      </div>
      <h3>{f.title}</h3>
      {f.files.length > 1 || f.files[0]?.path ? (
        <ul className="small muted">
          {names.map(e => (
            <li key={e.name}>
              {e.name}
              {reader && bookIdOf(e) ? <> · {acc.user
                ? <ViewLink to={'read:' + bookIdOf(e)} className="read-link">{tt('Оқу', 'Читать')}</ViewLink>
                : <a className="read-link" href={'/read/' + bookIdOf(e)} onClick={ev => { ev.preventDefault(); signIn(); }}>{tt('Оқу', 'Читать')}</a>}</> : null}
              {fileUrl(e) ? <> · <FileLink url={fileUrl(e)!} telegram={telegramUrl(f)} onSignIn={signIn}>{tt('Жүктеу', 'Скачать')}{e.size ? ` (${e.size})` : ''}</FileLink></> : null}
            </li>
          ))}
        </ul>
      ) : null}
      {f.files.length > SHOWN ? (
        <button className="chip" type="button" aria-expanded={all} onClick={() => setAll(v => !v)}>
          {all ? tt('Жасыру', 'Свернуть') : tt(`Тағы ${f.files.length - SHOWN}`, `Ещё ${f.files.length - SHOWN}`)}
        </button>
      ) : null}
      <a className="btn secondary" href={telegramUrl(f)} target="_blank" rel="noopener noreferrer"><Icon n="ext" s={16} /> {tt('Telegram-да ашу', 'Открыть в Telegram')}</a>
    </article>
  );
}

/** «Менің кітаптарым»: the books opened last in the reader, with the page reached. Above the library it shows only
    when there is something to show; as a tab of «Оқу құралдары» (`tab`) it lists more and explains how to start. */
export function MyBooks({ tab = false }: { tab?: boolean }) {
  const notebook = useConfig().features.notebook === true && tab;
  const session = useDeviceSession();
  return <>{session.ready && <RecentBooks key={session.generation} session={session} tab={tab} />}{notebook && <MyUploads />}</>;
}

function RecentBooks({ tab, session }: { tab: boolean; session: DeviceSession }) {
  const { tt, lang, go } = useApp();
  const [list, setList] = useState<Recent[] | null>(null);
  useEffect(() => {
    let on = true;
    void readerData(session).allRecent(lang).then(r => { if (on) setList(r.filter(x => bookById(x.file)).slice(0, tab ? 30 : 6)); }, () => { if (on) setList([]); });
    return () => { on = false; };
  }, [lang, session, tab]);
  if (!list) return null;
  if (!list.length) {
    return tab ? (
      <Empty icon="book" action={<button className="btn" type="button" id="myBooksOpenLib" onClick={() => go('useful?t=files')}>{tt('Файлдар кітапханасына', 'В библиотеку файлов')}</button>}>
        {tt('Әзірге кітап ашылмаған. «Файлдар кітапханасынан» PDF кітаптың «Оқу» батырмасын басыңыз: соңғы бет, белгілер мен жазбалар осында сақталады.', 'Вы ещё не открывали книги. Нажмите «Читать» у PDF в «Библиотеке файлов»: последняя страница, пометки и заметки сохранятся здесь.')}
      </Empty>
    ) : null;
  }
  return (
    <section aria-labelledby="myBooksH" id="myBooks">
      <SectionHead title={<span id="myBooksH">{tt('Менің кітаптарым', 'Мои книги')}</span>} />
      <div className="group">
        {list.map(r => {
          const b = bookById(r.file)!;
          const pct = r.pages ? Math.round((r.page / r.pages) * 100) : 0;
          return (
            <ViewLink key={r.file} to={'read:' + r.file} className="row">
              <span className="ico"><Icon n="book" /></span>
              <span className="row-main"><span className="row-title">{b.name}</span><span className="row-sub num">{r.pages ? tt(`${r.page}/${r.pages}-бет · ${pct}%`, `с. ${r.page} из ${r.pages} · ${pct}%`) : tt(`${r.page}-бет`, `с. ${r.page}`)}</span></span>
              <span className="chev"><Icon n="chev" s={18} /></span>
            </ViewLink>
          );
        })}
      </div>
    </section>
  );
}

export function FilesLibrary() {
  const { tt, L } = useApp();
  const acc = useAccount();
  const reader = useConfig().features.reader !== false;
  const [group, setGroup] = useState<FileGroup | 'all'>('all');
  const [q, setQ] = useState('');
  const [onlyRead, setOnlyRead] = useState(false);
  const [limit, setLimit] = useState(PAGE);
  // books the reader opens come first; «Оқуға болатын PDF» leaves only them
  const list = FILES.filter(f => (group === 'all' || f.group === group) && (!onlyRead || readable(f)) && matches(q, f.title, f.files.map(e => e.name).join(' '), f.period, L(FILE_GROUPS[f.group])))
    .map((f, i) => ({ f, i, r: reader && readable(f) ? 0 : 1 })).sort((a, b) => a.r - b.r || a.i - b.i).map(x => x.f);
  const groups = (Object.keys(FILE_GROUPS) as FileGroup[]).filter(k => FILES.some(f => f.group === k));
  return (
    <>
      {reader ? <MyBooks /> : null}
      {acc.loaded && !acc.user ? <SignInCard text={tt('Файлдарды жүктеу және оқу үшін аккаунтқа кіріңіз. Тізімді кірмей-ақ қарай аласыз.', 'Чтобы скачивать и читать файлы, войдите в аккаунт. Список можно смотреть и без входа.')} /> : null}
      <p className="small muted">{tt('Арна жазбаларына тіркелген файлдар: IELTS, SAT, NUET және басқа дайындық материалдары. Көбін тікелей осы сайттан жүктеуге болады, қалғаны Telegram-дағы постан ашылады.', 'Файлы, прикреплённые к постам канала: материалы для IELTS, SAT, NUET и другой подготовки. Многие можно скачать прямо с сайта, остальные открываются в посте в Telegram.')}</p>
      <div className="search-bar" role="search">
        <div className="search"><Icon n="search" s={18} />
          <input className="input" type="search" enterKeyHint="search" autoComplete="off" value={q} onChange={e => { setQ(e.target.value); setLimit(PAGE); }}
            placeholder={tt('Cambridge, Makkar, TSA, Erica…', 'Cambridge, Makkar, TSA, Erica…')} aria-label={tt('Файлдардан іздеу', 'Поиск по файлам')} />
        </div>
      </div>
      <div className="chips wrap" role="group" aria-label={tt('Топ', 'Раздел')}>
        <Chip pressed={group === 'all'} onClick={() => { setGroup('all'); setLimit(PAGE); }}>{tt('Барлығы', 'Все')}</Chip>
        {groups.map(k => <Chip key={k} pressed={group === k} onClick={() => { setGroup(k); setLimit(PAGE); }}>{L(FILE_GROUPS[k])}</Chip>)}
        {reader ? <Chip pressed={onlyRead} onClick={() => { setOnlyRead(v => !v); setLimit(PAGE); }}><Icon n="book" s={15} /> {tt('Оқуға болатын PDF', 'PDF для чтения')}</Chip> : null}
      </div>
      <SectionHead title={tt(`${list.length} карточка`, `Карточек: ${list.length}`)} />
      {list.length ? (
        <>
          <div className="stack">{list.slice(0, limit).map(f => <FileCard key={f.id} f={f} reader={reader} />)}</div>
          {list.length > limit ? <button className="btn ghost" type="button" onClick={() => setLimit(l => l + PAGE)}>{tt(`Тағы көрсету (${list.length - limit})`, `Показать ещё (${list.length - limit})`)}</button> : null}
        </>
      ) : <Empty icon="search">{tt('Ештеңе табылмады. Басқа сөз немесе бөлім таңдап көріңіз.', 'Ничего не найдено. Попробуйте другое слово или раздел.')}</Empty>}
    </>
  );
}
