'use client';
/* Bottom-sheet contents: deal QR (+ «Жұмыс істеді ме?»), course, digital student card, «Тексерілген» explanation. */
import { useEffect, useState } from 'react';
import { useApp } from '@/components/app';
import { agoDays, errCode, errText, useNeedAccount } from '@/components/views/common';
import { ConsentSheet } from '@/components/views/account';
import { api, ApiError, useAccount } from '@/lib/account';
import { Icon, Qr, Row } from '@/components/ui';
import { LiveCardQr, useLiveCard } from '@/components/views/verify';
import { reportHref } from '@/lib/config';
import { CITIES, COURSES, DEAL_CATS, DEAL_VERIFY, SKILLS } from '@/lib/data/static';
import { studentCode } from '@/lib/domain';
import { parseYmd, plural } from '@/lib/format';
import type { Discount, Provenance } from '@/lib/types';
import { studyLabel } from '@/lib/data/katu';

/** a perk of an online service (city 'remote'): no QR for the till; a deal with a signup link in a real city keeps its QR */
export const isOnlineDeal = (d: Pick<Discount, 'city'>) => d.city === 'remote';
/** where a deal is valid: «Онлайн» for a remote one, else the city's name; '' when unknown */
export const dealPlace = (d: Pick<Discount, 'city'>, L: (x: { kk: string; ru: string }) => string, tt: (kk: string, ru: string) => string) =>
  isOnlineDeal(d) ? tt('Онлайн', 'Онлайн') : CITIES[d.city] ? L(CITIES[d.city]) : '';

export function DealSheet({ id }: { id: string }) {
  const { content } = useApp();
  const d = content.discounts.find(x => x.id === id);
  if (!d) return null;
  return <DealBody d={d} />;
}

/** the discount sheet's content; also the admin editor's preview */
export function DealBody({ d }: { d: Discount }) {
  const { S, tt, L } = useApp();
  const verified = useStudentVerified();
  const code = `${d.id.toUpperCase()}-${studentCode(S.profile)}`;
  const live = useLiveCard();
  const online = isOnlineDeal(d);
  const place = online ? dealPlace(d, L, tt) : '';
  return (
    <>
      <span className="badges" style={{ alignSelf: 'flex-start' }}>
        <span className="badge b-line">{L(DEAL_CATS[d.cat])}</span>
        {place ? <span className="badge b-line">{place}</span> : null}
      </span>
      <div className="card-row" style={{ justifyContent: 'space-between', alignItems: 'baseline' }}><h2>{L(d.name)}</h2><span className="deal-pct">{d.pct}</span></div>
      <p>{L(d.what)}</p>
      {online ? null : live ? <LiveCardQr discount={d.id} /> : <>
        <Qr text={'STUDENTHUB-DEAL|' + code} />
        <p style={{ textAlign: 'center' }}><span className="code">{code}</span></p>
      </>}
      <div className="group"><Row icon="check" tone="ok" title={tt('Шарттары', 'Условия')} sub={L(d.cond)} chev={false} /></div>
      {d.steps?.length ? (
        <section className="section" aria-label={tt('Қалай алу керек', 'Как получить')}>
          <h3>{tt('Қалай алу керек', 'Как получить')}</h3>
          <ol className="deal-steps">{d.steps.map((x, i) => <li key={i}>{L(x)}</li>)}</ol>
        </section>
      ) : null}
      {d.verify ? <p className="small"><span className="muted">{tt('Растау тәсілі: ', 'Как подтверждается: ')}</span>{L(DEAL_VERIFY[d.verify] ?? DEAL_VERIFY.other)}</p> : null}
      {d.kz === 'unclear' ? <p className="tiny muted" id="dealKzNote">{tt('Қазақстанда жұмыс істейтіні ресми расталмаған — тексеріп көр.', 'Работа в Казахстане официально не подтверждена — проверь сам.')}</p> : null}
      {d.url ? <a className="btn" href={d.url} target="_blank" rel="noopener noreferrer"><Icon n="ext" s={18} /> {tt('Алу', 'Получить')}</a> : null}
      <DealCheck id={d.id} />
      {online ? null : <p className="tiny muted">{tt('Кассада QR-кодты немесе студенттік мәртебеңізді көрсетіңіз.', 'Покажите QR-код или студенческий статус на кассе.')}</p>}
      {verified || online ? null : <p className="tiny muted">{tt('Цифрлық студенттік әзірге расталмаған: серіктес студенттік билетті сұрауы мүмкін.', 'Цифровой студенческий пока не подтверждён: партнёр может попросить студенческий билет.')}</p>}
    </>
  );
}

export function CourseSheet({ id }: { id: string }) {
  const { S, tt, L, update, toast, closeSheet } = useApp();
  const c = COURSES.find(x => x.id === id);
  if (!c) return null;
  const done = !!S.done[c.id];
  const toggle = () => {
    if (done) {
      update(s => { delete s.done[c.id]; });
      toast(tt('Алынды', 'Убрано'));
    } else {
      const added = c.skills.filter(k => !S.profile.skills.includes(k));
      update(s => { s.done[c.id] = Date.now(); s.profile.skills.push(...added); });
      toast(added.length ? tt('Сертификат пен дағды профильге қосылды', 'Сертификат и навык добавлены в профиль') : tt('Сертификат қосылды', 'Сертификат добавлен'));
    }
    closeSheet();
  };
  return (
    <>
      <span className="eyebrow">{c.platform}</span>
      <h2>{L(c.title)}</h2>
      <dl className="kv">
        <dt>{tt('Ұзақтығы', 'Длительность')}</dt><dd>{tt(`${c.weeks} апта`, `${c.weeks} ${plural(c.weeks, ['неделя', 'недели', 'недель'])}`)}</dd>
        <dt>{tt('Сертификат', 'Сертификат')}</dt><dd>{c.cert === 'paid' ? tt('Ақылы (оқу тегін)', 'Платный (обучение бесплатно)') : tt('Тегін', 'Бесплатно')}</dd>
        {c.skills.length ? <><dt>{tt('Дағдылар', 'Навыки')}</dt><dd>{c.skills.map(k => L(SKILLS[k])).join(', ')}</dd></> : null}
      </dl>
      <a className="btn" href={c.url} target="_blank" rel="noopener"><Icon n="ext" s={18} /> {tt('Платформаны ашу', 'Открыть платформу')}</a>
      <button className={`btn ${done ? 'danger' : 'sun'}`} type="button" onClick={toggle}>
        {done ? tt('Аяқталғаннан алып тастау', 'Убрать из пройденных') : <><Icon n="award" s={18} /> {tt('Аяқтадым — сертификатты профильге қосу', 'Прошёл(ла) — добавить сертификат в профиль')}</>}
      </button>
      <p className="tiny muted">{tt('Курс сыртқы платформада өтеді. Мазмұны мен бағасын платформадан тексеріңіз.', 'Курс проходит на внешней платформе. Содержание и стоимость проверяйте там.')}</p>
    </>
  );
}

/** «Расталмаған» until the student status is verified (GET /api/me studentVerified, spec 05; nobody is yet): a stamp
    across the card and the QR, so a partner never takes a self-typed name for a checked student ID */
export function UnverifiedMark() {
  const { tt } = useApp();
  return <span className="unverified-mark" role="img" aria-label={tt('Студенттік мәртебе расталмаған', 'Статус студента не подтверждён')}><span aria-hidden="true">{tt('Расталмаған', 'Не подтверждён')}</span></span>;
}
export function useStudentVerified(): boolean {
  return useAccount().user?.studentVerified === true;
}

export function StudentQrSheet() {
  const { S, tt, lang } = useApp();
  const verified = useStudentVerified();
  const p = S.profile;
  const live = useLiveCard();
  if (live) {
    return (
      <>
        <span className="eyebrow">{tt('Студент картасы', 'Студенческая карта')}</span>
        <h2>{p.name}</h2>
        <p className="muted small">{[studyLabel(p, lang), p.course ? tt(`${p.course}-курс`, `${p.course} курс`) : ''].filter(Boolean).join(' · ')}</p>
        <LiveCardQr />
        <p className="tiny muted">{tt('Кассир не ұйымдастырушы QR-ды телефон камерасымен сканерлейді: атыңыз бен тегіңіздің бас әрпі, университет және «расталған» белгісі ғана көрінеді.', 'Кассир или организатор сканирует QR камерой телефона: видны только имя, первая буква фамилии, университет и отметка «подтверждён».')}</p>
      </>
    );
  }
  return (
    <>
      <span className="eyebrow">{tt('Цифрлық студенттік', 'Цифровой студенческий')}</span>
      <h2>{p.name}</h2>
      <p className="muted small">{[tt('Сейфуллин университеті', 'Университет им. С. Сейфуллина'), studyLabel(p, lang), p.course ? tt(`${p.course}-курс`, `${p.course} курс`) : ''].filter(Boolean).join(' · ')}</p>
      {verified ? (
        <>
          <Qr text={`STUDENTHUB-STUDENT|${studentCode(p)}|${p.name}|${p.spec}|${p.course}`} />
          <p style={{ textAlign: 'center' }}><span className="code">{studentCode(p)}</span></p>
        </>
      ) : (
        <div className="student-card-unverified" id="studentUnverified">
          <div className="qr-dim"><Qr text={`STUDENTHUB-UNVERIFIED|${studentCode(p)}`} /></div>
          <UnverifiedMark />
          <p style={{ textAlign: 'center' }}><span className="code">{studentCode(p)}</span></p>
        </div>
      )}
      <p className="tiny muted">{verified
        ? tt('Студенттік мәртебе расталған.', 'Статус студента подтверждён.')
        : tt('Бұл карта студенттік мәртебені растамайды: аты-жөні осы құрылғыда енгізілген. Серіктес оны студенттік билет орнына қабылдамауы керек. Растау университет жүйесі қосылғанда іске қосылады.',
          'Эта карта не подтверждает статус студента: имя введено на этом устройстве. Партнёр не должен принимать её вместо студенческого билета. Проверка заработает после подключения системы университета.')}</p>
    </>
  );
}

/** What «Тексерілген» means for this record: what was checked, by whom and when. */
export function VerifiedSheet({ item, kind, id, path }: { item: Provenance; kind: string; id: string; path: string }) {
  const { tt, fDateY, lang } = useApp();
  const c = item.contact || {};
  const hasContact = !!(c.phone || c.email || c.site);
  const url = window.location.origin + path;
  return (
    <>
      <span className="badge b-ok" style={{ alignSelf: 'flex-start' }}><Icon n="shield" s={12} /> {tt('Тексерілген', 'Проверено')}</span>
      <h2>{tt('Біз нені тексердік', 'Что мы проверили')}</h2>
      <div>
        <div className="res">
          <span className="dot ok">✓</span>
          <div className="row-main">
            <span className="row-title">{tt('Дереккөз', 'Источник')}</span>
            <span className="row-sub">{tt('Жарияланым ресми дереккөзде бар екені расталды.', 'Подтверждено, что публикация есть в официальном источнике.')}</span>
          </div>
        </div>
        <div className="res">
          <span className={`dot ${hasContact ? 'ok' : 'mid'}`}>{hasContact ? '✓' : '!'}</span>
          <div className="row-main">
            <span className="row-title">{tt('Байланыс деректері', 'Контакты')}</span>
            <span className="row-sub">{hasContact
              ? tt('Телефон, пошта немесе сайт ұйымға тиесілі екені тексерілді.', 'Проверено, что телефон, почта или сайт принадлежат организации.')
              : tt('Байланыс деректері көрсетілмеген — ресми дереккөз арқылы хабарласыңыз.', 'Контакты не указаны — связывайтесь через официальный источник.')}</span>
          </div>
        </div>
        <div className="res">
          <span className="dot ok">✓</span>
          <div className="row-main">
            <span className="row-title">{tt('Алдын ала төлем сұралмайды', 'Предоплату не требуют')}</span>
            <span className="row-sub">{tt('Өтінім беру не жұмысқа орналасу үшін ақша сұралмайды.', 'За заявку или трудоустройство деньги не просят.')}</span>
          </div>
        </div>
      </div>
      <dl className="kv">
        <dt>{tt('Кім тексерді', 'Кто проверил')}</dt><dd>{item.verified_by || '—'}</dd>
        <dt>{tt('Қашан', 'Когда')}</dt><dd>{item.verified_at ? fDateY(parseYmd(item.verified_at)) : '—'}</dd>
      </dl>
      <p className="tiny muted">{tt('Тексеру кепілдік емес. Біреу алдын ала ақша сұраса, төлемеңіз және бізге хабарлаңыз.', 'Проверка — не гарантия. Если у вас просят деньги заранее, не платите и сообщите нам.')}</p>
      <a className="btn ghost" href={reportHref(id, kind, url, lang)} target="_blank" rel="noopener"><Icon n="bell" s={18} /> {tt('Қате не алаяқтық туралы хабарлау', 'Сообщить об ошибке или мошенничестве')}</a>
    </>
  );
}

/* ---------- F7: «Жұмыс істеді ме?» (docs/api/discounts.md, backend/internal/discounts) ---------- */
interface CheckStats { worked: number; notWorked: number; lastConfirmedAt: string | null }
const VOTES_KEY = 'studenthub.dealVotes';
const VOTE_DAYS = 30;
/** GET /api/discounts/checks once per page load (the CDN caches it for 5 minutes anyway) */
let checksCache: Promise<Record<string, CheckStats>> | null = null;
const loadChecks = () => (checksCache ??= api<{ checks: Record<string, CheckStats> }>('/api/discounts/checks').then(r => r.checks || {}, (): Record<string, CheckStats> => { checksCache = null; return {}; }));
function myVotes(): Record<string, number> {
  try { return JSON.parse(window.localStorage.getItem(VOTES_KEY) || '{}') as Record<string, number>; } catch { return {}; }
}
function rememberVote(id: string, at: number) {
  try { window.localStorage.setItem(VOTES_KEY, JSON.stringify({ ...myVotes(), [id]: at })); } catch { /* ignore */ }
}
const votedRecently = (id: string) => { const t = myVotes()[id]; return !!t && Date.now() - t < VOTE_DAYS * 86400_000; };

function DealCheck({ id }: { id: string }) {
  const { tt, lang, toast, openSheet } = useApp();
  const acc = useAccount();
  const need = useNeedAccount();
  const [stats, setStats0] = useState<CheckStats | null | undefined>(undefined);
  const [ago, setAgo] = useState<number | null>(null);
  const setStats = (st: CheckStats | null) => {
    setStats0(st);
    setAgo(st?.lastConfirmedAt ? Math.max(0, Math.floor((Date.now() - new Date(st.lastConfirmedAt).getTime()) / 86400_000)) : null);
  };
  const [state, setState] = useState<'' | 'thanks' | 'already'>(() => (votedRecently(id) ? 'already' : ''));
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    let live = true;
    loadChecks().then(m => { if (live) setStats(m[id] ?? null); });
    return () => { live = false; };
  }, [id]);
  const vote = async (worked: boolean) => {
    if (busy || !need()) return;
    setBusy(true);
    try {
      const r = await api<{ check: { createdAt: string }; stats: CheckStats }>(`/api/discounts/${encodeURIComponent(id)}/check`, { method: 'POST', body: { worked }, lang });
      setStats(r.stats);
      checksCache = null;
      rememberVote(id, Date.now());
      setState('thanks');
    } catch (e) {
      const code = errCode(e);
      if (code === 'already_checked') { rememberVote(id, Date.now()); setState('already'); }
      else if (code === 'consent_required') openSheet(<ConsentSheet />);
      else toast(errText(e, tt('Болмады', 'Не получилось')));
      if (e instanceof ApiError && e.status === 404) checksCache = null;
    } finally { setBusy(false); }
  };
  const days = ago;
  const counts = stats ? tt(`${stats.worked} иә / ${stats.notWorked} жоқ`, `${stats.worked} да / ${stats.notWorked} нет`) : '';
  const line = stats === undefined ? ''
    : days != null ? `${tt('Соңғы расталған', 'Последнее подтверждение')}: ${agoDays(days, tt)} · ${counts}`
      : stats ? `${tt('Әзірге ешкім растамаған', 'Пока никто не подтвердил')} · ${counts}`
        : tt('Әзірге ешкім растамаған', 'Пока никто не подтвердил');
  return (
    <div className="card dcheck">
      <span className="row-title">{tt('Жұмыс істеді ме?', 'Сработала ли скидка?')}</span>
      {state === 'thanks' ? <p className="small"><b>{tt('Рақмет!', 'Спасибо!')}</b> {tt('Бағаңыз басқа студенттерге көмектеседі.', 'Ваша отметка поможет другим студентам.')}</p>
        : state === 'already' ? <p className="small muted">{tt('Сіз бұл айда бағалағансыз.', 'Вы уже отмечали эту скидку в этом месяце.')}</p>
          : (
            <div className="btn-row">
              <button className="btn secondary" type="button" disabled={busy} onClick={() => vote(true)}><Icon n="check" s={18} /> {tt('Иә, жұмыс істеді', 'Да, сработала')}</button>
              <button className="btn ghost" type="button" disabled={busy} onClick={() => vote(false)}><Icon n="x" s={18} /> {tt('Жоқ', 'Нет')}</button>
            </div>
          )}
      {line ? <p className="tiny muted" role="status">{line}</p> : null}
      {!acc.user && state === '' ? <p className="tiny muted">{tt('Бағалау үшін Telegram арқылы кіру керек — бір жеңілдікке айына бір рет.', 'Чтобы отметить, нужно войти через Telegram — одна отметка на скидку в месяц.')}</p> : null}
    </div>
  );
}
