'use client';
/* The real campus map: MapLibre GL JS with our flat style (lib/map-style.ts) over OpenFreeMap tiles, our buildings
   (lib/data/campus-map.json) as a highlighted layer with labels, place pins with our icons, the student's GPS dot.
   Loaded only on the map page (map.tsx imports this file dynamically), so MapLibre stays out of every other page.
   When the library, WebGL or the base tiles fail, it calls onFail and the page shows the offline plan instead. */
import 'maplibre-gl/dist/maplibre-gl.css';
import { useEffect, useRef } from 'react';
import { AttributionControl, LngLatBounds, Map as MLMap, Marker, NavigationControl, setWorkerUrl } from 'maplibre-gl';
import { useApp } from '@/components/app';
import { IC } from '@/lib/icons';
import { ASTANA, CAMPUS_BOUNDS, POI_CAT, type CampusMapData, type LngLat, type MapBuilding } from '@/lib/campus-map';
import { MAP_COLORS as C, mapStyle } from '@/lib/map-style';

export interface GLProps {
  data: CampusMapData;
  /** building / place ids to highlight (search hits, the selected one) */
  hl: string[];
  /** fly here when it changes */
  focus: { id: string; at: LngLat } | null;
  showPois: boolean;
  me: { lat: number; lon: number; acc: number } | null;
  onPick: (type: 'building' | 'poi', id: string) => void;
  onFail: (why: string) => void;
  onReady: () => void;
}

/** how long the base tiles may take before the plan is shown instead */
const BASE_TIMEOUT_MS = 12000;

const svgIcon = (name: keyof typeof IC) =>
  `<svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${IC[name]}</svg>`;

/** the badge shown when zoomed out: «1» for 1 корпус, «№4» for a dormitory, else the house number («62В») */
function shortLabel(b: MapBuilding, L: (t: { kk: string; ru: string }) => string): string {
  if (b.corp) return String(b.corp);
  const n = L(b.name).match(/№\s*\S+/);
  if (n) return n[0].replace(/\s+/g, '');
  const h = b.address ? L(b.address).split(',').pop()!.trim() : '';
  return h || L(b.name).split(/[\s«»]+/).filter(Boolean)[0] || '';
}

function buildingsGeo(d: CampusMapData) {
  return {
    type: 'FeatureCollection' as const,
    features: d.buildings.filter(b => b.polygon).map(b => ({
      type: 'Feature' as const, id: b.id,
      properties: { id: b.id, kind: b.kind },
      geometry: { type: 'Polygon' as const, coordinates: [b.polygon!] },
    })),
  };
}

export default function CampusGL({ data, hl, focus, showPois, me, onPick, onFail, onReady }: GLProps) {
  const { L, tt, lang } = useApp();
  const box = useRef<HTMLDivElement>(null);
  const map = useRef<MLMap | null>(null);
  const labels = useRef<Map<string, Marker>>(new Map());
  const pois = useRef<Marker[]>([]);
  const meMarker = useRef<Marker | null>(null);
  const cb = useRef({ onPick, onFail, onReady });
  useEffect(() => { cb.current = { onPick, onFail, onReady }; });

  /* the map itself: once per mount */
  useEffect(() => {
    const el = box.current;
    if (!el) return;
    if (typeof navigator !== 'undefined' && navigator.onLine === false) { cb.current.onFail('offline'); return; }
    let failed = false, baseOk = false;
    const fail = (why: string) => { if (failed || baseOk) return; failed = true; cb.current.onFail(why); };
    let m: MLMap;
    try {
      // webpack emits the worker as its own file; MapLibre cannot find it from a bundled import.meta.url
      setWorkerUrl(new URL('maplibre-gl/dist/maplibre-gl-worker.mjs', import.meta.url).toString());
      m = new MLMap({
        container: el, style: mapStyle(), bounds: CAMPUS_BOUNDS, fitBoundsOptions: { padding: 16 },
        maxBounds: [[ASTANA.west, ASTANA.south], [ASTANA.east, ASTANA.north]], minZoom: 11, maxZoom: 19,
        attributionControl: false, dragRotate: false, pitchWithRotate: false, touchPitch: false,
      });
    } catch (e) {
      fail(e instanceof Error ? e.message : 'init');
      return;
    }
    map.current = m;
    m.touchZoomRotate.disableRotation();
    m.addControl(new AttributionControl({ compact: true }), 'bottom-right');
    m.addControl(new NavigationControl({ showCompass: false }), 'top-right');
    const timer = window.setTimeout(() => fail('timeout'), BASE_TIMEOUT_MS);
    // a failed fetch (the TileJSON, a tile, the worker) before the base map shows means no map; style warnings (a
    // source layer a tile set lacks) do not
    m.on('error', e => {
      const err = e.error as (Error & { status?: number; url?: string }) | undefined;
      const src = (e as unknown as { sourceId?: string }).sourceId;
      const fetchFail = !!err && (typeof err.status === 'number' || /fetch|network|worker|load/i.test(err.message || ''));
      if (!baseOk && (src === 'base' || fetchFail)) fail(String(err?.message || 'error'));
    });
    m.on('sourcedata', e => {
      if (e.sourceId === 'base' && e.isSourceLoaded && !failed && !baseOk) {
        baseOk = true;
        window.clearTimeout(timer);
        cb.current.onReady();
      }
    });
    m.on('load', () => {
      // the container may have changed size while the style loaded
      m.resize();
      m.addSource('campus', { type: 'geojson', data: buildingsGeo(data) });
      const kindColor = (soft: boolean) => ['match', ['get', 'kind'], 'study', soft ? C.studySoft : C.study, 'dorm', soft ? C.dormSoft : C.dorm, soft ? C.otherSoft : C.other];
      m.addLayer({ id: 'campus-fill', type: 'fill', source: 'campus', paint: { 'fill-color': kindColor(true) as never, 'fill-opacity': 0.9 } });
      m.addLayer({ id: 'campus-line', type: 'line', source: 'campus', paint: { 'line-color': kindColor(false) as never, 'line-width': 1 } });
      m.addLayer({ id: 'campus-hl', type: 'line', source: 'campus', filter: ['in', ['get', 'id'], ['literal', []]], paint: { 'line-color': '#1D1930', 'line-width': 2.5 } });
      m.on('click', 'campus-fill', ev => { const id = ev.features?.[0]?.properties?.id; if (typeof id === 'string') cb.current.onPick('building', id); });
      m.on('mouseenter', 'campus-fill', () => { m.getCanvas().style.cursor = 'pointer'; });
      m.on('mouseleave', 'campus-fill', () => { m.getCanvas().style.cursor = ''; });
    });
    const zoomClass = () => el.classList.toggle('gl-far', m.getZoom() < 15.6);
    m.on('zoom', zoomClass);
    zoomClass();
    const lab = labels.current;
    return () => {
      window.clearTimeout(timer);
      lab.forEach(mk => mk.remove()); lab.clear();
      pois.current.forEach(mk => mk.remove()); pois.current = [];
      meMarker.current?.remove(); meMarker.current = null;
      map.current = null;
      try { m.remove(); } catch { /* already gone */ }
    };
    // the data object is fixed per mount (corrections reload the component)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  /* building labels: HTML in our own font (Kazakh letters), so they do not depend on the tile server's glyphs */
  useEffect(() => {
    const m = map.current;
    if (!m) return;
    labels.current.forEach(mk => mk.remove()); labels.current.clear();
    for (const b of data.buildings) {
      const btn = document.createElement('button');
      btn.type = 'button';
      btn.className = `gl-label gl-${b.kind}`;
      btn.dataset.building = b.id;
      // far out a short badge (corp number, №, house number), close in the full name
      const short = document.createElement('span'), full = document.createElement('span');
      short.className = 's'; full.className = 'f';
      short.textContent = shortLabel(b, L); full.textContent = L(b.name);
      btn.append(short, full);
      btn.setAttribute('aria-label', `${L(b.name)}${b.address ? ', ' + L(b.address) : ''}`);
      btn.addEventListener('click', ev => { ev.stopPropagation(); cb.current.onPick('building', b.id); });
      labels.current.set(b.id, new Marker({ element: btn }).setLngLat(b.centroid).addTo(m));
    }
  }, [data, L, lang]);

  /* highlight */
  useEffect(() => {
    const m = map.current;
    labels.current.forEach((mk, id) => mk.getElement().classList.toggle('on', hl.includes(id)));
    if (!m) return;
    const apply = () => { if (m.getLayer('campus-hl')) m.setFilter('campus-hl', ['in', ['get', 'id'], ['literal', hl]]); };
    if (m.isStyleLoaded()) apply(); else m.once('load', apply);
  }, [hl]);

  /* places */
  useEffect(() => {
    const m = map.current;
    pois.current.forEach(mk => mk.remove()); pois.current = [];
    if (!m || !showPois) return;
    for (const p of data.pois) {
      const c = POI_CAT[p.cat];
      const btn = document.createElement('button');
      btn.type = 'button';
      btn.className = `gl-poi gl-poi-${p.cat}`;
      btn.dataset.poi = p.id;
      btn.innerHTML = svgIcon(c.icon);
      btn.setAttribute('aria-label', `${p.name}, ${tt(c.l[0], c.l[1])}`);
      btn.addEventListener('click', ev => { ev.stopPropagation(); cb.current.onPick('poi', p.id); });
      pois.current.push(new Marker({ element: btn }).setLngLat(p.at).addTo(m));
    }
  }, [data, showPois, tt]);

  /* fly to the focused building / place (only when it changes, not on every render) */
  const fid = focus?.id ?? '', flon = focus?.at[0] ?? 0, flat = focus?.at[1] ?? 0;
  useEffect(() => {
    const m = map.current;
    if (!m || !fid) return;
    const b = data.buildings.find(x => x.id === fid);
    if (b?.polygon) {
      const bounds = b.polygon.reduce((acc, p) => acc.extend(p), new LngLatBounds(b.polygon[0], b.polygon[0]));
      m.fitBounds(bounds, { padding: 60, maxZoom: 18, duration: 600 });
    } else m.flyTo({ center: [flon, flat], zoom: Math.max(m.getZoom(), 17), duration: 600 });
  }, [fid, flon, flat, data]);

  /* my position */
  useEffect(() => {
    const m = map.current;
    if (!m) return;
    if (!me) { meMarker.current?.remove(); meMarker.current = null; return; }
    if (!meMarker.current) {
      const dot = document.createElement('div');
      dot.className = 'gl-me';
      dot.setAttribute('aria-label', tt('Сіз осындасыз', 'Вы здесь'));
      meMarker.current = new Marker({ element: dot }).setLngLat([me.lon, me.lat]).addTo(m);
      m.flyTo({ center: [me.lon, me.lat], zoom: Math.max(m.getZoom(), 16), duration: 600 });
    } else meMarker.current.setLngLat([me.lon, me.lat]);
  }, [me, tt]);

  return <div className="gl-box" id="campusMap" ref={box} role="region" aria-label={tt('Кампус картасы', 'Карта кампуса')} />;
}
