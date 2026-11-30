'use client';
import { useEffect, useState } from 'react';
import { useApp } from '@/components/app';
import { Row, SectionHead } from '@/components/ui';
import { AdminOnly, Loading, NotFound, useLoad } from '@/components/views/common';
import { Stat } from '@/components/views/admin';
import { api, ApiError } from '@/lib/account';
import { readCronRuns, type CronState, type CronAttemptState } from '@/lib/admin-health';
import { locale } from '@/lib/i18n';

interface Health {
  dbReachable: boolean;
  errors: { message: string; count: number; lastSeen: string }[] | null;
  cronRuns: unknown[];
  moderationQueue: number | null;
  telegram: { configured: boolean; reachable: boolean; installed: boolean; pendingUpdates: number; lastErrorAt: string | null };
  /** one «select 1» round trip from the API process; absent from older servers */
  dbLatencyMs?: number | null;
  /** the API process's answers over the last 15 minutes (backend/internal/reqstats) */
  api?: { windowMinutes: number; requests: number; errors5xx: number; errorRate: number; slow: number; avgMs: number };
}
function isHealth(v: unknown): v is Health {
  return !!v && typeof v === 'object' && typeof (v as Health).dbReachable === 'boolean'
    && Array.isArray((v as Health).cronRuns) && !!(v as Health).telegram;
}

function HealthDashboard() {
  const { tt, lang } = useApp();
  const [state, setState] = useState<{ health: Health | null; partial: boolean; failed: boolean; denied: boolean; at: number }>({ health: null, partial: false, failed: false, denied: false, at: 0 });
  const [revision, refresh] = useState(0);
  const [busy, setBusy] = useState(true);
  useEffect(() => {
    let live = true, running = false;
    const load = async () => {
      if (running) return;
      running = true;
      setBusy(true);
      let response: unknown, error: unknown;
      try {
        response = await api<Health>('/api/admin/health', { lang, cache: 'no-store', signal: AbortSignal.timeout(12_000) });
      } catch (err) {
        error = err;
      }
      if (!live) return;
      const partialHealth = error instanceof ApiError && error.status === 503 && isHealth(error.data) ? error.data : null;
      const health = isHealth(response) ? response : partialHealth;
      setState(old => ({
        health: health ?? old.health,
        partial: partialHealth !== null, failed: !health, denied: error instanceof ApiError && [401, 403].includes(error.status),
        at: health ? Date.now() : old.at,
      }));
      running = false;
      setBusy(false);
    };
    void load();
    const timer = setInterval(() => { void load(); }, 60_000);
    return () => { live = false; clearInterval(timer); };
  }, [lang, revision]);

  if (state.denied) return <NotFound />;
  const { health: h, partial, failed, at } = state;
  const unknown = tt('Дерек қолжетімсіз', 'Данные недоступны');
  const date = (v: unknown) => {
    if (typeof v !== 'string' && typeof v !== 'number') return unknown;
    const at = new Date(v);
    return Number.isFinite(at.getTime())
      ? new Intl.DateTimeFormat(locale(lang), { dateStyle: 'short', timeStyle: 'short', timeZone: 'Asia/Almaty' }).format(at)
      : unknown;
  };
  const unavailable = partial || failed;
  return <div className="launch-admin">
    <p className="small muted">{tt('Әр 60 секунд сайын жаңарады. Уақыт — Алматы бойынша.', 'Обновляется каждые 60 секунд. Время — по Алматы.')}</p>
    <button className="btn ghost" type="button" disabled={busy} onClick={() => refresh(n => n + 1)}>{busy ? tt('Жаңартылып жатыр…', 'Обновление…') : tt('Қазір жаңарту', 'Обновить сейчас')}</button>
    <p className="tiny muted" role="status">{at ? tt(`Соңғы жауап: ${date(at)}`, `Последний ответ: ${date(at)}`) : ''}</p>
    {unavailable ? <p className="note urgent" role="alert">{tt('Барлық деректі жаңарту мүмкін болмады. Соңғы деректер толық емес не ескірген болуы мүмкін. Қайта жаңартыңыз.', 'Не удалось обновить все данные. Последние данные могут быть неполными или устаревшими. Повторите обновление.')}</p> : null}
    {!h && busy ? <Loading /> : null}
    {h ? <>
      <section className="section">
        <SectionHead title={tt('Негізгі қызметтер', 'Основные службы')} />
        <div className="group">
          <Row title={tt('Дерекқорға қосылу', 'Связь с базой данных')} sub={h.dbReachable ? tt('Байланыс бар', 'Связь есть') : tt('Қосылу мүмкін болмады', 'Не удалось подключиться')} chev={false} />
          <Row title={tt('Дерекқордың жауап уақыты', 'Время ответа базы данных')} sub={typeof h.dbLatencyMs === 'number' ? `${h.dbLatencyMs.toFixed(1)} ms` : unknown} chev={false} />
          {h.api ? <Row title={tt(`API: соңғы ${h.api.windowMinutes} минут`, `API: последние ${h.api.windowMinutes} минут`)} sub={<span id="healthApi" className={h.api.errorRate >= 0.02 ? 'urgent' : ''}>
            {tt(`Сұраныс: ${h.api.requests} · 5xx қате: ${h.api.errors5xx} (${(h.api.errorRate * 100).toFixed(1)}%) · баяу (2 с-тан көп): ${h.api.slow} · орташа: ${h.api.avgMs} ms`,
              `Запросов: ${h.api.requests} · ошибок 5xx: ${h.api.errors5xx} (${(h.api.errorRate * 100).toFixed(1)}%) · медленных (больше 2 с): ${h.api.slow} · в среднем: ${h.api.avgMs} ms`)}
          </span>} chev={false} /> : null}
          <Row title={tt('Модерацияны күткен өтінімдер', 'Заявки, ожидающие модерации')} sub={h.moderationQueue === null ? unknown : String(h.moderationQueue)} chev={false} />
        </div>
      </section>
      <section className="section">
        <SectionHead title={tt('Telegram боты', 'Бот Telegram')} />
        <div className="group">
          <Row title={tt('Боттан хабар алу (webhook)', 'Приём сообщений от бота (webhook)')} sub={!h.telegram.configured ? tt('Бот бапталмаған', 'Бот не настроен') : !h.telegram.reachable ? tt('Telegram-ға қосылу мүмкін болмады', 'Не удалось связаться с Telegram') : h.telegram.installed ? tt('Қосылған', 'Подключён') : tt('Қосылмаған', 'Не подключён')} chev={false} />
          <Row title={tt('Өңдеуді күткен хабарлар', 'Сообщения, ожидающие обработки')} sub={h.telegram.reachable ? String(h.telegram.pendingUpdates) : unknown} chev={false} />
          <Row title={tt('Соңғы жеткізу қатесі', 'Последняя ошибка доставки')} sub={!h.telegram.reachable ? unknown : h.telegram.lastErrorAt ? date(h.telegram.lastErrorAt) : tt('Тіркелмеген', 'Не зарегистрирована')} chev={false} />
        </div>
      </section>
      <CronRuns runs={h.cronRuns} partial={partial} failed={failed} date={date} />
      <section className="section">
        <SectionHead title={tt('Соңғы 24 сағаттағы браузер қателері', 'Ошибки браузера за последние 24 часа')} />
        <p className="tiny muted">{tt('Бірдей хабарлар біріктірілген. Жеке деректер жіберілмейді; белгісіз қате мәліметтерін API әдейі алып тастайды.', 'Одинаковые сообщения объединены. Личные данные не отправляются; API намеренно удаляет неизвестные подробности ошибок.')}</p>
        <div className="group">{h.errors?.length ? h.errors.map(e => <Row key={e.message} title={e.message} sub={tt(`Саны: ${e.count} · Соңғы рет: ${date(e.lastSeen)}`, `Количество: ${e.count} · Последний раз: ${date(e.lastSeen)}`)} chev={false} />) : <div className="empty">{unavailable ? unknown : tt('Қате тіркелмеген', 'Ошибок не зарегистрировано')}</div>}</div>
      </section>
    </> : null}
    <SystemFacts key={revision} />
  </div>;
}

function CronRuns({ runs, partial, failed, date }: { runs: unknown[]; partial: boolean; failed: boolean; date: (at: string) => string }) {
  const { tt } = useApp();
  const unknown = tt('Дерек қолжетімсіз', 'Данные недоступны');
  const rows = readCronRuns(runs, { partial, failed });
  const titles: Record<string, string> = {
    '/api/cron': tt('Еске салулар және тазалау', 'Напоминания и очистка'),
    '/api/cron/ambassador': tt('Амбассадорлар', 'Амбассадоры'),
    '/api/cron/b2b': tt('Жұмыс берушілер', 'Работодатели'),
    '/api/cron/events': tt('Іс-шаралар', 'Мероприятия'),
    '/api/cron/exam': tt('Емтихан симуляторы', 'Симулятор экзаменов'),
    '/api/cron/fairs': tt('Жәрмеңке қорытындылары', 'Итоги ярмарок'),
    '/api/cron/feedback': tt('Кері байланыс', 'Обратная связь'),
    '/api/cron/katu-timetable': tt('ҚАТУ кестесін импорттау', 'Импорт расписания КАТУ'),
    '/api/cron/lessons': tt('Сабақ туралы еске салулар', 'Напоминания о занятиях'),
    '/api/cron/market': tt('Тегін заттар', 'Бесплатные вещи'),
    '/api/cron/mentors': tt('Менторлар', 'Менторы'),
    '/api/cron/notify': tt('Хабарламаларды жеткізу', 'Доставка уведомлений'),
    '/api/cron/platonus': tt('Platonus синхрондауы', 'Синхронизация Platonus'),
    '/api/cron/streak': tt('Серия туралы еске салулар', 'Напоминания о серии'),
    '/api/cron/tasks': tt('Тапсырмалар туралы еске салулар', 'Напоминания о заданиях'),
  };
  const states: Record<CronState, string> = {
    unknown,
    disabled: tt('Бөлім өшірулі', 'Раздел отключён'),
    misconfigured: tt('Баптау қажет', 'Требуется настройка'),
    no_success: tt('Орындалуы әлі тіркелмеген', 'Записи о завершении пока нет'),
    stale: tt('Орындалуы көптен бері тіркелмеген', 'Давно нет записи о завершении'),
    recent: tt('Орындалуы жақында тіркелген', 'Есть недавняя запись о завершении'),
    recorded: tt('Орындалуы тіркелген', 'Завершение зарегистрировано'),
  };
  const importStates: Partial<Record<CronState, string>> = {
    no_success: tt('Сәтті импорт әлі тіркелмеген', 'Успешный импорт ещё не зарегистрирован'),
    stale: tt('Сәтті импорт көптен бері тіркелмеген', 'Давно не было успешного импорта'),
    recent: tt('Сәтті импорт жақында тіркелген', 'Есть недавний успешный импорт'),
    recorded: tt('Сәтті импорт тіркелген', 'Успешный импорт зарегистрирован'),
  };
  const attempts: Record<CronAttemptState, string> = {
    unknown,
    ok: tt('Сәтті аяқталды', 'Успешно завершена'),
    partial: tt('Ішінара орындалды', 'Завершена частично'),
    failed: tt('Сәтсіз аяқталды', 'Завершилась ошибкой'),
    running: tt('Орындалып жатыр', 'Выполняется'),
  };
  return <section className="section">
    <SectionHead title={tt('Жоспарлы тапсырмалар', 'Плановые задачи')} />
    <p className="tiny muted">{tt('Орындалу жазбасы тапсырманың іске қосылуына қатысты. Кейбір пайдаланушылардың деректері не жазбалары өңделмей қалуы немесе қате шығуы мүмкін. Оқу деректерінің өзектілігін бөлек тексеріңіз.',
      'Запись о завершении относится к запуску задачи. Отдельные записи или данные пользователей могли остаться необработанными или вызвать ошибку. Проверяйте актуальность учебных данных отдельно.')}</p>
    {rows.length ? <ul className="group cron-health-list" role="list">{rows.map(run => {
      const { state, lastAttempt: attempt } = run;
      const urgent = state === 'stale' || state === 'misconfigured' || state === 'no_success';
      const isImport = run.endpoint === '/api/cron/katu-timetable';
      const status = isImport ? importStates[state] ?? states[state] : states[state];
      return <li key={run.endpoint}>
        <Row title={titles[run.endpoint] ?? run.endpoint} sub={<>
          <span className={urgent ? 'urgent' : undefined}>{status}</span>
          {run.lastSuccessAt ? <><br />{isImport
            ? tt('Соңғы сәтті импорт: ', 'Последний успешный импорт: ')
            : tt('Соңғы тіркелген орындалу: ', 'Последняя запись о завершении: ')}
            <time dateTime={run.lastSuccessAt}>{date(run.lastSuccessAt)}</time></> : null}
          {attempt ? <><br /><span className={attempt.state === 'failed' || attempt.state === 'partial' ? 'urgent' : undefined}>
            {tt('Соңғы талпыныс: ', 'Последняя попытка: ')}{attempts[attempt.state]}
            {attempt.at ? <> · <time dateTime={attempt.at}>{date(attempt.at)}</time></> : null}
          </span></> : null}
        </>} chev={false} />
      </li>;
    })}</ul> : <p className="empty">{unknown}</p>}
  </section>;
}

interface System {
  uptimeSeconds: number; revision: string; goVersion: string; goroutines: number; heapMB: number; sysMB: number; onlineNow: number; onlineWindowMinutes: number;
  pool?: { total: number; idle: number; inUse: number; max: number };
  database: { sizeBytes: number; connections: Record<string, number>; tables: { name: string; rows: number; totalBytes: number; deadShare: number; vacuumed: string | null }[] };
}
const mb = (b: number) => (b >= 1 << 30 ? `${(b / (1 << 30)).toFixed(1)} GB` : `${(b / (1 << 20)).toFixed(1)} MB`);

/** process, pool and database facts (GET /api/admin/system) */
function SystemFacts() {
  const { tt } = useApp();
  const q = useLoad<System>('/api/admin/system');
  const s = q.data;
  if (!s) return q.err ? <p className="small urgent" role="alert">{q.err}</p> : null;
  const hours = Math.floor(s.uptimeSeconds / 3600);
  const conns = Object.entries(s.database.connections).map(([k, n]) => `${k}: ${n}`).join(' · ');
  return <>
    <section className="section">
      <SectionHead title={tt('Сервер мен дерекқор', 'Сервер и база данных')} />
      <div className="stat-grid">
        <Stat value={s.onlineNow} label={tt(`Қазір онлайн (${s.onlineWindowMinutes} мин)`, `Онлайн сейчас (${s.onlineWindowMinutes} мин)`)} />
        <Stat value={hours >= 24 ? tt(`${Math.floor(hours / 24)} күн`, `${Math.floor(hours / 24)} дн.`) : tt(`${hours} сағ`, `${hours} ч`)} label={tt('Сервер жұмыс істеп тұр', 'Сервер работает')} />
        <Stat value={mb(s.database.sizeBytes)} label={tt('Дерекқор көлемі', 'Размер базы')} />
        <Stat value={s.pool ? `${s.pool.inUse}/${s.pool.max}` : '—'} label={tt('Бос емес қосылымдар', 'Занятые соединения')} />
        <Stat value={`${s.heapMB} MB`} label={tt(`Жад · ${s.goroutines} goroutine`, `Память · ${s.goroutines} goroutine`)} />
      </div>
      <p className="tiny muted">{[s.revision ? `rev ${s.revision}` : '', s.goVersion, conns].filter(Boolean).join(' · ')}</p>
      <p className="tiny muted">{tt('«Онлайн» тек осы сервер процесінің жадында саналады және қайта іске қосқанда нөлденеді.', '«Онлайн» считается только в памяти этого процесса сервера и обнуляется при перезапуске.')}</p>
    </section>
    <section className="section">
      <SectionHead title={tt('Ең үлкен кестелер', 'Самые большие таблицы')} />
      <div className="group table-wrap">
        <table>
          <thead><tr><th scope="col">{tt('Кесте', 'Таблица')}</th><th scope="col">{tt('Жолдар', 'Строк')}</th><th scope="col">{tt('Көлемі', 'Размер')}</th><th scope="col">{tt('Өлі жолдар', 'Мёртвых')}</th></tr></thead>
          <tbody>{s.database.tables.map(t => (
            <tr key={t.name}><td>{t.name}</td><td className="num">{t.rows}</td><td className="num">{mb(t.totalBytes)}</td>
              <td className={`num${t.deadShare > 0.2 ? ' urgent' : ''}`}>{Math.round(t.deadShare * 100)}%</td></tr>
          ))}</tbody>
        </table>
      </div>
    </section>
  </>;
}
export function AdminHealth() { return <AdminOnly><HealthDashboard /></AdminOnly>; }
