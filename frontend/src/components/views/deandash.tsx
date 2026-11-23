'use client';
/* /admin/university — the university / dean's office dashboard (FEATURE_DEANDASH, lib/deandash.ts, docs/DEANDASH.md).
   University staff see their own university, admins pick any. Everything on this screen is an aggregate the server
   already suppressed: a group of 1–4 students reads «< 5», small faculties and courses are folded into «Басқа», no
   names, no per-student rows, no feedback text. Charts are flat single-hue bars with a table view. */
import { useEffect, useState, type ReactNode } from 'react';
import { useApp } from '@/components/app';
import { Chip, Empty, Icon, SectionHead } from '@/components/ui';
import { ErrorState, errCode, errKind, errText, Feature, hasAccount, Loading, NotFound, SignInCard } from '@/components/views/common';
import { apiDownload, useAccount } from '@/lib/account';
import { facultyLabel } from '@/lib/data/katu';
import {
  csvHref, fmtCell, fmtHours, fmtRate, getDashboard, isEmpty, rowShare, shortDay, weekBars, WEEK_CHOICES,
  type BreakRow, type Cell, type Dashboard, type Share, type Week,
} from '@/lib/deandash';

export function DeanDash() {
  return <Feature name="deandash"><Gate /></Feature>;
}

function Gate() {
  const { tt } = useApp();
  const acc = useAccount();
  if (!acc.loaded) return <Loading />;
  if (!hasAccount(acc)) return <SignInCard text={tt('Университет көрсеткіштері қызметкер аккаунтымен ашылады.', 'Показатели университета открываются через аккаунт сотрудника.')} />;
  const role = acc.user?.role;
  if (role !== 'admin' && role !== 'university_staff') return <NotFound />;
  return <Board />;
}

function Board() {
  const { tt, lang, toast } = useApp();
  const [univ, setUniv] = useState('');
  const [weeks, setWeeks] = useState(8);
  const [data, setData] = useState<Dashboard | null>(null);
  const [fail, setFail] = useState<unknown>(null);
  const [tick, setTick] = useState(0);
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    let live = true;
    getDashboard(univ, weeks, lang).then(d => { if (live) { setData(d); setFail(null); } }, e => { if (live) setFail(e); });
    return () => { live = false; };
  }, [univ, weeks, lang, tick]);
  const code = errCode(fail);
  if (code === 'forbidden' || code === 'not_staff' || code === 'not_found') return <NotFound />;
  if (fail && !data) return <ErrorState kind={errKind(fail)} err={errText(fail)} retry={() => setTick(n => n + 1)} />;
  if (!data) return <Loading />;
  const d = data;
  const download = async () => {
    setBusy(true);
    try { await apiDownload(csvHref(univ, weeks), 'siva-university-dashboard.csv', lang); }
    catch (e) { toast(errText(e, tt('Файлды жүктеу мүмкін болмады', 'Не удалось скачать файл'))); }
    finally { setBusy(false); }
  };
  return (
    <div className="dd" id="deanDash">
      <header className="dd-head">
        <h1>{tt('Университет көрсеткіштері', 'Показатели университета')}</h1>
        <p className="small muted">
          <b className="dd-univ">{d.university || tt('Университет таңдалмаған', 'Университет не выбран')}</b>
          {' · '}<span className="num">{shortDay(d.from)}–{shortDay(d.today)}</span>
        </p>
      </header>
      <div className="dd-filters">
        {d.universities?.length ? (
          <label className="dd-pick">
            <span className="tiny muted">{tt('Университет', 'Университет')}</span>
            <select className="input" id="ddUniversity" value={d.university} onChange={e => setUniv(e.target.value)}>
              {d.universities.map(u => <option key={u} value={u}>{u}</option>)}
            </select>
          </label>
        ) : null}
        <div className="chips wrap" role="group" aria-label={tt('Кезең', 'Период')} id="ddWeeks">
          {WEEK_CHOICES.map(n => <Chip key={n} pressed={weeks === n} onClick={() => setWeeks(n)}>{n} {tt('апта', 'нед.')}</Chip>)}
        </div>
        <button className="btn ghost" type="button" id="ddCsv" disabled={busy || !d.university} onClick={download}><Icon n="file" s={18} /> {tt('CSV жүктеу', 'Скачать CSV')}</button>
      </div>
      <p className="tiny muted dd-privacy" id="ddPrivacy">
        <Icon n="shield" s={14} /> {tt('Тек жиынтық сандар. 5 студенттен аз топ «< 5» болып көрсетіледі, шағын факультет пен курс «Басқа» ішіне біріктіріледі; айырмасы арқылы шағын топты табуға болатын сан да жасырылады. Аттар, жеке студенттің әрекеті және өтініш мәтіндері жоқ. Апта дүйсенбіден басталады (Алматы уақыты).', 'Только сводные числа. Группы меньше 5 студентов показаны как «< 5», маленькие факультеты и курсы объединены в «Другие»; числа, по разнице которых можно найти маленькую группу, тоже скрыты. Нет имён, действий отдельных студентов и текстов обращений. Неделя начинается с понедельника (время Алматы).')}
      </p>
      {isEmpty(d) ? (
        <Empty icon="chart">{tt('Бұл университет бойынша әзірге дерек жоқ. Студенттер тіркеліп, топтар мен сауалнамалар пайда болғанда көрсеткіштер осында шығады.', 'По этому университету пока нет данных. Показатели появятся, когда студенты зарегистрируются и появятся группы и опросы.')}</Empty>
      ) : (
        <>
          <Engagement d={d} />
          <Groups d={d} />
          <Voice d={d} />
          <Careers d={d} />
        </>
      )}
    </div>
  );
}

/* ---------- pieces ---------- */

/** a KPI tile: the number (or «< 5»), its label and an optional line under it */
function Kpi({ value, label, sub, id }: { value: string; label: string; sub?: ReactNode; id?: string }) {
  return (
    <div className="stat dd-kpi" id={id}>
      <b className="num">{value}</b>
      <span>{label}</span>
      {sub ? <small className="tiny muted">{sub}</small> : null}
    </div>
  );
}

function ShareKpi({ s, label, id }: { s: Share; label: string; id?: string }) {
  return <Kpi id={id} value={fmtRate(s)} label={label} sub={<span className="num">{fmtCell(s.num)} / {fmtCell(s.den)}</span>} />;
}

/** one weekly series as flat bars: finished weeks solid, the current week light, hidden weeks a dashed stub */
function WeekChart({ weeks, pick, title, id }: { weeks: Week[]; pick: (w: Week) => Cell; title: string; id: string }) {
  const { tt } = useApp();
  const b = weekBars(weeks, pick);
  if (!b.length) return null;
  const lastDone = b.findLastIndex(x => !x.partial);
  const step = Math.ceil(b.length / 6);
  const label = (x: (typeof b)[number]) => `${shortDay(x.start)}${x.partial ? ' (' + tt('ағымдағы', 'текущая') + ')' : ''}: ${fmtCell(x.cell)}`;
  return (
    <figure className="dd-chart" id={id}>
      <figcaption className="small"><b>{title}</b></figcaption>
      <div className="dd-bars" role="img" aria-label={`${title}. ${b.map(label).join('; ')}`}>
        {b.map((x, i) => (
          <div key={x.start} className="dd-col" title={label(x)}>
            {/* direct labels only where they help: the last finished week, and «< 5» stubs while bars are wide enough */}
            <span className="dd-val tiny num">{i === lastDone || (typeof x.cell !== 'number' && b.length <= 13) ? fmtCell(x.cell) : '\u00a0'}</span>
            <i className={typeof x.cell === 'number' ? (x.partial ? 'partial' : '') : 'hid'} style={{ height: x.h ? `${x.h}%` : undefined }} />
          </div>
        ))}
      </div>
      <div className="dd-axis tiny muted num" aria-hidden="true">{b.map((x, i) => <span key={x.start}>{i % step === 0 || i === b.length - 1 ? shortDay(x.start) : ''}</span>)}</div>
      <details className="dd-table">
        <summary className="tiny">{tt('Кесте', 'Таблица')}</summary>
        <div className="table-wrap">
          <table>
            <thead><tr><th scope="col">{tt('Апта (дүйсенбі)', 'Неделя (понедельник)')}</th><th scope="col">{title}</th></tr></thead>
            <tbody>{b.map(x => <tr key={x.start}><td className="num">{x.start}{x.partial ? ' *' : ''}</td><td className="num">{fmtCell(x.cell)}</td></tr>)}</tbody>
          </table>
        </div>
        <p className="tiny muted">* {tt('ағымдағы апта, әлі аяқталмаған', 'текущая неделя, ещё не закончилась')}</p>
      </details>
    </figure>
  );
}

/** faculty / course rows: counts plus a flat share bar of students who planned */
function BreakTable({ rows, title, label, id }: { rows: BreakRow[]; title: string; label: (k: string) => string; id: string }) {
  const { tt } = useApp();
  return (
    <div className="dd-break" id={id}>
      <h3 className="small">{title}</h3>
      {rows.length ? (
        <div className="table-wrap">
          <table>
            <thead><tr>
              <th scope="col">{title}</th><th scope="col" className="num">{tt('Студент', 'Студенты')}</th>
              <th scope="col" className="num">{tt('Белсенді', 'Активны')}</th><th scope="col">{tt('Жоспарлағандар', 'Планировали')}</th>
            </tr></thead>
            <tbody>{rows.map(r => {
              const sh = rowShare(r);
              return (
                <tr key={r.key}>
                  <th scope="row">{label(r.key)}</th>
                  <td className="num">{fmtCell(r.students)}</td>
                  <td className="num">{fmtCell(r.active)}</td>
                  <td>
                    <span className="dd-share">
                      <span className="dd-meter" aria-hidden="true"><i style={{ width: `${sh ?? 0}%` }} /></span>
                      <span className="num">{fmtCell(r.planners)}{sh != null ? ` · ${sh}%` : ''}</span>
                    </span>
                  </td>
                </tr>
              );
            })}</tbody>
          </table>
        </div>
      ) : <p className="small muted">{tt('Профильде факультет не курс көрсетілмеген.', 'В профилях не указаны факультет или курс.')}</p>}
    </div>
  );
}

/* ---------- sections ---------- */

function Engagement({ d }: { d: Dashboard }) {
  const { tt, lang } = useApp();
  const e = d.engagement;
  const other = tt('Басқа (5-тен аз топтар)', 'Другие (группы меньше 5)');
  const unknown = tt('Көрсетілмеген', 'Не указан');
  return (
    <section className="section" id="ddEngagement">
      <SectionHead title={tt('Белсенділік', 'Вовлечённость')} />
      <div className="stat-grid">
        <Kpi id="ddStudents" value={fmtCell(d.students)} label={tt('Студенттер (аккаунт)', 'Студентов (аккаунты)')} />
        <ShareKpi id="ddWps" s={e.planners} label={tt('Жоспарлағандар, кезеңде', 'Планировали за период')} />
        <ShareKpi s={e.active} label={tt('Кезеңде белсенді', 'Активны за период')} />
        <Kpi value={fmtCell(e.newStudents)} label={tt('Жаңа студенттер', 'Новые студенты')} />
        <ShareKpi id="ddD1" s={e.day1} label={tt('Келесі күні оралды (D1)', 'Вернулись на следующий день (D1)')} />
        <ShareKpi id="ddD7" s={e.day7} label={tt('7-күні оралды (D7)', 'Вернулись на 7-й день (D7)')} />
      </div>
      <p className="tiny muted">{tt('Жоспарлау: сабақ кестесін ашу, тапсырманы орындау не мерзімді сақтау (аптасына кемінде бір рет).', 'Планирование: открыть расписание, выполнить задачу или сохранить дедлайн (хотя бы раз в неделю).')}</p>
      <div className="dd-charts">
        <WeekChart id="ddChartWps" weeks={d.weekly} pick={w => w.planners} title={tt('Апта сайын жоспарлайтын студенттер', 'Планирующие студенты по неделям')} />
        <WeekChart id="ddChartActive" weeks={d.weekly} pick={w => w.active} title={tt('Аптасына белсенді студенттер', 'Активные студенты по неделям')} />
      </div>
      <BreakTable id="ddByFaculty" rows={e.byFaculty} title={tt('Факультет', 'Факультет')} label={k => (k === 'other' ? other : k === '—' ? unknown : facultyLabel(k, lang))} />
      <BreakTable id="ddByCourse" rows={e.byCourse} title={tt('Курс', 'Курс')} label={k => (k === 'other' ? other : k === '—' ? unknown : tt(`${k}-курс`, `${k} курс`))} />
    </section>
  );
}

function Groups({ d }: { d: Dashboard }) {
  const { tt } = useApp();
  const g = d.groups, q = d.docreq;
  const h = q ? fmtHours(q.medianHoursToReady) : null;
  return (
    <section className="section" id="ddGroups">
      <SectionHead title={tt('Оқу топтары', 'Учебные группы')} />
      <div className="stat-grid">
        <Kpi value={fmtCell(g.total)} label={tt('Топтар', 'Группы')} sub={<>{tt('кезеңде құрылды', 'создано за период')}: <span className="num">{fmtCell(g.created)}</span></>} />
        <ShareKpi id="ddTimetable" s={g.withTimetable} label={tt('Кестесі жарияланған топтар', 'Группы с опубликованным расписанием')} />
        <Kpi value={g.announcementsPerWeek != null ? String(g.announcementsPerWeek) : fmtCell(g.announcements)} label={tt('Старостаның хабарландырулары, аптасына', 'Объявления старост в неделю')}
          sub={<>{tt('барлығы', 'всего')}: <span className="num">{fmtCell(g.announcements)}</span></>} />
        <ShareKpi s={g.members} label={tt('Топқа қосылған студенттер', 'Студенты в группах')} />
        <ShareKpi id="ddVerified" s={g.verified} label={tt('Мәртебесі расталған студенттер', 'Студенты с подтверждённым статусом')} />
      </div>
      <WeekChart id="ddChartAnn" weeks={d.weekly} pick={w => w.announcements} title={tt('Старостаның хабарландырулары', 'Объявления старост')} />
      {q ? (
        <>
          <h3 className="small">{tt('Анықтама өтініштері', 'Заявки на справки')}</h3>
          <div className="stat-grid" id="ddDocreq">
            <Kpi value={fmtCell(q.open)} label={tt('Кезекте', 'В очереди')} />
            <Kpi value={fmtCell(q.ready)} label={tt('Дайын, алынбаған', 'Готовы, не забраны')} />
            <Kpi value={fmtCell(q.collected)} label={tt('Кезеңде берілді', 'Выдано за период')} />
            <Kpi value={fmtCell(q.rejected)} label={tt('Кезеңде қабылданбады', 'Отклонено за период')} />
            <Kpi value={h != null ? `${h} ${tt('сағ', 'ч')}` : '—'} label={tt('Дайын болғанша (медиана)', 'До готовности (медиана)')} />
          </div>
        </>
      ) : null}
    </section>
  );
}

function Voice({ d }: { d: Dashboard }) {
  const { tt } = useApp();
  const v = d.voice, f = v.feedback;
  const h = fmtHours(f.medianHoursToReply);
  return (
    <section className="section" id="ddVoice">
      <SectionHead title={tt('Студент дауысы', 'Голос студентов')} />
      <div className="stat-grid">
        <ShareKpi id="ddResponses" s={v.responses} label={tt('Сауалнамаға жауап беру деңгейі', 'Доля ответов на опросы')} />
        <Kpi value={fmtCell(f.tickets)} label={tt('Өтініштер (кезеңде)', 'Обращения (за период)')} />
        <ShareKpi id="ddSla" s={f.onTime} label={tt('Мерзімінде жауап берілді (SLA)', 'Ответ в срок (SLA)')} />
        <Kpi value={fmtCell(f.overdue)} label={tt('Қазір мерзімі өткен', 'Сейчас просрочено')} />
        <Kpi value={h != null ? `${h} ${tt('сағ', 'ч')}` : '—'} label={tt('Алғашқы жауапқа дейін (медиана)', 'До первого ответа (медиана)')} />
        <Kpi id="ddWellbeing" value={fmtCell(f.wellbeingRequests)} label={tt('Психологқа өтініштер', 'Обращения к психологу')} />
      </div>
      {v.surveys.length ? (
        <div className="table-wrap" id="ddSurveys">
          <table>
            <thead><tr><th scope="col">{tt('Сауалнама', 'Опрос')}</th><th scope="col" className="num">{tt('Жауап', 'Ответы')}</th><th scope="col" className="num">{tt('Аудитория', 'Аудитория')}</th><th scope="col" className="num">%</th></tr></thead>
            <tbody>{v.surveys.map(s => (
              <tr key={s.id}>
                <th scope="row">{s.title}{s.status === 'closed' ? <span className="tiny muted"> · {tt('жабық', 'закрыт')}</span> : null}</th>
                <td className="num">{fmtCell(s.responses.num)}</td><td className="num">{fmtCell(s.responses.den)}</td><td className="num">{fmtRate(s.responses)}</td>
              </tr>
            ))}</tbody>
          </table>
        </div>
      ) : <p className="small muted">{tt('Кезеңде сауалнама болған жоқ.', 'За период опросов не было.')}</p>}
      <p className="tiny muted">{tt('Өтініш мәтіндері мұнда көрсетілмейді. Көңіл-күй белгісі студенттің құрылғысынан шықпайды.', 'Тексты обращений здесь не показываются. Отметки настроения не покидают устройство студента.')}</p>
    </section>
  );
}

function Careers({ d }: { d: Dashboard }) {
  const { tt } = useApp();
  const c = d.careers;
  return (
    <section className="section" id="ddCareers">
      <SectionHead title={tt('Мансап', 'Карьера')} />
      <div className="stat-grid">
        <Kpi value={fmtCell(c.applications)} label={tt('Жіберілген өтінімдер', 'Отправлено откликов')} sub={<>{tt('студент', 'студентов')}: <span className="num">{fmtCell(c.applicants)}</span></>} />
        <ShareKpi id="ddResp14" s={c.responded14} label={tt('Жұмыс беруші 14 күнде жауап берді', 'Работодатель ответил за 14 дней')} />
        <Kpi value={fmtCell(c.fairVisits)} label={tt('Жәрмеңке стендтеріне келу', 'Посещения стендов ярмарки')} sub={<>{tt('студент', 'студентов')}: <span className="num">{fmtCell(c.fairVisitors)}</span></>} />
      </div>
      <WeekChart id="ddChartApps" weeks={d.weekly} pick={w => w.applications} title={tt('Өтінімдер аптасына', 'Отклики по неделям')} />
    </section>
  );
}
