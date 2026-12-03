'use client';
/* Campus map (docs/CAMPUS_MAP.md): the real map (MapLibre, components/views/campus-gl.tsx, loaded only here) over our
   own building data, search by every name a building has, building / place sheets with route links and «Қате бар»;
   the illustrated plan with pins, entrances, GPS and pinch/wheel zoom stays as the offline fallback. */
import { useCallback, useEffect, useMemo, useRef, useState, type ComponentType, type ReactNode } from 'react';
import { useApp } from '@/components/app';
import { Chip, Icon, Note, Seg } from '@/components/ui';
import { BUILDINGS, CITY_SITES, DIR_L, ENTR, GEO, KIND_L, NEAR_CATS, NEARBY, PINS } from '@/lib/data/campus';
import { CAMPUS_LL, distTxt, entrPx, geoToPx, inPlan, mapSearch, metresBetween, nearOnMapCount, onCampus, siteLinks, walkMin, type Me } from '@/lib/campus';
import { IC } from '@/lib/icons';
import { CommunityReport } from '@/components/views/ambassador';
import { ContentLangNote, useFeature } from '@/components/views/common';
import type { GLProps } from '@/components/views/campus-gl';
import { api } from '@/lib/account';
import { useConfig } from '@/lib/config';
import type { CampusMapData, MapBuilding, MapFix, MapHit } from '@/lib/campus-map';
/** the real map's UI and logic (sheets, search, corrections): one lazy chunk with the data, so the app's other
    pages do not carry it */
type Kit = typeof import('@/components/views/campus-kit');
type MapTheme = 'siva' | 'evening';
const STYLE_KEY = 'studenthub.mapStyle';
const SAT_KEY = 'studenthub.mapSatellite';
/** how long the moderators' corrections may hold the map */
const FIXES_WAIT_MS = 4000;
import type { Building, CitySite, NearPlace } from '@/lib/types';

/* viewBox lives outside React so pinch/drag can move it every frame without re-rendering the plan */
let vb: [number, number, number, number] | null = null;
const mapVb = (): [number, number, number, number] => vb || [0, 0, GEO.w, GEO.h];
const vbStr = () => mapVb().map(n => n.toFixed(1)).join(' ');
function setMapVb(box: HTMLElement, v: number[]) {
  const w = Math.min(GEO.w, Math.max(GEO.w / 6, v[2])), h = w * GEO.h / GEO.w;
  const x = Math.min(GEO.w - w, Math.max(0, v[0])), y = Math.min(GEO.h - h, Math.max(0, v[1]));
  vb = w >= GEO.w - 0.5 ? null : [x, y, w, h];
  box.querySelector('svg')?.setAttribute('viewBox', vbStr());
  box.classList.toggle('zoomed', !!vb);
}
function zoomMapAt(box: HTMLElement, cx: number, cy: number, f: number) {
  const svg = box.querySelector('svg');
  if (!svg) return;
  const r = svg.getBoundingClientRect(), v = mapVb();
  const sx = v[0] + (cx - r.left) / r.width * v[2], sy = v[1] + (cy - r.top) / r.height * v[3];
  const w = Math.min(GEO.w, Math.max(GEO.w / 6, v[2] / f)), k = w / v[2];
  setMapVb(box, [sx - (sx - v[0]) * k, sy - (sy - v[1]) * k, w, w * GEO.h / GEO.w]);
}
function bindMapZoom(box: HTMLElement) {
  const pts = new Map<number, { x: number; y: number }>();
  let pan: null | { x: number; y: number; vb: number[] } = null, pinch: number | null = null, moved = false;
  const down = (e: PointerEvent) => {
    pts.set(e.pointerId, { x: e.clientX, y: e.clientY });
    if (pts.size === 1) { pan = { x: e.clientX, y: e.clientY, vb: mapVb().slice() }; moved = false; }
    if (pts.size === 2) { const [a, b] = [...pts.values()]; pinch = Math.hypot(a.x - b.x, a.y - b.y); pan = null; }
  };
  const move = (e: PointerEvent) => {
    if (!pts.has(e.pointerId)) return;
    pts.set(e.pointerId, { x: e.clientX, y: e.clientY });
    if (pts.size === 2 && pinch) {
      const [a, b] = [...pts.values()], d = Math.hypot(a.x - b.x, a.y - b.y);
      zoomMapAt(box, (a.x + b.x) / 2, (a.y + b.y) / 2, d / pinch); pinch = d; moved = true; e.preventDefault();
    } else if (pan && vb) {
      const svg = box.querySelector('svg');
      if (!svg) return;
      const r = svg.getBoundingClientRect(), dx = e.clientX - pan.x, dy = e.clientY - pan.y;
      if (Math.abs(dx) + Math.abs(dy) > 6) moved = true;
      setMapVb(box, [pan.vb[0] - dx / r.width * pan.vb[2], pan.vb[1] - dy / r.height * pan.vb[3], pan.vb[2], pan.vb[3]]);
    }
  };
  const end = (e: PointerEvent) => { pts.delete(e.pointerId); if (pts.size < 2) pinch = null; if (!pts.size) pan = null; };
  const click = (e: MouseEvent) => { if (moved) { e.stopPropagation(); e.preventDefault(); moved = false; } };
  const wheel = (e: WheelEvent) => { e.preventDefault(); zoomMapAt(box, e.clientX, e.clientY, e.deltaY < 0 ? 1.25 : 0.8); };
  const dbl = (e: MouseEvent) => { e.preventDefault(); zoomMapAt(box, e.clientX, e.clientY, 2); };
  box.addEventListener('pointerdown', down);
  box.addEventListener('pointermove', move);
  (['pointerup', 'pointercancel', 'pointerleave'] as const).forEach(t => box.addEventListener(t, end));
  box.addEventListener('click', click, true);
  box.addEventListener('wheel', wheel, { passive: false });
  box.addEventListener('dblclick', dbl);
  return () => {
    box.removeEventListener('pointerdown', down);
    box.removeEventListener('pointermove', move);
    (['pointerup', 'pointercancel', 'pointerleave'] as const).forEach(t => box.removeEventListener(t, end));
    box.removeEventListener('click', click, true);
    box.removeEventListener('wheel', wheel);
    box.removeEventListener('dblclick', dbl);
  };
}

const twoGis = (q: string) => `https://2gis.kz/astana/search/${encodeURIComponent(q)}`;

/* ---------- nearby tab ---------- */
function NearRow({ p }: { p: NearPlace }) {
  const { tt, tp } = useApp();
  const c = NEAR_CATS[p.c], approx = p.src === '2gis' ? '~' : '';
  const where = p.a ? `${p.a}, ` : '';
  const sub = `${where}${approx}${p.d} ${tt('м', 'м')}, ${tt(`${approx}${walkMin(p.d)} мин жаяу`, `${approx}${walkMin(p.d)} мин пешком`)}, ${tp(DIR_L[p.dir])}`;
  const href = p.lat != null ? `${twoGis(p.n)}?m=${p.lon}%2C${p.lat}%2F18` : twoGis(p.n + ' ' + (p.a || ''));
  return (
    <a className="row" href={href} target="_blank" rel="noopener">
      <span className={`nico nico-${Object.keys(NEAR_CATS).indexOf(p.c) % 5}`}><Icon n={c[2]} s={20} /></span>
      <span className="row-main"><span className="row-title">{p.n}</span><span className="row-sub">{sub}</span>
        {p.h || p.note ? <span className="tiny muted">{p.h === '24/7' ? tt('Тәулік бойы', 'Круглосуточно') : p.h || p.note}</span> : null}</span>
      <span className="chev"><Icon n="ext" s={18} /></span>
    </a>
  );
}
function Near() {
  const { ui, tt, setUi } = useApp();
  const cats: [string, string][] = [['all', tt('Барлығы', 'Все')], ...Object.entries(NEAR_CATS).map(([k, c]): [string, string] => [k, tt(c[0], c[1])])];
  const list = NEARBY.filter(p => ui.nearCat === 'all' || p.c === ui.nearCat);
  return (
    <>
      <div className="chips">{cats.map(([k, l]) => <Chip key={k} pressed={ui.nearCat === k} onClick={() => setUi({ nearCat: k })}>{l}</Chip>)}</div>
      <div id="nearList" className="section"><div className="group">{list.map((p, i) => <NearRow key={i} p={p} />)}</div></div>
      <CommunityPlaces />
      <Note>{tt('Қашықтық кампус ортасынан түзу сызықпен есептелген. Басқанда 2GIS ашылады. Дереккөз: OpenStreetMap және 2GIS.', 'Расстояние — по прямой от центра кампуса. Нажмите, чтобы открыть 2GIS. Источники: OpenStreetMap и 2GIS.')}</Note>
      <CitySites list={CITY_SITES} me={null} />
    </>
  );
}

/* ---------- university buildings elsewhere in Astana ---------- */
function SiteCard({ s, me }: { s: CitySite; me: Me | null }) {
  const { tt, tp, L, I } = useApp();
  const name = L(s.name), links = siteLinks(s, I);
  let dist: string;
  if (s.lat == null || s.lon == null) dist = tt('Картадағы нақты орны әлі белгісіз, сілтеме мекенжай бойынша іздейді.', 'Точное место на карте пока не отмечено, ссылка ищет по адресу.');
  else if (me) dist = tt(`Сізден ${distTxt(metresBetween(me.lat, me.lon, s.lat, s.lon))} (түзу сызықпен)`, `От вас ${distTxt(metresBetween(me.lat, me.lon, s.lat, s.lon))} (по прямой)`);
  else dist = tt(`Бас кампустан ${distTxt(metresBetween(CAMPUS_LL[0], CAMPUS_LL[1], s.lat, s.lon))} (түзу сызықпен)`, `${distTxt(metresBetween(CAMPUS_LL[0], CAMPUS_LL[1], s.lat, s.lon))} от главного кампуса (по прямой)`);
  return (
    <article className="card site-card" data-site={s.id} aria-label={name}>
      <div className="card-row" style={{ alignItems: 'center' }}><span className={`bnum bnum-${s.kind}`}><Icon n="pin" s={16} /></span>
        <div className="row-main"><h3 className="row-title">{name}</h3><span className="row-sub">{tp(KIND_L[s.kind])}</span></div></div>
      <p className="small">{L(s.has)}</p>
      <p className="small"><Icon n="pin" s={14} /> {L(s.a)}</p>
      <p className="tiny muted">{dist}</p>
      <div className="btn-row">
        <a className="btn ghost" href={links.gis} target="_blank" rel="noopener" aria-label={`${tt('2GIS-те ашу', 'Открыть в 2GIS')}: ${name}`}><Icon n="ext" s={16} /> {tt('2GIS-те ашу', 'Открыть в 2GIS')}</a>
        <a className="btn ghost" href={links.google} target="_blank" rel="noopener" aria-label={`${tt('Google Maps-та ашу', 'Открыть в Google Maps')}: ${name}`}><Icon n="ext" s={16} /> {tt('Google Maps-та ашу', 'Открыть в Google Maps')}</a>
      </div>
    </article>
  );
}
function CitySites({ list, me }: { list: CitySite[]; me: Me | null }) {
  const { tt } = useApp();
  if (!list.length) return null;
  return (
    <section className="section" id="citySites" aria-labelledby="citySitesH"><h2 id="citySitesH">{tt('Қаладағы басқа ғимараттар', 'Другие здания в городе')}</h2>
      <p className="tiny muted">{tt('Бас кампустан тыс университет ғимараттары: Учхоз, жатақханалар. Мекенжайлар kazatu.edu.kz сайтынан.', 'Здания университета вне главного кампуса: учхоз, общежития. Адреса — с сайта kazatu.edu.kz.')}</p>
      <div className="list">{list.map(s => <SiteCard key={s.id} s={s} me={me} />)}</div>
    </section>
  );
}

/** places from the ambassadors' queue (approved by an admin); only while the ambassador switch is on */
function CommunityPlaces() {
  const { tt, L, content, setUi, go } = useApp();
  const on = useFeature('ambassador');
  const list = content.places ?? [];
  if (!on || !list.length) return null;
  return (
    <section className="section"><h2>{tt('Студенттер ұсынған орындар', 'Места от студентов')}</h2>
      <div className="list">{list.map(p => {
        const b = BUILDINGS.find(x => x.id === p.building_id);
        return (
          <div key={p.id} className="card">
            <div className="badges"><span className="badge b-sky">{tt('Амбассадор', 'Амбассадор')}</span>{p.university ? <span className="badge b-line">{p.university}</span> : null}</div>
            <span className="row-title">{L(p.name)}</span>
            <span className="row-sub">{p.address}{p.hours ? ' · ' + p.hours : ''}</span>
            {L(p.desc) ? <p className="small">{L(p.desc)}</p> : null}
            <div className="btn-row">
              {b ? <button className="btn ghost" type="button" onClick={() => { setUi({ mapSel: b.id, mapQ: '' }); go('map'); }}><Icon n="pin" s={16} /> {tt('Картада', 'На карте')}</button> : null}
              <a className="btn ghost" href={twoGis(p.address)} target="_blank" rel="noopener">2GIS</a>
            </div>
            <CommunityReport kind="place" id={p.id} />
          </div>
        );
      })}</div>
    </section>
  );
}

/* ---------- campus tab ---------- */
function BCard({ b }: { b: Building }) {
  const { tt, tp, L } = useApp();
  return (
    <div className="card bcard">
      <div className="card-row" style={{ alignItems: 'center' }}><span className={`bnum bnum-${b.kind}`}>{b.n}</span>
        <div className="row-main"><span className="row-title">{L(b.name)}</span><span className="row-sub">{tp(KIND_L[b.kind])}</span></div></div>
      <p className="small">{L(b.has)}</p>
      {b.a ? <a className="small" href={twoGis('Сейфуллин ' + b.a)} target="_blank" rel="noopener"><Icon n="pin" s={14} /> {b.a}</a> : null}
      {ENTR[b.id] ? <p className="tiny"><span className="ent-key"></span> {tt('Кіреберіс картада жасыл көрсеткімен белгіленген (2GIS бойынша).', 'Вход отмечен на карте зелёной стрелкой (по 2GIS).')}</p> : null}
      {b.corp ? <p className="tiny muted">{tt(`Аудитория нөмірі ${b.corp}-ден басталады, мысалы ${b.corp}-214.`, `Номера аудиторий начинаются с ${b.corp}, например ${b.corp}-214.`)}</p> : null}
    </div>
  );
}

/** the ids the «Қаладағы басқа ғимараттар» cards already show: search lists them there, not twice */
const CITY_IDS = new Set(CITY_SITES.map(s => s.id));

export function MapView({ tab }: { tab: 'campus' | 'near' }) {
  const app = useApp();
  const { ui, I, tt, tp, L, lang, setUi, go, toast, openSheet } = app;
  const tabs = <Seg items={[['campus', tt('Кампус', 'Кампус')], ['near', tt('Жақын маңда', 'Рядом')]]} cur={tab} onPick={v => go('map:' + v, { replace: true })} />;

  const boxRef = useRef<HTMLDivElement>(null);
  const watch = useRef<number | null>(null);
  const [me, setMe] = useState<Me | null>(null);
  const [geoState, setGeoState] = useState<'off' | 'wait' | 'on'>('off');
  /* the real map: its data (+ corrections), the lazily loaded component, and which view shows */
  const [data, setData] = useState<CampusMapData | null>(null);
  const [kit, setKit] = useState<Kit | null>(null);
  const [GL, setGL] = useState<ComponentType<GLProps> | null>(null);
  const [mode, setMode] = useState<'loading' | 'gl' | 'plan'>('loading');
  /** why the real map gave up (shown as data-why on the plan's note, for support and the e2e) */
  const [why, setWhy] = useState('');
  const [attempt, setAttempt] = useState(0);
  /* the map's colour style, kept on the device */
  const [theme, setTheme] = useState<MapTheme>(() => { try { return window.localStorage.getItem(STYLE_KEY) === 'evening' ? 'evening' : 'siva'; } catch { return 'siva'; } });
  const cfg = useConfig();
  const [satOn, setSatOn] = useState(() => { try { return window.localStorage.getItem(SAT_KEY) === '1'; } catch { return false; } });
  const pickBase = (sat: boolean) => { setSatOn(sat); try { window.localStorage.setItem(SAT_KEY, sat ? '1' : '0'); } catch { /* private mode */ } };
  const satellite = satOn && cfg.mapSatellite ? cfg.mapSatellite : null;
  const pickTheme = (t: MapTheme) => { setTheme(t); try { window.localStorage.setItem(STYLE_KEY, t); } catch { /* private mode */ } };
  const [focus, setFocus] = useState<{ id: string; at: [number, number] } | null>(null);

  const stopGeo = useCallback(() => {
    if (watch.current != null) { try { navigator.geolocation.clearWatch(watch.current); } catch { /* ignore */ } }
    watch.current = null;
    setMe(null);
    setGeoState('off');
  }, []);
  const startGeo = useCallback(() => {
    if (!('geolocation' in navigator)) { toast(tt('Бұл құрылғыда геолокация жоқ', 'На этом устройстве нет геолокации')); return; }
    if (watch.current != null) return;
    setGeoState('wait');
    watch.current = navigator.geolocation.watchPosition(pos => {
      const { latitude: lat, longitude: lon, accuracy } = pos.coords;
      const [x, y] = geoToPx(lat, lon);
      setMe({ lat, lon, x, y, acc: accuracy });
      setGeoState('on');
    }, err => {
      stopGeo();
      toast(err.code === 1 ? tt('Орныңызды көрсету үшін браузерде геолокацияға рұқсат беріңіз', 'Разрешите геолокацию в браузере, чтобы показать ваше место')
        : tt('Орныңызды анықтау мүмкін болмады. Ашық жерде қайталап көріңіз.', 'Не удалось определить место. Попробуйте на открытом месте.'));
    }, { enableHighAccuracy: true, maximumAge: 10000, timeout: 20000 });
  }, [stopGeo, toast, tt]);

  // leaving the map stops GPS, as in the legacy router
  useEffect(() => () => { if (watch.current != null) navigator.geolocation.clearWatch(watch.current); }, []);
  useEffect(() => {
    if (tab !== 'campus' || !ui.geoAuto) return;
    setUi({ geoAuto: false });
    startGeo();
    // once per arrival from «Бүгін» (geoAuto)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [tab]);
  // the plan's pinch / wheel zoom, whenever the plan is on screen
  useEffect(() => {
    if (tab !== 'campus' || mode !== 'plan') return;
    const box = boxRef.current;
    return box ? bindMapZoom(box) : undefined;
  }, [tab, mode]);
  // the data file (its own chunk) and the moderators' corrections; without the data the plan is all there is
  useEffect(() => {
    if (tab !== 'campus') return;
    let live = true;
    import('@/components/views/campus-kit')
      // the corrections must not hold the map: after FIXES_WAIT_MS the static data shows without them
      .then(k => Promise.all([k, k.loadCampusMap(), Promise.race([
        api<{ fixes: MapFix[] }>('/api/campus-map/fixes', { lang }).catch(() => null),
        new Promise<null>(res => window.setTimeout(() => res(null), FIXES_WAIT_MS)),
      ])]))
      .then(([k, d, f]) => { if (live) { setKit(k); setData(k.applyFixes(d, f?.fixes)); } })
      .catch(() => { if (live) { setWhy('data'); setMode('plan'); } });
    return () => { live = false; };
    // read once per visit and again on «Қайталау» (attempt), e.g. after the data chunk failed offline
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [tab, attempt]);
  // MapLibre and the map component: only on this page
  useEffect(() => {
    if (tab !== 'campus') return;
    let live = true;
    import('@/components/views/campus-gl').then(m => { if (live) setGL(() => m.default); }).catch(() => { if (live) { setWhy('chunk'); setMode('plan'); } });
    return () => { live = false; };
  }, [tab, attempt]);

  const q = ui.mapQ || '';
  const r = mapSearch(q, I);
  const kindQ = (['study', 'dorm', 'other'] as const).find(k => tp(KIND_L[k]) === q.trim());
  const hits = useMemo<MapHit[] | null>(() => {
    if (!data || !kit || !q.trim() || (r && r.room)) return null;
    if (kindQ) return data.buildings.filter(b => b.kind === kindQ).map(b => ({ type: 'building' as const, item: b, score: 1 }));
    return kit.searchMap(data, q);
  }, [data, kit, q, r, kindQ]);
  const shownHits = hits ? hits.filter(h => !CITY_IDS.has(h.item.id)) : null;
  const mb = (id: string | null | undefined): MapBuilding | undefined => (id && data ? data.buildings.find(b => b.id === id) : undefined);

  const pickHit = (h: MapHit) => {
    if (!kit) return;
    const { BuildingInfo, PoiInfo } = kit;
    if (h.type === 'building') {
      setUi({ mapSel: h.item.id });
      setFocus({ id: h.item.id, at: h.item.centroid });
      openSheet(<BuildingInfo b={h.item} inSheet />);
    } else {
      setFocus({ id: h.item.id, at: h.item.at });
      openSheet(<PoiInfo p={h.item} />);
    }
  };
  const pick = (id: string) => {
    const b = mb(id);
    if (b) { pickHit({ type: 'building', item: b, score: 0 }); return; }
    setUi({ mapSel: id, mapQ: '' });
    boxRef.current?.scrollIntoView({ block: 'start', behavior: 'smooth' });
  };
  const onGLPick = (type: 'building' | 'poi', id: string) => {
    if (!data) return;
    if (type === 'building') { const b = mb(id); if (b) pickHit({ type, item: b, score: 0 }); }
    else { const p = data.pois.find(x => x.id === id); if (p) pickHit({ type, item: p, score: 0 }); }
  };

  if (tab === 'near') return <>{tabs}<Near /></>;

  const hl = r && r.room ? (r.b ? [r.b.id] : []) : hits ? hits.map(h => h.item.id) : r ? r.list.map(b => b.id) : ui.mapSel ? [ui.mapSel] : [];
  const target: Building | null | undefined = r && r.room && r.b ? r.b : r && !r.room && r.list.length === 1 ? r.list[0] : !r && ui.mapSel ? BUILDINGS.find(b => b.id === ui.mapSel) : null;
  const glTarget = (hits && hits.length === 1 && hits[0].type === 'building' ? hits[0].item : undefined) ?? (r && r.room && r.b ? mb(r.b.id) : undefined) ?? (!q.trim() ? mb(ui.mapSel) : undefined);

  /* the plan's layers (offline fallback) */
  const nearLayer = ui.mapNear ? NEARBY.filter(p => p.lat != null && p.lon != null).map((p, i) => {
    const [x, y] = geoToPx(p.lat!, p.lon!);
    if (!inPlan([x, y])) return null;
    const c = NEAR_CATS[p.c];
    return (
      <a key={i} className={`np np-${p.c}`} href={`${twoGis(p.n)}?m=${p.lon}%2C${p.lat}%2F18`} target="_blank" rel="noopener" aria-label={`${p.n}, ${tt(c[0], c[1])}`}>
        <title>{p.n}</title>
        <circle className="pin-hit" cx={x.toFixed(0)} cy={y.toFixed(0)} r="70" /><circle cx={x.toFixed(0)} cy={y.toFixed(0)} r="21" />
        <svg x={(x - 11).toFixed(0)} y={(y - 11).toFixed(0)} viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" dangerouslySetInnerHTML={{ __html: IC[c[2]] }} />
      </a>
    );
  }) : null;
  const entrLayer = Object.entries(ENTR).map(([id, e]) => {
    const [x, y] = geoToPx(e[0], e[1]), [fx, fy] = geoToPx(e[2], e[3]);
    let dx = x - fx, dy = y - fy;
    const L0 = Math.hypot(dx, dy) || 1;
    dx /= L0; dy /= L0;
    const on = hl.includes(id), len = on ? 46 : 34, sx = x - dx * len, sy = y - dy * len;
    const hx = x - dx * 14, hy = y - dy * 14, px = -dy * 10, py = dx * 10;
    return (
      <g key={id} className={`ent${on ? ' on' : ''}${hl.length && !on ? ' dim' : ''}`} aria-hidden="true">
        <line x1={sx.toFixed(0)} y1={sy.toFixed(0)} x2={hx.toFixed(0)} y2={hy.toFixed(0)} />
        <polygon points={`${x.toFixed(0)},${y.toFixed(0)} ${(hx + px).toFixed(0)},${(hy + py).toFixed(0)} ${(hx - px).toFixed(0)},${(hy - py).toFixed(0)}`} />
      </g>
    );
  });
  const pins = BUILDINGS.map(b => {
    const [x, y] = PINS[b.id], on = hl.includes(b.id);
    return (
      <g key={b.id} className={`pin pin-${b.kind}${on ? ' on' : ''}${hl.length && !on ? ' dim' : ''}`} role="button" tabIndex={0} aria-label={`${b.n}. ${L(mb(b.id)?.name ?? b.name)}`}
        onClick={() => pick(b.id)} onKeyDown={e => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); pick(b.id); } }}>
        {/* an invisible 44px (at phone scale) hit area around the 14px dot */}
        <circle className="pin-hit" cx={x} cy={y} r="96" />
        {on ? <circle className="pin-halo" cx={x} cy={y} r="52" /> : null}<circle cx={x} cy={y} r="32" /><text x={x} y={y + 11}>{b.n}</text>
      </g>
    );
  });
  let geoLayer: ReactNode = null;
  if (me && onCampus(me)) {
    const tp2 = target && (entrPx(target.id) || PINS[target.id]);
    geoLayer = (
      <>
        {tp2 ? <line className="me-route" x1={me.x.toFixed(0)} y1={me.y.toFixed(0)} x2={tp2[0]} y2={tp2[1]} /> : null}
        <circle className="me-acc" cx={me.x.toFixed(0)} cy={me.y.toFixed(0)} r={Math.min(400, Math.max(24, me.acc * GEO.pxPerM)).toFixed(0)} />
        <circle className="me-dot" cx={me.x.toFixed(0)} cy={me.y.toFixed(0)} r="17" />
      </>
    );
  }

  /* status line under the tools: real distances on the map, plan distances on the plan */
  let status: ReactNode = null;
  const real = mode !== 'plan' && !!data;
  if (geoState === 'wait') status = tt('Орныңыз анықталып жатыр…', 'Определяем ваше место…');
  else if (me && !onCampus(me)) {
    const d = distTxt(metresBetween(me.lat, me.lon, 51.18692, 71.41178));
    status = <>{tt(`Сіз кампустан ${d} қашықтықтасыз.`, `Вы в ${d} от кампуса.`)} <a href={twoGis('Сейфуллин университет')} target="_blank" rel="noopener">{tt('2GIS-те бағыт', 'Маршрут в 2GIS')}</a></>;
  } else if (me && real && glTarget) {
    const at = glTarget.entrances[0]?.at ?? glTarget.centroid, m = metresBetween(me.lat, me.lon, at[1], at[0]), name = L(glTarget.name);
    const door = glTarget.entrances.length ? tt(' кіреберісіне', ' (до входа)') : '';
    const walk = tt(`~${walkMin(m)} мин жаяу`, `~${walkMin(m)} мин пешком`);
    status = m < 25 ? tt(`Сіз ${name} жанындасыз.`, `Вы рядом: ${name}.`) : tt(`${name}${door} дейін ${distTxt(m)}, ${walk}.`, `До: ${name}${door} — ${distTxt(m)}, ${walk}.`);
  } else if (me && real && data) {
    let best = data.buildings[0], bd = 1e9;
    data.buildings.forEach(b => { const d = metresBetween(me.lat, me.lon, b.centroid[1], b.centroid[0]); if (d < bd) { bd = d; best = b; } });
    const name = L(best.name);
    status = tt(`Ең жақын нысан: ${name}, ${distTxt(bd)}. Баратын корпусты таңдаңыз.`, `Ближе всего: ${name}, ${distTxt(bd)}. Выберите, куда идти.`);
  } else if (me && target) {
    const tp2 = entrPx(target.id) || PINS[target.id], m = Math.hypot(tp2[0] - me.x, tp2[1] - me.y) / GEO.pxPerM;
    const door = ENTR[target.id] ? tt(' кіреберісіне', ' (до входа)') : '';
    const walk = tt(`~${walkMin(m)} мин жаяу`, `~${walkMin(m)} мин пешком`);
    status = m < 25 ? tt(`Сіз ${L(target.name)} жанындасыз.`, `Вы рядом: ${L(target.name)}.`)
      : tt(`${L(target.name)}${door} дейін ${distTxt(m)}, ${walk}.`, `До: ${L(target.name)}${door} — ${distTxt(m)}, ${walk}.`);
  } else if (me) {
    let best = BUILDINGS[0], bd = 1e9;
    BUILDINGS.forEach(b => { const d = Math.hypot(PINS[b.id][0] - me.x, PINS[b.id][1] - me.y); if (d < bd) { bd = d; best = b; } });
    status = tt(`Ең жақын нысан: ${best.n}. ${L(best.name)}, ${distTxt(bd / GEO.pxPerM)}. Баратын корпусты таңдаңыз.`, `Ближе всего: ${best.n}. ${L(best.name)}, ${distTxt(bd / GEO.pxPerM)}. Выберите, куда идти.`);
  }

  /* results under the map */
  let results: ReactNode;
  if (r && r.room) {
    results = r.b ? (
      <div className="card">
        <h2>{tt(`${r.num} аудитория`, `Аудитория ${r.num}`)}</h2>
        <dl className="kv"><dt>{tt('Корпус', 'Корпус')}</dt><dd>{r.b.n}. {L(r.b.name)}</dd><dt>{tt('Қабат', 'Этаж')}</dt><dd>{r.floor}</dd></dl>
        <ol className="steps">
          <li><span>{tt(`Картадағы ${r.b.n}-нысанды табыңыз: ${L(r.b.has).toLowerCase()}`, `Найдите на схеме здание ${r.b.n}: ${L(r.b.has).toLowerCase()}`)}</span></li>
          {r.floor > 1 ? <li><span>{tt(`${r.floor}-қабатқа көтеріліңіз`, `Поднимитесь на ${r.floor} этаж`)}</span></li> : null}
          <li><span>{tt('Дәліздегі көрсеткіштер бойынша аудиторияны табыңыз', 'Найдите аудиторию по указателям в коридоре')}</span></li>
        </ol>
      </div>
    ) : <div className="empty">{tt(`${r.corp}-корпустың нөмірі картаға әлі енгізілмеген. Әзірге белгілісі: 4-корпус (техникалық факультеттің жаңа корпусы).`, `Номер ${r.corp}-го корпуса ещё не внесён. Пока известен 4-й корпус (новый корпус технического факультета).`)}</div>;
  } else if (shownHits) {
    results = shownHits.length || r?.sites.length ? (
      <>
        {shownHits.length ? <div className="group" id="mapHits">{kit ? shownHits.map(h => <kit.HitRow key={h.item.id} h={h} onPick={pickHit} />) : null}</div> : null}
        <CitySites list={r ? r.sites : []} me={me} />
      </>
    ) : <div className="empty">{tt('Ештеңе табылмады.', 'Ничего не найдено.')}</div>;
  } else if (r) {
    results = r.list.length || r.sites.length ? (
      <>
        {r.list.length ? <div className="list">{r.list.map(b => <BCard key={b.id} b={b} />)}</div> : null}
        <CitySites list={r.sites} me={me} />
      </>
    ) : <div className="empty">{tt('Ештеңе табылмады.', 'Ничего не найдено.')}</div>;
  } else {
    const selB = mb(ui.mapSel), sel = BUILDINGS.find(b => b.id === ui.mapSel);
    results = (
      <>
        {selB && kit ? <kit.BuildingInfo b={selB} /> : sel ? <BCard b={sel} /> : null}
        <section className="section"><h2>{tt('Барлық нысандар', 'Все здания')}</h2><div className="group">{data && kit
          ? data.buildings.filter(b => !CITY_IDS.has(b.id)).map(b => <kit.HitRow key={b.id} h={{ type: 'building', item: b, score: 0 }} onPick={pickHit} />)
          : BUILDINGS.map(b => (
            <button key={b.id} className="row" type="button" onClick={() => pick(b.id)}><span className={`bnum bnum-${b.kind}`}>{b.n}</span><span className="row-main"><span className="row-title">{L(b.name)}</span><span className="row-sub">{L(b.has)}</span></span></button>
          ))}</div></section>
        <CitySites list={CITY_SITES} me={me} />
      </>
    );
  }

  const zoomBy = (f: number) => { const box = boxRef.current; if (!box) return; const b = box.getBoundingClientRect(); zoomMapAt(box, b.left + b.width / 2, b.top + b.height / 2, f); };
  const plan = (
    <>
      <div className="plan-wrap">
        <div className={`plan-box${vb ? ' zoomed' : ''}`} id="planBox" ref={boxRef}>
          <svg className="plan" viewBox={vbStr()} role="group" aria-label={tt('Кампус картасы', 'Карта кампуса')}>
            <image href="/campus-map.jpg" x="0" y="0" width="1672" height="941" />
            <text className="pl-street" x="44" y="470" transform="rotate(-90 44 470)">{tt('Жеңіс даңғылы', 'пр. Победы')}</text>
            <text className="pl-street" x="1628" y="470" transform="rotate(90 1628 470)">{tt('Бейбітшілік көшесі', 'ул. Бейбитшилик')}</text>
            <text className="pl-street" x="836" y="913">{tt('Әлия Молдағұлова көшесі', 'ул. Алии Молдагуловой')}</text>
            {nearLayer}
            {entrLayer}
            {pins}
            <g id="geoLayer">{geoLayer}</g>
          </svg>
        </div>
        <div className="map-ctl">
          <button type="button" aria-label={tt('Үлкейту', 'Приблизить')} onClick={() => zoomBy(1.6)}><Icon n="plus" s={20} /></button>
          <button type="button" aria-label={tt('Кішірейту', 'Отдалить')} onClick={() => zoomBy(1 / 1.6)}><svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round"><path d="M5 12h14" /></svg></button>
          <button type="button" aria-label={tt('Бастапқы көрініс', 'Исходный вид')} onClick={() => { if (boxRef.current) setMapVb(boxRef.current, [0, 0, GEO.w, GEO.h]); }}><svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round"><path d="M4 9V4h5M20 9V4h-5M4 15v5h5M20 15v5h-5" /></svg></button>
        </div>
      </div>
      <p className="tiny muted">{tt('Екі саусақпен үлкейтіп, жылжытуға болады.', 'Карту можно приближать двумя пальцами и двигать.')}</p>
    </>
  );
  const offlineNote = (
    <div className="card card-row map-fallback" role="status" data-why={why}>
      <span className="small row-main">{tt('Нақты карта жүктелмеді (интернет не карта сервері). Төменде кампустың сызбасы.', 'Настоящая карта не загрузилась (интернет или сервер карт). Ниже — схема кампуса.')}</span>
      <button className="btn ghost" type="button" onClick={() => { setGL(null); setMode('loading'); setAttempt(a => a + 1); }}>{tt('Қайталау', 'Повторить')}</button>
    </div>
  );

  return (
    <>
      {tabs}
      <ContentLangNote />
      <div className="search"><Icon n="search" s={18} /><input className="input" id="mapQ" type="search" aria-label={tt('Картадан іздеу', 'Поиск по карте')} placeholder={tt('Корпус, техфак, асхана не аудитория (4-214)', 'Корпус, техфак, столовая или аудитория (4-214)')} value={ui.mapQ} onChange={e => setUi({ mapQ: e.target.value, mapSel: null })} autoComplete="off" /></div>
      <div className="chips">{([['study', tt('Оқу корпустары', 'Учебные корпуса')], ['dorm', tt('Жатақханалар', 'Общежития')], ['other', tt('Басқа', 'Другое')]] as const).map(([k, l]) => (
        <button key={k} className={`chip legend lg-${k}`} type="button" onClick={() => setUi({ mapQ: tp(KIND_L[k]), mapSel: null })}><i></i>{l}</button>
      ))}</div>
      <div className="map-tools">
        <button className="btn secondary" type="button" id="geoBtn" aria-pressed={geoState !== 'off'} onClick={() => (geoState !== 'off' ? stopGeo() : startGeo())}>
          <Icon n="pin" s={18} /> {geoState !== 'off' ? tt('Орнымды жасыру', 'Скрыть моё место') : tt('Мен қайдамын?', 'Где я?')}
        </button>
        <button className="chip" type="button" aria-pressed={!!ui.mapNear} onClick={() => setUi({ mapNear: !ui.mapNear })}>{mode !== 'plan' && data
          ? tt(`Пайдалы орындар (${data.pois.length})`, `Полезные места (${data.pois.length})`)
          : tt(`Жақын орындар (${nearOnMapCount()})`, `Места рядом (${nearOnMapCount()})`)}</button>
      </div>
      <p className="geo-status" id="geoStatus" hidden={!status}>{status}</p>
      {mode === 'plan' ? <>{offlineNote}{plan}</> : (
        <div className="gl-wrap" data-mode={mode}>
          <div className="map-style-sw" role="group" aria-label={tt('Карта стилі', 'Стиль карты')}>
            {([['siva', 'SIVA'], ['evening', tt('Кешкі қала', 'Вечерний город')]] as const).map(([k, l]) => (
              <button key={k} type="button" className="chip" data-style={k} aria-pressed={theme === k} onClick={() => pickTheme(k)}>{l}</button>
            ))}
            {cfg.mapSatellite ? (
              <span className="map-base-sw" role="group" aria-label={tt('Карта негізі', 'Основа карты')}>
                <button type="button" className="chip" data-base="scheme" aria-pressed={!satellite} onClick={() => pickBase(false)}>{tt('Схема', 'Схема')}</button>
                <button type="button" className="chip" data-base="satellite" aria-pressed={!!satellite} onClick={() => pickBase(true)}>{tt('Спутник', 'Спутник')}</button>
              </span>
            ) : null}
          </div>
          {GL && data ? <GL key={theme + (satellite ? ':sat' : '')} theme={theme} satellite={satellite} data={data} hl={hl} focus={glTarget ? { id: glTarget.id, at: glTarget.centroid } : focus} showPois={!!ui.mapNear}
            me={me ? { lat: me.lat, lon: me.lon, acc: me.acc } : null} onPick={onGLPick} onFail={w => { setWhy(w.slice(0, 120)); setMode('plan'); }} onReady={() => setMode('gl')} />
            : <div className="gl-box gl-loading" aria-busy="true"><span className="small muted">{tt('Карта жүктеліп жатыр…', 'Карта загружается…')}</span></div>}
        </div>
      )}
      <div id="mapRes" className="section">{results}</div>
      <Note>{mode === 'plan'
        ? tt('Сызба университеттің жоспары бойынша шамамен салынған, атаулары мен мекенжайлары 2GIS бойынша. Аудитория нөмірінің бірінші саны — корпус, екіншісі — қабат.', 'Схема нарисована по плану университета приблизительно, названия и адреса — по 2GIS. Первая цифра аудитории — корпус, вторая — этаж.')
        : tt('Ғимарат контурлары, қабаттар мен жұмыс уақыты 2GIS бойынша, карта негізі — OpenStreetMap. Қате көрсеңіз, ғимаратты ашып «Қате бар» басыңыз.', 'Контуры зданий, этажи и часы работы — по 2GIS, основа карты — OpenStreetMap. Заметили ошибку — откройте здание и нажмите «Есть ошибка».')}</Note>
    </>
  );
}
