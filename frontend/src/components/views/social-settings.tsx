'use client';
/* «Жекелендірілген ұсыныстар» in Параметрлер → Құпиялылық: the switch of the personalized tab of «Студент ағыны»
   (docs/SOCIAL_REC.md). Shown to a signed-in student while the feed and `features.social_rec` are on. Off: nothing the
   student sees is logged any more, what was learned is deleted on the server, and «Сен үшін» is the common feed. */
import { useEffect, useState } from 'react';
import { useApp } from '@/components/app';
import { errText } from '@/components/views/common';
import { useConfigState } from '@/lib/config';
import { socialApi, useSocial } from '@/lib/social-api';

export function SocialPersonalize() {
  const { tt, lang, toast } = useApp();
  const rec = useConfigState().config.features.social_rec === true;
  // the cached probe only: every student opens Параметрлер, and this row is not worth a request to /api/social
  const s = useSocial(lang, false);
  const show = rec && s.state === 'on' && s.uid > 0;
  const [on, setOn] = useState<boolean | null>(null);
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    if (!show) return;
    let live = true;
    socialApi.settings(lang).then(r => { if (live) setOn(r.personalize !== false); }, () => { /* the row stays hidden */ });
    return () => { live = false; };
  }, [show, lang]);
  if (!show || on === null) return null;
  const turn = async (v: boolean) => {
    if (busy) return;
    setBusy(true); setOn(v);
    try { const r = await socialApi.setSettings(v, lang); setOn(r.personalize !== false); }
    catch (e) { setOn(!v); toast(errText(e)); }
    finally { setBusy(false); }
  };
  return (
    <label className="row toggle-row">
      <span className="row-main"><span className="row-title">{tt('Жекелендірілген ұсыныстар', 'Персональные рекомендации')}</span>
        <span className="row-sub">{tt('«Студент ағынындағы» «Сен үшін» лентасы нені оқығаныңызға қарай құрылады. Өшірсеңіз, жиналған дерек жойылып, жалпы лента көрсетіледі.', 'Лента «Для вас» в «Студенческой ленте» строится по тому, что вы читаете. Если выключить, собранные данные удаляются и показывается общая лента.')}</span></span>
      <input type="checkbox" id="socialPersonalize" checked={on} disabled={busy} onChange={e => void turn(e.target.checked)} />
    </label>
  );
}
