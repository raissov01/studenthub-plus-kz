'use client';
/* «Файлдар кітапханасы»: the files attached to the posts of the owner's Telegram channel (lib/data/files-swr), grouped by exam
   or topic. «Жүктеу» downloads from our server when the file is hosted (path set), «Telegram-да ашу» opens the post (fallback). */
import { useState } from 'react';
import { useApp } from '@/components/app';
import { Chip, Empty, Icon, SectionHead } from '@/components/ui';
import { FILES, FILE_GROUPS, fileUrl, telegramUrl, type FileGroup, type FileItem } from '@/lib/data/files-swr';
import { matches } from '@/lib/search';

const SHOWN = 5;
const PAGE = 40;

function FileCard({ f }: { f: FileItem }) {
  const { tt, L } = useApp();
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
              {fileUrl(e) ? <> · <a href={fileUrl(e)} download>{tt('Жүктеу', 'Скачать')}{e.size ? ` (${e.size})` : ''}</a></> : null}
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

export function FilesLibrary() {
  const { tt, L } = useApp();
  const [group, setGroup] = useState<FileGroup | 'all'>('all');
  const [q, setQ] = useState('');
  const [limit, setLimit] = useState(PAGE);
  const list = FILES.filter(f => (group === 'all' || f.group === group) && matches(q, f.title, f.files.map(e => e.name).join(' '), f.period, L(FILE_GROUPS[f.group])));
  const groups = (Object.keys(FILE_GROUPS) as FileGroup[]).filter(k => FILES.some(f => f.group === k));
  return (
    <>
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
      </div>
      <SectionHead title={tt(`${list.length} карточка`, `Карточек: ${list.length}`)} />
      {list.length ? (
        <>
          <div className="stack">{list.slice(0, limit).map(f => <FileCard key={f.id} f={f} />)}</div>
          {list.length > limit ? <button className="btn ghost" type="button" onClick={() => setLimit(l => l + PAGE)}>{tt(`Тағы көрсету (${list.length - limit})`, `Показать ещё (${list.length - limit})`)}</button> : null}
        </>
      ) : <Empty icon="search">{tt('Ештеңе табылмады. Басқа сөз немесе бөлім таңдап көріңіз.', 'Ничего не найдено. Попробуйте другое слово или раздел.')}</Empty>}
    </>
  );
}
