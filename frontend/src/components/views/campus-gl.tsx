'use client';
/* The real campus map: MapLibre GL JS with our flat style (lib/map-style.ts) over OpenFreeMap tiles, our buildings
   (lib/data/campus-map.json) as 3D volumes (floors × 3.3 m) with labels, place pins with our icons, the GPS dot.
   Like 2GIS: it opens top-down (pitch 0, north up); the volumes show when the student tilts (two fingers or «3D»,
   pitch 50°, the main building's front towards the viewer); the compass returns to north and pitch 0. The last
   choice is kept on the device. Extrusions only from zoom 15 (low-end phones); no camera animation with
   prefers-reduced-motion.
   Loaded only on the map page (map.tsx imports this file dynamically), so MapLibre stays out of every other page.
   When the library, WebGL or the base tiles fail, it calls onFail and the page shows the offline plan instead. */
import 'maplibre-gl/dist/maplibre-gl.css';
import { useEffect, useRef } from 'react';
import { AttributionControl, LngLatBounds, Map as MLMap, Marker, NavigationControl, setWorkerUrl } from 'maplibre-gl';
import { useApp } from '@/components/app';
import { IC } from '@/lib/icons';
import { ASTANA, CAMPUS_BOUNDS, POI_CAT, facingBearing, type CampusMapData, type LngLat, type MapBuilding } from '@/lib/campus-map';
import { PALETTES, mapStyle, type MapTheme } from '@/lib/map-style';

export interface GLProps {
  data: CampusMapData;
  /** building / place ids to highlight (search hits, the selected one) */
  hl: string[];
  /** fly here when it changes */
  focus: { id: string; at: LngLat } | null;
  showPois: boolean;
  /** «SIVA» or «Кешкі қала»; the page remounts the map when it changes */
  theme: MapTheme;
  /** «Спутник»: a raster from the configured provider (GET /api/config mapSatellite) under our outlines; null = «Схема» */
  satellite: { tiles: string; attribution: string; maxzoom: number } | null;
  me: { lat: number; lon: number; acc: number } | null;
  onPick: (type: 'building' | 'poi', id: string) => void;
  onFail: (why: string) => void;
  onReady: () => void;
}

/** the 3D tilt and the device key that remembers it */
const PITCH_3D = 50;
const KEY_3D = 'studenthub.map3d';
const read3d = () => { try { return window.localStorage.getItem(KEY_3D) === '1'; } catch { return false; } };
const save3d = (on: boolean) => { try { window.localStorage.setItem(KEY_3D, on ? '1' : '0'); } catch { /* private mode */ } };
const reduced = () => { try { return window.matchMedia('(prefers-reduced-motion: reduce)').matches; } catch { return false; } };
const dur = (ms: number) => (reduced() ? 0 : ms);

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
      properties: { id: b.id, kind: b.kind, h: (b.floors || 2) * 3.3 },
      geometry: { type: 'Polygon' as const, coordinates: [b.polygon!] },
    })),
  };
}

export default function CampusGL({ data, hl, focus, showPois, theme, satellite, me, onPick, onFail, onReady }: GLProps) {
  const C = PALETTES[theme];
  const { L, tt, lang } = useApp();
  const box = useRef<HTMLDivElement>(null);
  const map = useRef<MLMap | null>(null);
  const labels = useRef<Map<string, Marker>>(new Map());
  const pois = useRef<Marker[]>([]);
  const meMarker = useRef<Marker | null>(null);
  const btn3d = useRef<HTMLButtonElement | null>(null);
  const hlRef = useRef<string[]>(hl);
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
      const tilt = read3d();
      m = new MLMap({
        container: el, style: mapStyle(undefined, theme), bounds: CAMPUS_BOUNDS, fitBoundsOptions: { padding: 16 },
        maxBounds: [[ASTANA.west, ASTANA.south], [ASTANA.east, ASTANA.north]], minZoom: 11, maxZoom: 19, maxPitch: 60,
        pitch: tilt ? PITCH_3D : 0, bearing: tilt ? facingBearing(data.buildings.find(b => b.id === 'b1')) : 0,
        attributionControl: false, dragRotate: true, pitchWithRotate: true, touchPitch: true,
      });
    } catch (e) {
      fail(e instanceof Error ? e.message : 'init');
      return;
    }
    map.current = m;
    m.addControl(new AttributionControl({ compact: true }), 'bottom-right');
    // the compass (with pitch shown) returns to north and pitch 0
    m.addControl(new NavigationControl({ showCompass: true, visualizePitch: true }), 'top-right');
    // «3D»: tilt on / off, next to the zoom buttons
    const ctl = document.createElement('div');
    ctl.className = 'maplibregl-ctrl maplibregl-ctrl-group';
    const b3 = document.createElement('button');
    b3.type = 'button'; b3.className = 'gl-3d'; b3.textContent = '3D'; b3.id = 'map3d';
    b3.setAttribute('aria-label', tt('Көлемді көрініс (3D)', 'Объёмный вид (3D)'));
    ctl.append(b3);
    // no volumes on the satellite: no «3D» there (two-finger tilt still works)
    if (!satellite) m.addControl({ onAdd: () => ctl, onRemove: () => ctl.remove() }, 'top-right');
    btn3d.current = b3;
    const sync = () => {
      const on = m.getPitch() > 5;
      b3.setAttribute('aria-pressed', String(on));
      el.dataset.view = on ? '3d' : '2d';
      return on;
    };
    b3.addEventListener('click', () => {
      const on = !(m.getPitch() > 5);
      save3d(on);
      m.easeTo(on ? { pitch: PITCH_3D, bearing: facingBearing(data.buildings.find(b => b.id === 'b1')), duration: dur(500) } : { pitch: 0, bearing: 0, duration: dur(500) });
    });
    m.on('pitchend', () => save3d(sync()));
    sync();
    const timer = window.setTimeout(() => fail('timeout'), BASE_TIMEOUT_MS);
    // a failed fetch (the TileJSON, a tile, the worker) before the base map shows means no map; style warnings (a
    // source layer a tile set lacks) do not
    m.on('error', e => {
      const err = e.error as (Error & { status?: number; url?: string }) | undefined;
      const src = (e as unknown as { sourceId?: string }).sourceId;
      const fetchFail = !!err && (typeof err.status === 'number' || /fetch|network|worker|load/i.test(err.message || ''));
      if (!baseOk && src !== 'sat' && (src === 'base' || fetchFail)) fail(String(err?.message || 'error'));
    });
    m.on('sourcedata', e => {
      // a real tile of the base map, not just its TileJSON ('metadata'): a 5xx / 429 / CSP-blocked tile set must still
      // fall back to the plan
      if (e.sourceId === 'base' && e.sourceDataType !== 'metadata' && e.tile && !failed && !baseOk) {
        baseOk = true;
        window.clearTimeout(timer);
        cb.current.onReady();
      }
    });
    m.on('load', () => {
      // the container may have changed size while the style loaded
      m.resize();
      // satellite: the provider's raster over the base map (network only: the service worker never caches it)
      if (satellite) {
        m.addSource('sat', { type: 'raster', tiles: [satellite.tiles], tileSize: 256, maxzoom: satellite.maxzoom, attribution: satellite.attribution });
        m.addLayer({ id: 'sat', type: 'raster', source: 'sat' });
      }
      el.dataset.base = satellite ? 'satellite' : 'scheme';
      m.addSource('campus', { type: 'geojson', data: buildingsGeo(data) });
      const kindColor = (soft: boolean) => ['match', ['get', 'kind'], 'study', soft ? C.studySoft : C.study, 'dorm', soft ? C.dormSoft : C.dorm, soft ? C.otherSoft : C.other];
      m.addLayer({ id: 'campus-fill', type: 'fill', source: 'campus', paint: { 'fill-color': kindColor(true) as never, 'fill-opacity': satellite ? 0 : 0.9 } });
      m.addLayer({ id: 'campus-line', type: 'line', source: 'campus', paint: { 'line-color': satellite ? C.accent : kindColor(false) as never, 'line-width': satellite ? 1.5 : 1 } });
      m.addLayer({ id: 'campus-hl', type: 'line', source: 'campus', filter: ['in', ['get', 'id'], ['literal', []]], paint: { 'line-color': '#1D1930', 'line-width': 2.5 } });
      // the volumes: floors × 3.3 m (2 floors when unknown), flat colour; the light shades the sides a little darker
      // on the satellite the photo shows the volumes: outlines only
      if (!satellite) m.addLayer({ id: 'campus-3d', type: 'fill-extrusion', source: 'campus', minzoom: 15, paint: {
        'fill-extrusion-color': ['case', ['in', ['get', 'id'], ['literal', hlRef.current]], C.accent, kindColor(true)] as never,
        'fill-extrusion-height': ['get', 'h'], 'fill-extrusion-base': 0, 'fill-extrusion-opacity': 0.95, 'fill-extrusion-vertical-gradient': false } });
      m.on('click', 'campus-3d', ev => { const id = ev.features?.[0]?.properties?.id; if (typeof id === 'string') cb.current.onPick('building', id); });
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
    hlRef.current = hl;
    const apply = () => {
      if (m.getLayer('campus-hl')) m.setFilter('campus-hl', ['in', ['get', 'id'], ['literal', hl]]);
      if (m.getLayer('campus-3d')) m.setPaintProperty('campus-3d', 'fill-extrusion-color', ['case', ['in', ['get', 'id'], ['literal', hl]], C.accent,
        ['match', ['get', 'kind'], 'study', C.studySoft, 'dorm', C.dormSoft, C.otherSoft]]);
    };
    if (m.isStyleLoaded()) apply(); else m.once('load', apply);
  }, [hl, C]);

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
      m.fitBounds(bounds, { padding: 60, maxZoom: 18, duration: dur(600) });
    } else m.flyTo({ center: [flon, flat], zoom: Math.max(m.getZoom(), 17), duration: dur(600) });
  }, [fid, flon, flat, data]);

  /* my position */
  useEffect(() => {
    const m = map.current;
    if (!m) return;
    if (!me) { meMarker.current?.remove(); meMarker.current = null; return; }
    if (!meMarker.current) {
      const dot = document.createElement('div');
      dot.className = 'gl-me';
      dot.setAttribute('role', 'img');
      dot.setAttribute('aria-label', tt('Сіз осындасыз', 'Вы здесь'));
      meMarker.current = new Marker({ element: dot }).setLngLat([me.lon, me.lat]).addTo(m);
      m.flyTo({ center: [me.lon, me.lat], zoom: Math.max(m.getZoom(), 16), duration: dur(600) });
    } else meMarker.current.setLngLat([me.lon, me.lat]);
  }, [me, tt]);

  return <div className="gl-box" id="campusMap" ref={box} role="region" aria-label={tt('Кампус картасы', 'Карта кампуса')} />;
}
