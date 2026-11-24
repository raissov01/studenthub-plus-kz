/* Page geometry of the reader: every mark is stored in page-relative coordinates (0..1 of the page's width and
   height), so it lands on the same words at any zoom, on any screen, and in the exported PDF. Pure functions, no DOM. */

/** x, y, width, height — all 0..1 of the page */
export type NRect = [number, number, number, number];
/** x, y (0..1 of the page), pressure 0..1 */
export type NPoint = [number, number, number];
export interface Box { left: number; top: number; width: number; height: number }

const clamp01 = (v: number) => (Number.isFinite(v) ? Math.min(1, Math.max(0, v)) : 0);
/** 4 decimals: 0.1 px on a 1000 px page, and a short JSON */
export const round4 = (v: number) => Math.round(v * 1e4) / 1e4;

/** a screen rectangle (client px) → page-relative, clipped to the page */
export function normRect(r: Box, page: Box): NRect | null {
  if (page.width <= 0 || page.height <= 0) return null;
  const x0 = clamp01((r.left - page.left) / page.width), y0 = clamp01((r.top - page.top) / page.height);
  const x1 = clamp01((r.left + r.width - page.left) / page.width), y1 = clamp01((r.top + r.height - page.top) / page.height);
  if (x1 - x0 <= 0 || y1 - y0 <= 0) return null;
  return [round4(x0), round4(y0), round4(Math.min(x1 - x0, 1 - x0)), round4(Math.min(y1 - y0, 1 - y0))];
}

/** page-relative → CSS px inside a page box of this size */
export function denormRect(r: NRect, w: number, h: number): Box {
  return { left: r[0] * w, top: r[1] * h, width: r[2] * w, height: r[3] * h };
}

/** a pointer position (client px) → page-relative point with pressure (a mouse reports 0 or 0.5: treated as 0.5) */
export function normPoint(clientX: number, clientY: number, page: Box, pressure = 0.5): NPoint {
  const p = pressure > 0 && pressure <= 1 ? pressure : 0.5;
  return [round4(clamp01((clientX - page.left) / page.width)), round4(clamp01((clientY - page.top) / page.height)), round4(p)];
}

/** The client rects of a text selection (one per span fragment) merged into one rectangle per line, left to right:
    rects on the same line (vertical overlap ≥ half the smaller height) that touch or nearly touch join. Tiny and
    empty rects (line breaks) are dropped. Input and output are page-relative. */
export function mergeLineRects(rects: NRect[], gap = 0.01): NRect[] {
  const rs = rects.filter(r => r[2] > 0.0005 && r[3] > 0.0005).map(r => [...r] as NRect)
    .sort((a, b) => (Math.abs(a[1] - b[1]) < Math.min(a[3], b[3]) / 2 ? a[0] - b[0] : a[1] - b[1]));
  const out: NRect[] = [];
  for (const r of rs) {
    const last = out[out.length - 1];
    if (last) {
      const top = Math.max(last[1], r[1]), bottom = Math.min(last[1] + last[3], r[1] + r[3]);
      const sameLine = bottom - top >= Math.min(last[3], r[3]) / 2;
      if (sameLine && r[0] <= last[0] + last[2] + gap) {
        const x0 = Math.min(last[0], r[0]), y0 = Math.min(last[1], r[1]);
        const x1 = Math.max(last[0] + last[2], r[0] + r[2]), y1 = Math.max(last[1] + last[3], r[1] + r[3]);
        out[out.length - 1] = [round4(x0), round4(y0), round4(x1 - x0), round4(y1 - y0)];
        continue;
      }
    }
    out.push(r);
  }
  return out;
}

/** Drops points closer than `minDist` (page-relative) to the previous kept one, keeping the first and the last, so
    a stroke drawn slowly does not store thousands of points. */
export function simplify(points: NPoint[], minDist = 0.0015): NPoint[] {
  if (points.length <= 2) return points;
  const out: NPoint[] = [points[0]];
  for (let i = 1; i < points.length - 1; i++) {
    const p = points[i], q = out[out.length - 1];
    if (Math.hypot(p[0] - q[0], p[1] - q[1]) >= minDist) out.push(p);
  }
  out.push(points[points.length - 1]);
  return out;
}

/** Stroke width in CSS px for a page `pageW` px wide: `width` is relative to the page width; a pen's line follows
    the pressure (0.5 → the nominal width), a marker's does not. */
export function strokePx(width: number, pageW: number, pressure: number, tool: 'pen' | 'marker'): number {
  const base = width * pageW;
  return tool === 'marker' ? base : base * (0.5 + pressure);
}

/** distance from point p to segment ab */
function segDist(p: [number, number], a: [number, number], b: [number, number]): number {
  const dx = b[0] - a[0], dy = b[1] - a[1];
  const len = dx * dx + dy * dy;
  const t = len ? Math.max(0, Math.min(1, ((p[0] - a[0]) * dx + (p[1] - a[1]) * dy) / len)) : 0;
  return Math.hypot(p[0] - (a[0] + t * dx), p[1] - (a[1] + t * dy));
}

/** the eraser touches the stroke: the point (page-relative) is within `radius` of any segment, in the page's
    aspect (`aspect` = height / width, so a circle on screen stays a circle) */
export function hitsStroke(points: NPoint[], x: number, y: number, radius: number, aspect = 1.414): boolean {
  const P = (q: NPoint | [number, number]): [number, number] => [q[0], q[1] * aspect];
  const p = P([x, y]);
  if (points.length === 1) return Math.hypot(p[0] - P(points[0])[0], p[1] - P(points[0])[1]) <= radius;
  for (let i = 1; i < points.length; i++) if (segDist(p, P(points[i - 1]), P(points[i])) <= radius) return true;
  return false;
}

/** a highlight's rectangles contain the point */
export const hitsRects = (rects: NRect[], x: number, y: number) =>
  rects.some(r => x >= r[0] && x <= r[0] + r[2] && y >= r[1] && y <= r[1] + r[3]);

/** The zoom (CSS px per PDF point) that fits a page into the viewport: «width» fills the column (minus padding),
    «page» shows the whole page. The result is kept inside the reader's zoom range. */
export function fitScale(mode: 'width' | 'page', pageW: number, pageH: number, viewW: number, viewH: number, pad = 16): number {
  if (pageW <= 0 || pageH <= 0) return 1;
  const sw = Math.max(50, viewW - pad * 2) / pageW;
  const s = mode === 'width' ? sw : Math.min(sw, Math.max(50, viewH - pad * 2) / pageH);
  return clampZoom(s);
}
export const MIN_ZOOM = 0.25;
export const MAX_ZOOM = 6;
export const clampZoom = (z: number) => Math.min(MAX_ZOOM, Math.max(MIN_ZOOM, Number.isFinite(z) ? z : 1));

/** Which pages (1-based) to render: the ones intersecting the viewport plus `overscan` screens above and below.
    `tops` are the pages' top offsets inside the scroller (ascending), `heights` their heights. */
export function visiblePages(tops: number[], heights: number[], scrollTop: number, viewH: number, overscan = 1): number[] {
  const from = scrollTop - viewH * overscan, to = scrollTop + viewH * (1 + overscan);
  const out: number[] = [];
  // binary search for the first page whose bottom is below `from`
  let lo = 0, hi = tops.length;
  while (lo < hi) { const mid = (lo + hi) >> 1; if (tops[mid] + heights[mid] < from) lo = mid + 1; else hi = mid; }
  for (let i = lo; i < tops.length && tops[i] <= to; i++) out.push(i + 1);
  return out;
}

/** the page (1-based) that holds the line a third down the viewport: «the page you are reading» */
export function currentPage(tops: number[], scrollTop: number, viewH: number): number {
  const y = scrollTop + viewH / 3;
  let lo = 0, hi = tops.length - 1, ans = 0;
  while (lo <= hi) { const mid = (lo + hi) >> 1; if (tops[mid] <= y) { ans = mid; lo = mid + 1; } else hi = mid - 1; }
  return tops.length ? ans + 1 : 1;
}

/** Two-finger pinch: the new zoom from the distance between the fingers now and at the start. */
export function pinchZoom(startZoom: number, startDist: number, dist: number): number {
  if (startDist <= 0) return startZoom;
  return clampZoom(startZoom * (dist / startDist));
}

/** an SVG path through the points (page-relative → px), smoothed with quadratic curves through the midpoints */
export function strokePath(points: NPoint[], w: number, h: number): string {
  if (!points.length) return '';
  const P = (p: NPoint) => `${(p[0] * w).toFixed(1)} ${(p[1] * h).toFixed(1)}`;
  if (points.length === 1) return `M ${P(points[0])} l 0.01 0`;
  let d = `M ${P(points[0])}`;
  for (let i = 1; i < points.length - 1; i++) {
    const a = points[i], b = points[i + 1];
    const mid: NPoint = [(a[0] + b[0]) / 2, (a[1] + b[1]) / 2, a[2]];
    d += ` Q ${P(a)} ${P(mid)}`;
  }
  return d + ` L ${P(points[points.length - 1])}`;
}
