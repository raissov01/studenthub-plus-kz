'use client';
/* «Құжаттарым» (FEATURE_DOCREQ, lib/docreq.ts): the student asks the university for a справка and follows its
   status; the university's staff work the queue in the console (/admin/docs) and edit their list of documents. */
import { useCallback, useEffect, useState } from 'react';
import { useApp } from '@/components/app';
import { Empty, Icon, SectionHead } from '@/components/ui';
import { ErrorLine, Feature, Loading, SignInCard, almatyWall, errText, hasAccount, useFeature } from '@/components/views/common';
import { useAccount } from '@/lib/account';
import { facultyLabel } from '@/lib/data/katu';
import {
  cancelDocRequest, codeFor, createDocRequest, docTitle, getDocTypes, getMine, getQueue, isOpen, moveDocRequest, NEXT, putDocTypes,
  STATUS_LABEL, STATUS_TONE, STEPS, stepOf, validTypes, type DocRequest, type DocStatus, type DocType, type MineResp,
} from '@/lib/docreq';

/* ---------- student ---------- */
/** the «Құжаттарым» block on top of /docs while FEATURE_DOCREQ is on */
export function MyDocs() {
  const on = useFeature('docreq');
  return on ? <MyDocs_ /> : null;
}

function MyDocs_() {
  const { tt, lang, toast, openSheet, go } = useApp();
  const acc = useAccount();
  const [data, setData] = useState<MineResp | null>(null);
  const [err, setErr] = useState('');
  const signed = hasAccount(acc);
  const load = useCallback(() => {
    getMine(lang).then(setData, e => setErr(errText(e, tt('Жүктелмеді', 'Не загрузилось'))));
  }, [lang, tt]);
  useEffect(() => { if (signed) load(); }, [signed, load]);
  if (!acc.loaded) return null;
  if (!signed) {
    return (
      <section className="section" id="myDocs">
        <SectionHead title={tt('Құжаттарым', 'Мои документы')} />
        <SignInCard text={tt('Анықтаманы университеттен қосымша арқылы сұрау үшін аккаунтқа кіріңіз.', 'Войдите, чтобы заказывать справки в университете через приложение.')} />
      </section>
    );
  }
  const cancel = async (r: DocRequest) => {
    try { await cancelDocRequest(r.id, lang); toast(tt('Өтініш тоқтатылды', 'Заявка отменена')); load(); }
    catch (e) { toast(errText(e, tt('Тоқтатылмады', 'Не отменилось'))); }
  };
  const blocked = data?.blocked;
  return (
    <section className="section" id="myDocs">
      <SectionHead title={tt('Құжаттарым', 'Мои документы')} more={data ? <span className="tiny muted num">{data.items.length}</span> : null} />
      <ErrorLine err={err} />
      {!data && !err ? <Loading /> : null}
      {data ? (
        <>
          {blocked === 'not_verified' ? (
            <div className="card">
              <p className="small">{tt('Анықтама сұрау үшін алдымен студент мәртебесін растаңыз.', 'Чтобы заказать справку, сначала подтвердите статус студента.')}</p>
              <button className="btn secondary" type="button" onClick={() => go('profile')}>{tt('Мәртебені растау', 'Подтвердить статус')}</button>
            </div>
          ) : blocked === 'no_university' ? (
            <div className="card">
              <p className="small">{tt('Профильде университетіңізді көрсетіңіз.', 'Укажите университет в профиле.')}</p>
              <button className="btn secondary" type="button" onClick={() => go('settings')}>{tt('Аккаунт баптаулары', 'Настройки аккаунта')}</button>
            </div>
          ) : blocked === 'not_student' ? null : (
            <button className="btn block" type="button" id="docRequestBtn" onClick={() => openSheet(<RequestSheet types={data.types} university={data.university} onDone={load} />)}>
              <Icon n="plus" s={18} /> {tt('Анықтама сұрау', 'Заказать справку')}
            </button>
          )}
          {data.items.length ? <div className="list doc-requests">{data.items.map(r => <RequestCard key={r.id} r={r} onCancel={() => cancel(r)} />)}</div>
            : <p className="small muted">{tt('Әзірге сұралған анықтама жоқ.', 'Заказанных справок пока нет.')}</p>}
        </>
      ) : null}
    </section>
  );
}

function StatusBadge({ s }: { s: DocStatus }) {
  const { tt } = useApp();
  return <span className={`badge ${STATUS_TONE[s]}`}>{tt(...STATUS_LABEL[s])}</span>;
}

function when(iso: string, fDate: (d: Date) => string) {
  const d = almatyWall(iso);
  return `${fDate(d)}, ${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`;
}

function RequestCard({ r, onCancel }: { r: DocRequest; onCancel: () => void }) {
  const { tt, lang, I } = useApp();
  const step = stepOf(r.status);
  return (
    <div className="card doc-request" data-status={r.status}>
      <div className="card-row" style={{ justifyContent: 'space-between', alignItems: 'flex-start', gap: 8 }}>
        <span className="row-title">{docTitle(r, lang)}</span>
        <StatusBadge s={r.status} />
      </div>
      <span className="row-sub">{[r.purpose, tt(`${r.copies} дана`, `${r.copies} экз.`)].filter(Boolean).join(' · ')}</span>
      {step >= 0 ? (
        <ol className="doc-steps" aria-label={tt('Өтініш барысы', 'Ход заявки')}>
          {STEPS.map((s, i) => <li key={s} className={i <= step ? 'done' : ''} aria-current={i === step ? 'step' : undefined}>{tt(...STATUS_LABEL[s])}</li>)}
        </ol>
      ) : null}
      {r.status === 'ready' && r.pickup ? <p className="small doc-pickup"><Icon n="pin" s={15} /> {tt('Алу: ', 'Где забрать: ')}{r.pickup}</p> : null}
      {r.status === 'rejected' && r.reason ? <p className="small urgent">{tt('Себебі: ', 'Причина: ')}{r.reason}</p> : null}
      {r.history?.length ? (
        <details className="doc-history">
          <summary className="tiny muted">{tt('Тарих', 'История')}</summary>
          <ul>{r.history.map((e, i) => <li key={i} className="tiny"><b>{tt(...STATUS_LABEL[e.status])}</b> · {when(e.at, I.fDate)}{e.note ? ` · ${e.note}` : ''}</li>)}</ul>
        </details>
      ) : null}
      {r.status === 'requested' ? <button className="link-btn" type="button" onClick={onCancel}>{tt('Өтінішті тоқтату', 'Отменить заявку')}</button> : null}
    </div>
  );
}

function RequestSheet({ types, university, onDone }: { types: DocType[]; university: string; onDone: () => void }) {
  const { tt, lang, toast, closeSheet } = useApp();
  const [type, setType] = useState(types[0]?.code ?? '');
  const [purpose, setPurpose] = useState('');
  const [copies, setCopies] = useState(1);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState('');
  const send = async () => {
    if (!type) return;
    setBusy(true); setErr('');
    try {
      await createDocRequest({ type, purpose: purpose.trim(), copies }, lang);
      toast(tt('Өтініш жіберілді. Күйі өзгергенде хабарлаймыз.', 'Заявка отправлена. Сообщим, когда изменится статус.'));
      closeSheet();
      onDone();
    } catch (e) { setErr(errText(e, tt('Жіберілмеді', 'Не отправилось'))); }
    finally { setBusy(false); }
  };
  return (
    <form className="doc-form" id="docRequestForm" onSubmit={e => { e.preventDefault(); void send(); }}>
      <h2>{tt('Анықтама сұрау', 'Заказать справку')}</h2>
      <p className="small muted">{university}</p>
      <fieldset className="field">
        <legend className="lbl">{tt('Құжат түрі', 'Тип документа')}</legend>
        <div className="group">{types.map(t => (
          <label className="row toggle-row" key={t.code}>
            <input type="radio" name="docType" value={t.code} checked={type === t.code} onChange={() => setType(t.code)} />
            <span className="row-main"><span className="row-title">{docTitle(t, lang)}</span></span>
          </label>
        ))}</div>
      </fieldset>
      <div className="field">
        <label htmlFor="docPurpose">{tt('Қайда ұсынасыз (міндетті емес)', 'Куда предоставить (необязательно)')}</label>
        <input className="input" id="docPurpose" maxLength={300} value={purpose} onChange={e => setPurpose(e.target.value)} placeholder={tt('Мысалы: жұмыс орнына', 'Например: по месту работы')} />
      </div>
      <div className="field">
        <label htmlFor="docCopies">{tt('Дана саны', 'Количество экземпляров')}</label>
        <select className="input" id="docCopies" value={copies} onChange={e => setCopies(Number(e.target.value))}>{[1, 2, 3, 4, 5].map(n => <option key={n} value={n}>{n}</option>)}</select>
      </div>
      <ErrorLine err={err} />
      <div className="btn-row">
        <button className="btn ghost" type="button" onClick={closeSheet}>{tt('Болдырмау', 'Отмена')}</button>
        <button className="btn" type="submit" disabled={busy || !type}>{tt('Жіберу', 'Отправить')}</button>
      </div>
    </form>
  );
}

/* ---------- console: /admin/docs ---------- */
export function DocQueue() {
  return <Feature name="docreq"><DocQueue_ /></Feature>;
}

function DocQueue_() {
  const { tt, lang, toast, fDateY } = useApp();
  const [tab, setTab] = useState<'open' | 'done'>('open');
  const [items, setItems] = useState<DocRequest[] | null>(null);
  const [err, setErr] = useState('');
  const [note, setNote] = useState<Record<number, string>>({});
  const load = useCallback(() => {
    getQueue(tab, lang).then(r => { setItems(r.items); setErr(''); }, e => setErr(errText(e, tt('Жүктелмеді', 'Не загрузилось'))));
  }, [tab, lang, tt]);
  useEffect(() => { load(); }, [load]);
  const moveTo = async (r: DocRequest, to: DocStatus) => {
    const text = (note[r.id] || '').trim();
    if (to === 'ready' && !text) { toast(tt('Қайдан және қашан алуға болатынын жазыңыз', 'Укажите, где и когда забрать')); return; }
    if (to === 'rejected' && !text) { toast(tt('Бас тарту себебін жазыңыз', 'Укажите причину отказа')); return; }
    try {
      await moveDocRequest(r.id, to === 'ready' ? { status: to, pickup: text } : to === 'rejected' ? { status: to, reason: text } : { status: to }, lang);
      toast(tt(...STATUS_LABEL[to]));
      setNote(n => ({ ...n, [r.id]: '' }));
      load();
    } catch (e) { toast(errText(e, tt('Қате шықты', 'Произошла ошибка'))); }
  };
  const ACTION: Record<DocStatus, [string, string]> = {
    in_progress: ['Жұмысқа алу', 'Взять в работу'], ready: ['Дайын', 'Готово'], collected: ['Берілді', 'Выдано'], rejected: ['Бас тарту', 'Отклонить'],
    requested: ['', ''], cancelled: ['', ''],
  };
  return (
    <>
      <section className="section" id="docQueue">
        <h2>{tt('Анықтама өтініштері', 'Заявки на справки')}</h2>
        <div className="chips">
          <button className="chip" type="button" aria-pressed={tab === 'open'} onClick={() => setTab('open')}>{tt('Ашық', 'Открытые')}</button>
          <button className="chip" type="button" aria-pressed={tab === 'done'} onClick={() => setTab('done')}>{tt('Жабылған', 'Закрытые')}</button>
        </div>
        <ErrorLine err={err} />
        {!items && !err ? <Loading /> : null}
        {items && !items.length ? <Empty icon="file">{tab === 'open' ? tt('Ашық өтініш жоқ', 'Открытых заявок нет') : tt('Жабылған өтініш жоқ', 'Закрытых заявок нет')}</Empty> : null}
        {items?.map(r => {
          const next = NEXT[r.status];
          const needs = next.includes('ready') ? 'pickup' : next.includes('rejected') ? 'reason' : '';
          return (
            <div className="card doc-item" key={r.id} data-status={r.status}>
              <div className="card-row" style={{ justifyContent: 'space-between', alignItems: 'flex-start', gap: 8 }}>
                <span className="row-title">{docTitle(r, lang)}</span>
                <StatusBadge s={r.status} />
              </div>
              <p className="small"><b>{r.name || tt('Аты көрсетілмеген', 'Имя не указано')}</b>{[facultyLabel(r.faculty, lang), r.course ? tt(`${r.course}-курс`, `${r.course} курс`) : ''].filter(Boolean).map(x => ' · ' + x).join('')}</p>
              <p className="small muted">{[r.purpose, tt(`${r.copies} дана`, `${r.copies} экз.`), fDateY(new Date(r.createdAt))].filter(Boolean).join(' · ')}</p>
              {r.pickup ? <p className="tiny">{tt('Алу: ', 'Где забрать: ')}{r.pickup}</p> : null}
              {r.reason ? <p className="tiny urgent">{tt('Себебі: ', 'Причина: ')}{r.reason}</p> : null}
              {isOpen(r.status) && needs ? (
                <div className="field">
                  <label htmlFor={`dNote${r.id}`}>{r.status === 'in_progress' ? tt('Қайда және қашан алады / бас тарту себебі', 'Где и когда забрать / причина отказа') : tt('Бас тарту себебі', 'Причина отказа')}</label>
                  <input className="input" id={`dNote${r.id}`} maxLength={r.status === 'in_progress' ? 200 : 300} value={note[r.id] || ''} onChange={e => setNote(n => ({ ...n, [r.id]: e.target.value }))} />
                </div>
              ) : null}
              {next.length ? (
                <div className="btn-row">{next.map(to => (
                  <button key={to} className={`btn ${to === 'rejected' ? 'danger' : ''}`} type="button" onClick={() => moveTo(r, to)}>{tt(...ACTION[to])}</button>
                ))}</div>
              ) : null}
            </div>
          );
        })}
      </section>
      <DocTypesEditor />
    </>
  );
}

/** the university's list of documents (staff: their own university; an admin types the university's name) */
function DocTypesEditor() {
  const { tt, lang, toast } = useApp();
  const acc = useAccount();
  const admin = acc.user?.role === 'admin';
  const [univ, setUniv] = useState('');
  const [list, setList] = useState<DocType[] | null>(null);
  const [name, setName] = useState('');
  const [custom, setCustom] = useState(false);
  const [err, setErr] = useState('');
  const load = useCallback((u: string) => {
    getDocTypes(lang, u).then(r => { setList(r.types); setName(r.university); setCustom(r.custom); setErr(''); }, e => setErr(errText(e, tt('Жүктелмеді', 'Не загрузилось'))));
  }, [lang, tt]);
  useEffect(() => { if (!admin) load(''); }, [admin, load]);
  const set = (i: number, p: Partial<DocType>) => setList(l => l && l.map((t, j) => (j === i ? { ...t, ...p } : t)));
  const save = async () => {
    if (!list) return;
    if (!validTypes(list)) { toast(tt('Әр құжаттың екі тілде атауы болсын (ең көбі 20).', 'У каждого документа должно быть название на двух языках (не больше 20).')); return; }
    try {
      const r = await putDocTypes(list, lang, admin ? name : '');
      setList(r.types); setCustom(r.custom);
      toast(tt('Тізім сақталды', 'Список сохранён'));
    } catch (e) { toast(errText(e, tt('Сақталмады', 'Не сохранилось'))); }
  };
  return (
    <section className="section" id="docTypes">
      <h2>{tt('Құжаттар тізімі', 'Список документов')}</h2>
      {admin ? (
        <form className="card-row" style={{ gap: 8 }} onSubmit={e => { e.preventDefault(); if (univ.trim()) load(univ.trim()); }}>
          <input className="input" aria-label={tt('Университет', 'Университет')} placeholder={tt('Университет атауы', 'Название университета')} value={univ} onChange={e => setUniv(e.target.value)} />
          <button className="btn secondary" type="submit">{tt('Ашу', 'Открыть')}</button>
        </form>
      ) : null}
      <ErrorLine err={err} />
      {list ? (
        <>
          <p className="tiny muted">{name}{custom ? '' : ' · ' + tt('әзірге әдепкі тізім', 'пока стандартный список')}</p>
          {list.map((t, i) => (
            <div className="card doc-type" key={i}>
              <div className="grid-2">
                <div className="field"><label htmlFor={`dtKk${i}`}>{tt('Атауы (қаз.)', 'Название (каз.)')}</label><input className="input" id={`dtKk${i}`} maxLength={120} value={t.titleKk} onChange={e => set(i, { titleKk: e.target.value })} /></div>
                <div className="field"><label htmlFor={`dtRu${i}`}>{tt('Атауы (орыс.)', 'Название (рус.)')}</label><input className="input" id={`dtRu${i}`} maxLength={120} value={t.titleRu} onChange={e => set(i, { titleRu: e.target.value })} /></div>
              </div>
              <label className="row toggle-row"><span className="row-main"><span className="row-title">{tt('Студенттерге көрінеді', 'Видно студентам')}</span></span>
                <input type="checkbox" checked={t.active} onChange={e => set(i, { active: e.target.checked })} /></label>
            </div>
          ))}
          <div className="btn-row">
            <button className="btn ghost" type="button" disabled={list.length >= 20}
              onClick={() => setList(l => l && [...l, { code: codeFor('', l.map(x => x.code)), titleKk: '', titleRu: '', active: true }])}><Icon n="plus" s={16} /> {tt('Құжат қосу', 'Добавить документ')}</button>
            <button className="btn" type="button" onClick={save}>{tt('Сақтау', 'Сохранить')}</button>
          </div>
        </>
      ) : null}
    </section>
  );
}
