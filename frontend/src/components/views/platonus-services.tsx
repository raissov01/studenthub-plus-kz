'use client';
/* «Анықтама»: the ЦОО services SIVA lists (GET /api/me/platonus/services, backend live/services.go), grouped, with a
   plain-language line each. Online today: only «справка по месту требования» (the form below the catalog); every
   other service says where to file it until its Platonus form is verified (docs/PLATONUS_SERVICES.md). Tier 2
   (changes the study plan or personal data) carries «маңызды»; tier 3 is never filed here, only named with a link. */
import { useEffect, useState } from 'react';
import { useApp } from '@/components/app';
import { getServices } from '@/lib/platonus-data';
import { groupServices, type PltService, type PltServices } from '@/lib/platonus-view';

type T = (kk: string, ru: string) => string;
const GROUP: Record<string, [string, string]> = {
  general: ['Жалпы анықтамалар', 'Общие справки'],
  social: ['Әлеуметтік (ГЦВП, шәкіртақы)', 'Социальные (ГЦВП, стипендия)'],
  military: ['Әскери', 'Военные'],
  study: ['Оқу (транскрипт, ақы, көшірмелер)', 'Учёба (транскрипт, оплата, копии)'],
  contracts: ['Келісімшарт көшірмелері', 'Копии договоров'],
  applications: ['Өтініштер', 'Заявления'],
  important: ['Маңызды өтініштер', 'Важные заявления'],
};

function Item({ s, tt, pick }: { s: PltService; tt: T; pick: (s: { name: PltService['name'] }) => string }) {
  return (
    <li className="plt-item" data-service={s.id} data-tier={s.tier}>
      <div className="card-row">
        <b className="row-title" style={{ flex: 1, minWidth: 0 }}>{pick(s)}</b>
        {s.tier >= 2 ? <span className="badge b-sun">{tt('маңызды', 'важно')}</span> : null}
      </div>
      <p className="tiny muted">{pick({ name: s.purpose })}</p>
      {s.online ? (
        <p className="tiny"><span className="badge b-ok">{tt('онлайн, ~2 мин', 'онлайн, ~2 мин')}</span> {tt('Төмендегі формамен сұраңыз.', 'Закажите формой ниже.')}</p>
      ) : (
        <p className="tiny muted">{tt('SIVA арқылы онлайн өтінім әзірге жоқ: Platonus-та немесе ЦОО-да тапсырыңыз. Өтініміңіздің күйі осында көрінеді.', 'Онлайн-заявки через SIVA пока нет: подайте в Platonus или в ЦОО. Статус заявки будет виден здесь.')}</p>
      )}
    </li>
  );
}

export function ServicesCatalog() {
  const { tt, S } = useApp();
  const [data, setData] = useState<PltServices | null>(null);
  useEffect(() => {
    const ac = new AbortController();
    getServices(S.lang, ac.signal).then(setData, () => { /* the form below still works without the catalog */ });
    return () => ac.abort();
  }, [S.lang]);
  if (!data) return null;
  const pick = (s: { name: { kk: string; ru: string; en: string } }) => (S.lang === 'en' ? s.name.en : S.lang === 'ru' ? s.name.ru : s.name.kk);
  return (
    <section className="section" id="pltServices" aria-labelledby="pltServicesH">
      <h2 id="pltServicesH">{tt('Анықтама және өтініш түрлері', 'Виды справок и заявлений')}</h2>
      {groupServices(data.services).map(g => (
        <details key={g.group} className="card" data-group={g.group} open={g.group === 'general'}>
          <summary className="row-title">{tt(...GROUP[g.group])} <span className="tiny muted">({g.items.length})</span></summary>
          <ul className="plt-list">{g.items.map(s => <Item key={s.id} s={s} tt={tt} pick={pick} />)}</ul>
        </details>
      ))}
      {data.denied.length ? (
        <div className="card" id="pltDenied">
          <b>{tt('SIVA арқылы берілмейтін өтініштер', 'Заявления, которые не подаются через SIVA')}</b>
          <ul className="plt-list">{data.denied.map(d => <li key={d.id} className="tiny" data-service={d.id}>{pick(d)}</li>)}</ul>
          <p className="tiny muted">{tt('Бұл өтінішті Platonus-та немесе ЦОО-да тапсырыңыз.', 'Это заявление подаётся в Platonus или в ЦОО.')}{' '}
            <a href={data.platonusUrl} target="_blank" rel="noopener noreferrer">platonus.kazatu.kz</a></p>
        </div>
      ) : null}
    </section>
  );
}
