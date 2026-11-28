'use client';
/* Campus map sheets (docs/CAMPUS_MAP.md): a building (three names, institutes, floors, offices, route links) and a
   place (category, hours, route links), each with «Қате бар» (signed-in students: reason + optional text ≤ 300 ->
   the moderation queue). Used by both the MapLibre map and the offline plan. */
import { useState, type MouseEvent } from 'react';
import { useApp } from '@/components/app';
import { Icon } from '@/components/ui';
import { ErrorLine, errText, hasAccount, SignInCard } from '@/components/views/common';
import { api, ApiError, useAccount } from '@/lib/account';
import { POI_CAT, hoursText, instituteNames, openNow, routeLinks, type LngLat, type MapBuilding, type MapPoi } from '@/lib/campus-map';

const KIND_L: Record<string, [string, string]> = { study: ['Оқу корпусы', 'Учебный корпус'], dorm: ['Жатақхана', 'Общежитие'], other: ['Басқа нысан', 'Другое'] };

/** on a phone, try the 2GIS app first (dgis://) and fall back to the 2GIS site when it does not open */
function open2gis(e: MouseEvent<HTMLAnchorElement>, dgis: string, web: string) {
  if (!/Android|iPhone|iPad|iPod/i.test(navigator.userAgent)) return; // desktop: the link (2gis.kz) as is
  e.preventDefault();
  const t = window.setTimeout(() => { if (document.visibilityState === 'visible') window.location.href = web; }, 1400);
  document.addEventListener('visibilitychange', () => window.clearTimeout(t), { once: true });
  window.location.href = dgis;
}

export function RouteButtons({ at, name }: { at: LngLat; name: string }) {
  const { tt } = useApp();
  const r = routeLinks(at);
  return (
    <div className="route-btns" role="group" aria-label={tt('Маршрут', 'Маршрут')}>
      <a className="btn" href={r.gisWeb} target="_blank" rel="noopener" data-dgis={r.dgis} onClick={e => open2gis(e, r.dgis, r.gisWeb)}
        aria-label={`${tt('2GIS-те маршрут', 'Маршрут в 2GIS')}: ${name}`}><Icon n="map" s={18} /> {tt('2GIS-те маршрут', 'Маршрут в 2GIS')}</a>
      <a className="btn ghost" href={r.google} target="_blank" rel="noopener" aria-label={`Google Maps: ${name}`}><Icon n="ext" s={18} /> Google Maps</a>
      <a className="btn ghost" href={r.yandex} target="_blank" rel="noopener" aria-label={`${tt('Яндекс Карталар', 'Яндекс Карты')}: ${name}`}><Icon n="ext" s={18} /> {tt('Яндекс', 'Яндекс')}</a>
    </div>
  );
}

export function BuildingInfo({ b, inSheet }: { b: MapBuilding; inSheet?: boolean }) {
  const { tt, tp, L, lang, openSheet } = useApp();
  const name = L(b.name), inst = instituteNames(b, lang);
  const H = inSheet ? 'h2' : 'h3';
  const num = b.corp ? tt(`${b.corp} корпус`, `${b.corp} корпус`) + (b.corpConfirmed ? '' : tt(' (расталмаған)', ' (не подтверждено)')) : '';
  return (
    <article className={`card map-info${inSheet ? ' in-sheet' : ''}`} data-building={b.id} aria-label={name}>
      <div className="card-row" style={{ alignItems: 'center' }}>
        <span className={`bnum bnum-${b.kind}`}><Icon n={b.kind === 'dorm' ? 'bed' : 'building'} s={18} /></span>
        <div className="row-main"><H className="map-name">{name}</H><span className="row-sub">{tp(KIND_L[b.kind])}</span></div>
      </div>
      {inst.length ? (
        <div className="map-inst">
          <span className="eyebrow">{tt('Ішіндегі институттар', 'Институты в здании')}</span>
          <ul className="small">{inst.map(n => <li key={n}>{n}</li>)}</ul>
          {!b.institutesConfirmed ? <p className="tiny muted">{tt('Ескі факультет атаулары бойынша, университет әлі растамаған.', 'По старым названиям факультетов, университет ещё не подтвердил.')}</p> : null}
        </div>
      ) : null}
      <dl className="kv">
        {num || b.address ? <><dt>{tt('Нөмірі, мекенжайы', 'Номер, адрес')}</dt><dd>{[num, b.address ? L(b.address) : ''].filter(Boolean).join(' · ')}</dd></> : null}
        {b.floors ? <><dt>{tt('Қабат', 'Этажей')}</dt><dd>{b.floors}</dd></> : null}
        {b.hoursText ? <><dt>{tt('Жұмыс уақыты', 'Часы работы')}</dt><dd>{b.hoursText}</dd></> : null}
      </dl>
      {b.offices.some(o => o.where) ? (
        <details className="map-offices"><summary className="small">{tt('Ішінде (2GIS бойынша)', 'Внутри (по 2GIS)')}</summary>
          <ul className="small">{b.offices.filter(o => o.ru || o.where).map(o => <li key={o.gis}>{o.ru}{o.where ? ` — ${o.where}` : ''}</li>)}</ul>
        </details>
      ) : null}
      {b.note ? <p className="small">{b.note}</p> : null}
      <RouteButtons at={b.entrances[0]?.at ?? b.centroid} name={name} />
      <button className="btn ghost map-report" type="button" onClick={() => openSheet(<MapReportSheet target={b.id} name={name} />)}>
        <Icon n="flag" s={18} /> {tt('Қате бар', 'Есть ошибка')}</button>
    </article>
  );
}

export function PoiInfo({ p }: { p: MapPoi }) {
  const { tt, lang, openSheet } = useApp();
  const c = POI_CAT[p.cat];
  const name = (lang === 'kk' && p.nameKk) || p.name;
  const hours = p.hoursText || hoursText(p.hours, lang);
  const open = p.hoursText ? null : openNow(p.hours, new Date());
  return (
    <article className="card map-info in-sheet" data-poi={p.id} aria-label={name}>
      <div className="card-row" style={{ alignItems: 'center' }}>
        <span className="bnum bnum-poi"><Icon n={c.icon} s={18} /></span>
        <div className="row-main"><h2 className="map-name">{name}</h2><span className="row-sub">{tt(c.l[0], c.l[1])}</span></div>
      </div>
      <dl className="kv">
        <dt>{tt('Мекенжайы', 'Адрес')}</dt><dd>{p.address}{p.where ? `, ${p.where}` : ''}</dd>
        {hours ? <><dt>{tt('Жұмыс уақыты', 'Часы работы')}</dt><dd>{hours}{open == null ? '' : open ? tt(' · қазір ашық', ' · сейчас открыто') : tt(' · қазір жабық', ' · сейчас закрыто')}</dd></> : null}
      </dl>
      {p.note ? <p className="small">{p.note}</p> : null}
      <RouteButtons at={p.at} name={name} />
      <button className="btn ghost map-report" type="button" onClick={() => openSheet(<MapReportSheet target={p.id} name={name} />)}>
        <Icon n="flag" s={18} /> {tt('Қате бар', 'Есть ошибка')}</button>
    </article>
  );
}

const REASONS: [string, string, string][] = [
  ['name', 'Аты қате', 'Неверное название'],
  ['place', 'Орны қате', 'Неверное место'],
  ['hours', 'Жұмыс уақыты өзгерген', 'Изменились часы работы'],
  ['gone', 'Жоқ (жабылған, көшкен)', 'Нет (закрыто, переехало)'],
  ['other', 'Басқа', 'Другое'],
];
const TEXT_MAX = 300;

/** «Қате бар»: signed-in students only; the server limits reports per day */
export function MapReportSheet({ target, name }: { target: string; name: string }) {
  const { tt, lang, toast, closeSheet } = useApp();
  const acc = useAccount();
  const [reason, setReason] = useState('');
  const [text, setText] = useState('');
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState('');
  const t = text.trim();
  const ok = !!reason && t.length <= TEXT_MAX && (reason !== 'other' || t.length >= 3);
  if (!hasAccount(acc)) {
    return (
      <div className="form">
        <h2>{tt('Картадағы қате', 'Ошибка на карте')}</h2>
        <SignInCard text={tt('Қатені хабарлау үшін аккаунтқа кіріңіз: модератор тексеріп, түзетеді.', 'Чтобы сообщить об ошибке, войдите: модератор проверит и исправит.')} />
        <button className="btn ghost block" type="button" onClick={closeSheet}>{tt('Жабу', 'Закрыть')}</button>
      </div>
    );
  }
  return (
    <form className="form" noValidate onSubmit={async e => {
      e.preventDefault();
      if (!ok || busy) return;
      setBusy(true); setErr('');
      try {
        await api('/api/campus-map/reports', { method: 'POST', body: { target, name, reason, text: t }, lang });
        closeSheet();
        toast(tt('Рахмет! Модератор тексереді, түзетілсе хабар береміз.', 'Спасибо! Модератор проверит, об исправлении сообщим.'));
      } catch (e2) {
        setErr(e2 instanceof ApiError && e2.status === 429 ? errText(e2) : errText(e2, tt('Жіберілмеді', 'Не отправлено')));
      } finally { setBusy(false); }
    }}>
      <h2>{tt('Картадағы қате', 'Ошибка на карте')}</h2>
      <p className="small">{name}</p>
      <fieldset className="field">
        <legend>{tt('Не қате?', 'Что не так?')}</legend>
        {REASONS.map(([k, kk, ru]) => (
          <label key={k} className="radio-row"><input type="radio" name="mapReason" value={k} checked={reason === k} onChange={() => setReason(k)} /> {tt(kk, ru)}</label>
        ))}
      </fieldset>
      <div className="field">
        <label htmlFor="mapReportText">{reason === 'other' ? tt('Түсініктеме (міндетті)', 'Комментарий (обязательно)') : tt('Түсініктеме (міндетті емес)', 'Комментарий (необязательно)')}</label>
        <textarea className="input" id="mapReportText" maxLength={TEXT_MAX} value={text} onChange={e => setText(e.target.value)}
          placeholder={tt('Мысалы: асхана 2-қабатқа көшті', 'Например: столовая переехала на 2 этаж')} />
        <span className="tiny muted num">{t.length} / {TEXT_MAX}</span>
      </div>
      <p className="tiny muted">{tt('Хабарлама модераторға кетеді. OpenStreetMap не 2GIS-ке автоматты жіберілмейді.', 'Сообщение уйдёт модератору. В OpenStreetMap и 2GIS автоматически не отправляется.')}</p>
      <ErrorLine err={err} />
      <div className="btn-row">
        <button className="btn ghost" type="button" onClick={closeSheet}>{tt('Бас тарту', 'Отмена')}</button>
        <button className="btn" type="submit" disabled={!ok || busy}>{tt('Жіберу', 'Отправить')}</button>
      </div>
    </form>
  );
}
