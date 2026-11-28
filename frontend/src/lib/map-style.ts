/* The campus map's own flat style (white / grey, 1px lines, no extrusion, no blur) over OpenMapTiles-schema vector
   tiles. Default source: OpenFreeMap (no key, no SLA). Self-hosted later: an Astana PMTiles extract in the same
   OpenMapTiles schema behind `pmtiles serve` (docs/CAMPUS_MAP.md), switched by NEXT_PUBLIC_MAP_TILEJSON and
   NEXT_PUBLIC_MAP_GLYPHS at build time (next.config.ts adds that origin to the CSP). Tested in campus-map.test.ts. */
import type { StyleSpecification } from 'maplibre-gl';

export interface TileConfig { provider: 'openfreemap' | 'self'; tilejson: string; glyphs: string; origins: string[] }

const OFM = 'https://tiles.openfreemap.org';

/** pass the NEXT_PUBLIC_MAP_* values (literal process.env reads: Next inlines only those) */
export function tileConfig(env: { NEXT_PUBLIC_MAP_TILEJSON?: string; NEXT_PUBLIC_MAP_GLYPHS?: string }): TileConfig {
  const tj = (env.NEXT_PUBLIC_MAP_TILEJSON || '').trim();
  if (/^https:\/\//.test(tj)) {
    const glyphs = (env.NEXT_PUBLIC_MAP_GLYPHS || '').trim() || `${OFM}/fonts/{fontstack}/{range}.pbf`;
    const origins = [...new Set([new URL(tj).origin, new URL(glyphs.replace(/[{}]/g, '')).origin])];
    return { provider: 'self', tilejson: tj, glyphs, origins };
  }
  return { provider: 'openfreemap', tilejson: `${OFM}/planet`, glyphs: `${OFM}/fonts/{fontstack}/{range}.pbf`, origins: [OFM] };
}

export const TILES = tileConfig({ NEXT_PUBLIC_MAP_TILEJSON: process.env.NEXT_PUBLIC_MAP_TILEJSON, NEXT_PUBLIC_MAP_GLYPHS: process.env.NEXT_PUBLIC_MAP_GLYPHS });

/** shown in the map corner (OSMF attribution guidelines: «© OpenStreetMap contributors» linked to /copyright) */
export const ATTRIBUTION = '<a href="https://www.openstreetmap.org/copyright" target="_blank" rel="noopener">© OpenStreetMap contributors</a> · '
  + '<a href="https://openmaptiles.org/" target="_blank" rel="noopener">© OpenMapTiles</a>';

/* palette: the app's light map (the old plan was light in both themes too) */
export const MAP_COLORS = {
  ground: '#F7F7F5', park: '#ECEFE8', water: '#DCE3E8', building: '#ECEBE8', buildingLine: '#DEDCD7',
  road: '#FFFFFF', roadLine: '#D9D7D2', path: '#CFCCC6', label: '#6E6A64', labelHalo: '#FFFFFF',
  study: '#2D5CB8', dorm: '#5A3FC0', other: '#964212', studySoft: '#DCE5F6', dormSoft: '#E6E0F7', otherSoft: '#F3E4D8',
};
const C = MAP_COLORS;
const FONT = ['Noto Sans Regular'];

export function mapStyle(t: TileConfig = TILES): StyleSpecification {
  return {
    version: 8,
    glyphs: t.glyphs,
    sources: { base: { type: 'vector', url: t.tilejson, attribution: ATTRIBUTION } },
    layers: [
      { id: 'ground', type: 'background', paint: { 'background-color': C.ground } },
      { id: 'park', type: 'fill', source: 'base', 'source-layer': 'park', paint: { 'fill-color': C.park } },
      { id: 'landcover', type: 'fill', source: 'base', 'source-layer': 'landcover', filter: ['in', ['get', 'class'], ['literal', ['grass', 'wood', 'farmland']]], paint: { 'fill-color': C.park } },
      { id: 'water', type: 'fill', source: 'base', 'source-layer': 'water', paint: { 'fill-color': C.water } },
      { id: 'waterway', type: 'line', source: 'base', 'source-layer': 'waterway', paint: { 'line-color': C.water, 'line-width': 1 } },
      { id: 'building', type: 'fill', source: 'base', 'source-layer': 'building', minzoom: 14, paint: { 'fill-color': C.building, 'fill-outline-color': C.buildingLine } },
      { id: 'path', type: 'line', source: 'base', 'source-layer': 'transportation', minzoom: 15, filter: ['in', ['get', 'class'], ['literal', ['path', 'track']]],
        paint: { 'line-color': C.path, 'line-width': 1, 'line-dasharray': [2, 2] } },
      { id: 'road-case', type: 'line', source: 'base', 'source-layer': 'transportation', filter: ['in', ['get', 'class'], ['literal', ['motorway', 'trunk', 'primary', 'secondary', 'tertiary', 'minor', 'service']]],
        layout: { 'line-cap': 'round', 'line-join': 'round' },
        paint: { 'line-color': C.roadLine, 'line-width': ['interpolate', ['linear'], ['zoom'], 12, 1, 16, 9, 19, 26] } },
      { id: 'road', type: 'line', source: 'base', 'source-layer': 'transportation', filter: ['in', ['get', 'class'], ['literal', ['motorway', 'trunk', 'primary', 'secondary', 'tertiary', 'minor', 'service']]],
        layout: { 'line-cap': 'round', 'line-join': 'round' },
        paint: { 'line-color': C.road, 'line-width': ['interpolate', ['linear'], ['zoom'], 12, 0.5, 16, 7, 19, 24] } },
      { id: 'road-name', type: 'symbol', source: 'base', 'source-layer': 'transportation_name', minzoom: 14,
        layout: { 'symbol-placement': 'line', 'text-field': ['coalesce', ['get', 'name:kk'], ['get', 'name']], 'text-font': FONT, 'text-size': 12 },
        paint: { 'text-color': C.label, 'text-halo-color': C.labelHalo, 'text-halo-width': 1.5 } },
      { id: 'place', type: 'symbol', source: 'base', 'source-layer': 'place', maxzoom: 15,
        layout: { 'text-field': ['coalesce', ['get', 'name:kk'], ['get', 'name']], 'text-font': FONT, 'text-size': 12 },
        paint: { 'text-color': C.label, 'text-halo-color': C.labelHalo, 'text-halo-width': 1.5 } },
    ],
  };
}
