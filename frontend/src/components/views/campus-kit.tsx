'use client';
/* The real campus map's UI and logic, loaded in one lazy chunk by map.tsx (with the data file): the building / place
   sheets, the search, the corrections overlay. Other pages never load it. */
import { useApp } from '@/components/app';
import { Icon } from '@/components/ui';
import { KIND_L } from '@/lib/data/campus';
import { POI_CAT, type MapHit } from '@/lib/campus-map';

export { BuildingInfo, PoiInfo, MapReportSheet } from '@/components/views/campus-sheet';
export { applyFixes, loadCampusMap, searchMap } from '@/lib/campus-map';

export function HitRow({ h, onPick }: { h: MapHit; onPick: (h: MapHit) => void }) {
  const { tt, tp, L } = useApp();
  if (h.type === 'building') {
    const b = h.item;
    const sub = [b.corp ? tt(`${b.corp} корпус`, `${b.corp} корпус`) : tp(KIND_L[b.kind]), b.address ? L(b.address) : ''].filter(Boolean).join(' · ');
    return (
      <button className="row map-hit" type="button" data-building={b.id} onClick={() => onPick(h)}>
        <span className={`bnum bnum-${b.kind}`}><Icon n={b.kind === 'dorm' ? 'bed' : 'building'} s={18} /></span>
        <span className="row-main"><span className="row-title">{L(b.name)}</span><span className="row-sub">{sub}</span></span>
        <span className="chev"><Icon n="chev" s={18} /></span>
      </button>
    );
  }
  const p = h.item, c = POI_CAT[p.cat];
  return (
    <button className="row map-hit" type="button" data-poi={p.id} onClick={() => onPick(h)}>
      <span className="bnum bnum-poi"><Icon n={c.icon} s={18} /></span>
      <span className="row-main"><span className="row-title">{p.name}</span><span className="row-sub">{tt(c.l[0], c.l[1])} · {p.address}</span></span>
      <span className="chev"><Icon n="chev" s={18} /></span>
    </button>
  );
}
