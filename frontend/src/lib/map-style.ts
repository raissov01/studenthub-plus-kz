/* The campus map's own flat style (white / grey, 1px lines, no blur, no gradients; city buildings as light-grey volumes
   from zoom 15 where the tiles have render_height) over OpenMapTiles-schema vector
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

/* palettes. «SIVA»: the app's light map (white / grey; light in both app themes, like the old plan). «Кешкі қала»
   (evening city): a sunset palette — colours only, the same flat layers (solid fills, 1px lines, no glow, no
   gradients): coral land, sand parks, teal water, hot-pink / orange main roads, violet minor roads and building
   sides, the campus in magenta with a lighter roof, dark navy labels on a light halo. Contrast checked in
   campus-map.test.ts (labels ≥ 4.5:1 on halo and on land). */
export type MapTheme = 'siva' | 'evening';
export interface MapPalette {
  ground: string; park: string; water: string; building: string; buildingLine: string; city3d: string;
  roadMain: string; roadMid: string; roadMinor: string; roadLine: string; path: string; label: string; labelHalo: string;
  /** the extrusion light: its colour tints the shaded sides */
  light: string; lightIntensity: number;
  accent: string; study: string; dorm: string; other: string; studySoft: string; dormSoft: string; otherSoft: string;
}
export const PALETTES: Record<MapTheme, MapPalette> = {
  siva: {
    ground: '#F7F7F5', park: '#ECEFE8', water: '#DCE3E8', building: '#ECEBE8', buildingLine: '#DEDCD7', city3d: '#E6E5E1',
    roadMain: '#FFFFFF', roadMid: '#FFFFFF', roadMinor: '#FFFFFF', roadLine: '#D9D7D2', path: '#CFCCC6', label: '#5F5B56', labelHalo: '#FFFFFF',
    light: '#FFFFFF', lightIntensity: 0.3,
    accent: '#5B45C9', study: '#2D5CB8', dorm: '#5A3FC0', other: '#964212', studySoft: '#DCE5F6', dormSoft: '#E6E0F7', otherSoft: '#F3E4D8',
  },
  evening: {
    ground: '#F8CDB4', park: '#EBD39B', water: '#2FB3AE', building: '#F2B49C', buildingLine: '#D98F7A', city3d: '#F0A88E',
    roadMain: '#FF4F9A', roadMid: '#FF8A3D', roadMinor: '#6B3FA0', roadLine: '#B23A78', path: '#7C4BB0', label: '#1B1D3A', labelHalo: '#FFF4EC',
    light: '#D9C2FF', lightIntensity: 0.45,
    accent: '#1B1D3A', study: '#A3175F', dorm: '#A3175F', other: '#A3175F', studySoft: '#E8459A', dormSoft: '#E8459A', otherSoft: '#E8459A',
  },
};
export const THEME_NAME: Record<MapTheme, [string, string]> = { siva: ['SIVA', 'SIVA'], evening: ['Кешкі қала', 'Вечерний город'] };
/** the light palette the rest of the code (campus layers) reads by default */
export const MAP_COLORS = PALETTES.siva;

/** WCAG 2 contrast ratio of two #RRGGBB colours */
export function contrast(a: string, b: string): number {
  const lum = (h: string) => {
    const c = [1, 3, 5].map(i => parseInt(h.slice(i, i + 2), 16) / 255).map(v => (v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4));
    return 0.2126 * c[0] + 0.7152 * c[1] + 0.0722 * c[2];
  };
  const [x, y] = [lum(a), lum(b)].sort((p, q) => q - p);
  return (x + 0.05) / (y + 0.05);
}
const FONT = ['Noto Sans Regular'];

export function mapStyle(t: TileConfig = TILES, theme: MapTheme = 'siva'): StyleSpecification {
  const C = PALETTES[theme];
  return {
    version: 8,
    glyphs: t.glyphs,
    // a soft light from the viewer: tops stay white, the sides a shade darker (no gradients)
    light: { anchor: 'viewport', color: C.light, intensity: C.lightIntensity },
    sources: { base: { type: 'vector', url: t.tilejson, attribution: ATTRIBUTION } },
    layers: [
      { id: 'ground', type: 'background', paint: { 'background-color': C.ground } },
      { id: 'park', type: 'fill', source: 'base', 'source-layer': 'park', paint: { 'fill-color': C.park } },
      { id: 'landcover', type: 'fill', source: 'base', 'source-layer': 'landcover', filter: ['in', ['get', 'class'], ['literal', ['grass', 'wood', 'farmland']]], paint: { 'fill-color': C.park } },
      { id: 'water', type: 'fill', source: 'base', 'source-layer': 'water', paint: { 'fill-color': C.water } },
      { id: 'waterway', type: 'line', source: 'base', 'source-layer': 'waterway', paint: { 'line-color': C.water, 'line-width': 1 } },
      { id: 'building', type: 'fill', source: 'base', 'source-layer': 'building', minzoom: 14, paint: { 'fill-color': C.building, 'fill-outline-color': C.buildingLine } },
      // city volumes: only where the tile has a height, only from zoom 15 (cheap on low-end phones)
      { id: 'building-3d', type: 'fill-extrusion', source: 'base', 'source-layer': 'building', minzoom: 15,
        filter: ['has', 'render_height'],
        paint: { 'fill-extrusion-color': C.city3d, 'fill-extrusion-height': ['coalesce', ['get', 'render_height'], ['get', 'height'], 0],
          'fill-extrusion-base': ['coalesce', ['get', 'render_min_height'], ['get', 'min_height'], 0], 'fill-extrusion-opacity': 0.8, 'fill-extrusion-vertical-gradient': false } },
      { id: 'path', type: 'line', source: 'base', 'source-layer': 'transportation', minzoom: 15, filter: ['in', ['get', 'class'], ['literal', ['path', 'track']]],
        paint: { 'line-color': C.path, 'line-width': 1, 'line-dasharray': [2, 2] } },
      { id: 'road-case', type: 'line', source: 'base', 'source-layer': 'transportation', filter: ['in', ['get', 'class'], ['literal', ['motorway', 'trunk', 'primary', 'secondary', 'tertiary', 'minor', 'service']]],
        layout: { 'line-cap': 'round', 'line-join': 'round' },
        paint: { 'line-color': C.roadLine, 'line-width': ['interpolate', ['linear'], ['zoom'], 12, 1, 16, 9, 19, 26] } },
      { id: 'road', type: 'line', source: 'base', 'source-layer': 'transportation', filter: ['in', ['get', 'class'], ['literal', ['motorway', 'trunk', 'primary', 'secondary', 'tertiary', 'minor', 'service']]],
        layout: { 'line-cap': 'round', 'line-join': 'round' },
        paint: { 'line-color': ['match', ['get', 'class'], ['motorway', 'trunk', 'primary'], C.roadMain, ['secondary', 'tertiary'], C.roadMid, C.roadMinor], 'line-width': ['interpolate', ['linear'], ['zoom'], 12, 0.5, 16, 7, 19, 24] } },
      { id: 'road-name', type: 'symbol', source: 'base', 'source-layer': 'transportation_name', minzoom: 14,
        layout: { 'symbol-placement': 'line', 'text-field': ['coalesce', ['get', 'name:kk'], ['get', 'name']], 'text-font': FONT, 'text-size': 12 },
        paint: { 'text-color': C.label, 'text-halo-color': C.labelHalo, 'text-halo-width': 1.5 } },
      { id: 'place', type: 'symbol', source: 'base', 'source-layer': 'place', maxzoom: 15,
        layout: { 'text-field': ['coalesce', ['get', 'name:kk'], ['get', 'name']], 'text-font': FONT, 'text-size': 12 },
        paint: { 'text-color': C.label, 'text-halo-color': C.labelHalo, 'text-halo-width': 1.5 } },
    ],
  };
}
