'use client';
/* «Пайдалы материалдар»: the useful content of the NUcleus and study with raissov Telegram channels (lib/data/materials) as cards with the
   official links and a link to the original post. Topic chips + a search box; nothing is stored. */
import { Suspense, useState } from 'react';
import { useSearchParams } from 'next/navigation';
import { useApp } from '@/components/app';
import dynamic from 'next/dynamic';
import { Chip, Empty, Icon, SectionHead, Seg } from '@/components/ui';
import { ScreenLoading } from '@/components/ScreenLoading';
import { CHANNEL_LABEL, MATERIALS, MATERIAL_TOPICS, materialChannel, type Material, type MaterialTopic } from '@/lib/data/materials';
import { matches } from '@/lib/search';

// the files library has ~830 file names: its own lazy chunk, loaded when its tab is opened
const FilesLibrary = dynamic(() => import('@/components/views/useful-files').then(m => m.FilesLibrary), { ssr: false, loading: () => <ScreenLoading /> });

const SHOWN = 6;

function MaterialCard({ m }: { m: Material }) {
  const { tt, L } = useApp();
  const [all, setAll] = useState(false);
  const links = all ? m.links : m.links.slice(0, SHOWN);
  return (
    <article className="card">
      <div className="badges">
        <span className="badge b-sky">{L(MATERIAL_TOPICS[m.topic])}</span>
        {[...new Set(m.tags)].slice(0, 4).map(t => <span key={t} className="badge b-line">{t}</span>)}
      </div>
      <h3>{L(m.title)}</h3>
      <p className="small muted">{L(m.summary)}</p>
      {links.length ? (
        <div className="chips wrap">
          {links.map((l) => (
            <a key={l.url} className="chip" href={l.url} target="_blank" rel="noopener noreferrer"><Icon n="ext" s={14} /> {l.label}</a>
          ))}
          {m.links.length > SHOWN ? (
            <button className="chip" type="button" aria-expanded={all} onClick={() => setAll(v => !v)}>
              {all ? tt('Жасыру', 'Свернуть') : tt(`Тағы ${m.links.length - SHOWN}`, `Ещё ${m.links.length - SHOWN}`)}
            </button>
          ) : null}
        </div>
      ) : null}
      <a className="tiny" href={m.source} target="_blank" rel="noopener noreferrer"><Icon n="ext" s={13} /> {tt('Түпнұсқа (Telegram)', 'Оригинал (Telegram)')} · {CHANNEL_LABEL[materialChannel(m)]}</a>
    </article>
  );
}

function MaterialsList() {
  const { tt, L } = useApp();
  const [topic, setTopic] = useState<MaterialTopic | 'all'>('all');
  const [q, setQ] = useState('');
  const list = MATERIALS.filter(m => (topic === 'all' || m.topic === topic)
    && matches(q, L(m.title), L(m.summary), m.tags.join(' '), m.links.map(l => l.label).join(' '), CHANNEL_LABEL[materialChannel(m)]));
  const topics = (Object.keys(MATERIAL_TOPICS) as MaterialTopic[]).filter(k => MATERIALS.some(m => m.topic === k));
  return (
    <>
      <p className="small muted">{tt('Емтихандарға дайындық, шетелге түсу, шәкіртақы, алмасу бағдарламалары, құралдар мен тегін оқу ресурстары. Дереккөз: NUcleus және study with raissov Telegram-арналары.', 'Подготовка к экзаменам, поступление за границу, стипендии, программы, инструменты и бесплатные учебные ресурсы. Источник: Telegram-каналы NUcleus и study with raissov.')}</p>
      <div className="search-bar" role="search">
        <div className="search"><Icon n="search" s={18} />
          <input className="input" type="search" enterKeyHint="search" autoComplete="off" value={q} onChange={e => setQ(e.target.value)}
            placeholder={tt('IELTS, SAT, DAAD, Europass…', 'IELTS, SAT, DAAD, Europass…')} aria-label={tt('Материалдардан іздеу', 'Поиск по материалам')} />
        </div>
      </div>
      <div className="chips wrap" role="group" aria-label={tt('Тақырып', 'Тема')}>
        <Chip pressed={topic === 'all'} onClick={() => setTopic('all')}>{tt('Барлығы', 'Все')}</Chip>
        {topics.map(k => <Chip key={k} pressed={topic === k} onClick={() => setTopic(k)}>{L(MATERIAL_TOPICS[k])}</Chip>)}
      </div>
      <SectionHead title={tt(`${list.length} материал`, `Материалов: ${list.length}`)} />
      {list.length ? (
        <div className="stack">{list.map(m => <MaterialCard key={m.id} m={m} />)}</div>
      ) : <Empty icon="search">{tt('Ештеңе табылмады. Басқа сөз немесе тақырып таңдап көріңіз.', 'Ничего не найдено. Попробуйте другое слово или тему.')}</Empty>}
    </>
  );
}

/** /useful, or /useful?t=files (opened from «Менің кітаптарым») on the file library */
function UsefulBody() {
  const { tt } = useApp();
  const sp = useSearchParams();
  const [tab, setTab] = useState<'materials' | 'files'>(() => (sp.get('t') === 'files' ? 'files' : 'materials'));
  return (
    <>
      <Seg cur={tab} onPick={k => setTab(k === 'files' ? 'files' : 'materials')}
        items={[['materials', tt('Материалдар', 'Материалы')], ['files', tt('Файлдар кітапханасы', 'Библиотека файлов')]]} />
      {tab === 'files' ? <FilesLibrary /> : <MaterialsList />}
    </>
  );
}

export function Useful() {
  return <Suspense fallback={null}><UsefulBody /></Suspense>;
}
