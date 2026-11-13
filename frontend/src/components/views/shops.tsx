'use client';
/* Which campus shops a student can really order from (lib/shops.ts): the café and print lists, the home shortcut and
   the home tiles all ask here, so a sample («Демо») shop never reaches a real student. One request per list for the
   whole page (60 s), whoever asks first. */
import { useEffect, useState } from 'react';
import { useApp } from '@/components/app';
import { Empty, Icon } from '@/components/ui';
import { useFeature } from '@/components/views/common';
import { api } from '@/lib/account';
import { partnerHref, useConfig } from '@/lib/config';
import { liveShops, type ShopLike } from '@/lib/shops';

export type ShopKind = 'cafe' | 'print';
const PATH: Record<ShopKind, [string, string]> = { cafe: ['/api/cafes', 'cafes'], print: ['/api/print/shops', 'shops'] };
const TTL = 60_000;
const memo: Partial<Record<ShopKind, { at: number; p: Promise<ShopLike[]> }>> = {};

function fetchShops(kind: ShopKind): Promise<ShopLike[]> {
  const m = memo[kind];
  if (m && Date.now() - m.at < TTL) return m.p;
  const [path, key] = PATH[kind];
  const p = api<Record<string, ShopLike[]>>(path).then(r => (Array.isArray(r?.[key]) ? r[key] : []));
  memo[kind] = { at: Date.now(), p };
  p.catch(() => { delete memo[kind]; });
  return p;
}

/** the shops of a kind a student sees: null while loading, [] when the feature is off, the API failed or only samples exist */
export function useLiveShops(kind: ShopKind): ShopLike[] | null {
  const on = useFeature(kind);
  const cfg = useConfig();
  const [list, setList] = useState<ShopLike[] | null>(null);
  useEffect(() => {
    if (!on) return;
    let live = true;
    fetchShops(kind).then(l => { if (live) setList(l); }, () => { if (live) setList([]); });
    return () => { live = false; };
  }, [on, kind]);
  if (!on) return [];
  return list === null ? null : liveShops(list, cfg.sampleShops);
}

/** no real café / print shop yet: say it is coming, and how a shop joins */
export function ShopsComingSoon({ kind }: { kind: ShopKind }) {
  const { tt, lang } = useApp();
  const cafe = kind === 'cafe';
  return (
    <div id={cafe ? 'cafeSoon' : 'printSoon'}>
      <Empty icon={cafe ? 'cup' : 'file'} action={
        <a className="btn ghost" href={partnerHref(kind, lang)} target="_blank" rel="noopener" id={cafe ? 'cafePartner' : 'printPartner'}>
          <Icon n="ext" s={18} /> {tt('Серіктес болу', 'Стать партнёром')}
        </a>
      }>
        {cafe
          ? tt('Кампусыңыздағы кофеханадан алдын ала тапсырыс беру жақында іске қосылады. Кофехана иесі болсаңыз, бізге жазыңыз.',
            'Предзаказ в кофейне вашего кампуса скоро заработает. Если вы владелец кофейни, напишите нам.')
          : tt('Кампусыңыздағы полиграфияға файл жіберу жақында іске қосылады. Полиграфия иесі болсаңыз, бізге жазыңыз.',
            'Отправка файлов в полиграфию вашего кампуса скоро заработает. Если вы владелец полиграфии, напишите нам.')}
      </Empty>
    </div>
  );
}
