'use client';
/* «Анықтама»: the ЦОО services SIVA lists (GET /api/me/platonus/services, backend live/services.go), grouped, with a
   plain-language line each. Online today: only «справка по месту требования» (the form below the catalog); every
   other service says where to file it until its Platonus form is verified (docs/PLATONUS_SERVICES.md). Tier 2
   (changes the study plan or personal data) carries «маңызды»; tier 3 is never filed here, only named with a link. */
import { useEffect, useState } from 'react';
import { useApp } from '@/components/app';
import { getServices } from '@/lib/platonus-data';
import { groupServices, serviceState, type PltService, type PltServices } from '@/lib/platonus-view';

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

function Item({ s, tt, pick, onPick }: { s: PltService; tt: T; pick: (s: { name: PltService['name'] }) => string; onPick?: (s: PltService) => void }) {
  const st = serviceState(s);
  const when = s.family === 'region' ? tt('онлайн, ~2 мин', 'онлайн, ~2 мин')
    : s.delivery === 'pdf' ? (s.days ? tt(`ЦОО өңдейді, ~${s.days} күн; дайын болса PDF осында`, `ЦОО обрабатывает, ~${s.days} дн.; готовый PDF здесь`) : tt('ЦОО өңдейді; дайын болса PDF осында', 'ЦОО обрабатывает; готовый PDF здесь'))
      : (s.days ? tt(`ЦОО өңдейді, ~${s.days} күн; ЦОО-дан алыңыз`, `ЦОО обрабатывает, ~${s.days} дн.; заберите в ЦОО`) : tt('ЦОО өңдейді; ЦОО-дан алыңыз', 'ЦОО обрабатывает; заберите в ЦОО'));
  return (
    <li className="plt-item" data-service={s.id} data-tier={s.tier} data-state={st}>
      <div className="card-row">
        <b className="row-title" style={{ flex: 1, minWidth: 0 }}>{pick(s)}</b>
        {s.tier >= 2 ? <span className="badge b-sun">{tt('маңызды', 'важно')}</span> : null}
        {st === 'beta' ? <span className="badge b-line">{tt('бета', 'бета')}</span> : null}
      </div>
      <p className="tiny muted">{pick({ name: s.purpose })}</p>
      {st === 'online' || st === 'beta' ? (
        <div className="card-row">
          <p className="tiny" style={{ flex: 1, minWidth: 0 }}>{when}</p>
          {onPick ? <button className="btn secondary" type="button" data-pick={s.id} onClick={() => onPick(s)}>{tt('Өтінім беру', 'Подать')}</button> : null}
        </div>
      ) : st === 'closed' ? (
        <p className="tiny muted" role="note">{tt('Қазір өтінім қабылданбайды', 'Сейчас заявки не принимаются')}: «{s.closed}»</p>
      ) : st === 'docs' ? (
        <p className="tiny muted" role="note">{tt('Құжат көшірмелері керек: құжатпен ЦОО-ға барыңыз. Өтініміңіздің күйі осында көрінеді.', 'Нужны копии документов: обратитесь в ЦОО с документами. Статус заявки будет виден здесь.')}</p>
      ) : (
        <p className="tiny muted">{tt('SIVA арқылы онлайн өтінім әзірге жоқ: Platonus-та немесе ЦОО-да тапсырыңыз. Өтініміңіздің күйі осында көрінеді.', 'Онлайн-заявки через SIVA пока нет: подайте в Platonus или в ЦОО. Статус заявки будет виден здесь.')}</p>
      )}
    </li>
  );
}

export function ServicesCatalog({ onPick }: { onPick?: (s: PltService) => void } = {}) {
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
          <ul className="plt-list">{g.items.map(s => <Item key={s.id} s={s} tt={tt} pick={pick} onPick={onPick} />)}</ul>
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
