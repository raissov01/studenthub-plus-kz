'use client';
/* /admin/timetable: the official KATU timetable import (FEATURE_KATU_TIMETABLE; backend/internal/katutt, docs/KATU_TIMETABLE.md).
   The last runs, every archive link of the university page with its state and error, the latest run's problems (sheets
   and files that could not be read) and «import now». The import itself runs on the server; this screen only reads. */
import { useState } from 'react';
import { useApp } from '@/components/app';
import { Icon, SectionHead } from '@/components/ui';
import { AdminOnly, ErrorLine, errText, Feature, Loading, useLoad } from '@/components/views/common';
import { Stat } from '@/components/views/admin';
import { api } from '@/lib/account';
import { locale } from '@/lib/i18n';

interface Run { id: number; trigger: string; status: string; started_at: string; finished_at: string | null; stats: Record<string, number>; problem_count: number }
interface Source { url: string; kind: string; institute: string; label_date: string | null; status: string; error: string | null; fetched_at: string | null; changed_at: string | null; stats: Record<string, number> }
interface Problem { institute?: string; file?: string; sheet?: string; reason: string }
interface Report { page: string; runs: Run[]; sources: Source[]; problems: Problem[]; groups: number; stale: number; entries: number; follows: number }

export function AdminKatuTT() {
  return <Feature name="katu_timetable"><AdminOnly><Dashboard /></AdminOnly></Feature>;
}

function Dashboard() {
  const { tt, lang, toast } = useApp();
  const q = useLoad<Report>('/api/admin/katu-timetable');
  const [force, setForce] = useState(false);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState('');
  const when = (s: string | null) => (s ? new Date(s).toLocaleString(locale(lang), { day: '2-digit', month: '2-digit', hour: '2-digit', minute: '2-digit' }) : '—');
  const kind = (k: string) => (k === 'lessons' ? tt('Сабақ кестесі', 'Расписание занятий') : k === 'exams' ? tt('Емтихан кестесі (импортталмайды)', 'Расписание экзаменов (не импортируется)')
    : k === 'distance_lessons' ? tt('Қашықтан: сабақтар (импортталмайды)', 'Дистанционно: занятия (не импортируется)') : tt('Қашықтан: емтихандар (импортталмайды)', 'Дистанционно: экзамены (не импортируется)'));
  const start = async () => {
    if (busy) return;
    setBusy(true); setErr('');
    try {
      await api('/api/admin/katu-timetable/import', { method: 'POST', body: { force }, lang });
      toast(tt('Импорт басталды — бір минуттан кейін есепті жаңартыңыз', 'Импорт запущен — обновите отчёт через минуту'));
      setTimeout(q.reload, 4000);
    } catch (e) { setErr(errText(e)); } finally { setBusy(false); }
  };
  if (!q.data) return q.err ? <ErrorLine err={q.err} /> : <Loading />;
  const r = q.data;
  const last = r.runs[0];
  return (
    <>
      <h1 className="h1">{tt('ҚАТУ ресми кестесі', 'Официальное расписание КАТУ')}</h1>
      <p className="small muted">{tt('Күн сайын университет бетінен жаңартылады; файл не күні өзгермесе, қайта жүктелмейді.', 'Обновляется ежедневно со страницы университета; если файл и дата не изменились, повторно не скачивается.')} <a className="link-btn" href={r.page} target="_blank" rel="noopener noreferrer">kazatu.edu.kz</a></p>
      <div className="stat-grid">
        <Stat value={r.groups} label={tt('топ', 'групп')} />
        <Stat value={r.entries} label={tt('сабақ', 'пар')} />
        <Stat value={r.follows} label={tt('студент таңдады', 'студентов выбрали')} />
        <Stat value={r.stale} label={tt('соңғы файлда жоқ', 'нет в последнем файле')} tone={r.stale ? 'warn' : undefined} />
      </div>
      <div className="card form">
        <label className="check"><input type="checkbox" checked={force} onChange={e => setForce(e.target.checked)} /><span className="small">{tt('Өзгермеген файлдарды да қайта оқу', 'Перечитать и неизменившиеся файлы')}</span></label>
        <div className="btn-row"><button className="btn" type="button" id="katuImport" disabled={busy} onClick={() => void start()}><Icon n="sync" s={18} /> {tt('Қазір импорттау', 'Импортировать сейчас')}</button>
          <button className="btn ghost" type="button" onClick={q.reload}>{tt('Есепті жаңарту', 'Обновить отчёт')}</button></div>
        <ErrorLine err={err} />
      </div>
      <section className="section">
        <SectionHead title={tt('Соңғы іске қосулар', 'Последние запуски')} />
        {r.runs.length ? (
          <ul className="group">
            {r.runs.slice(0, 8).map(x => (
              <li key={x.id} className="row">
                <span className="row-main"><span className="row-title">#{x.id} · {x.status} · {when(x.started_at)}</span>
                  <span className="row-sub">{tt(`топ ${x.stats.groups ?? 0}, сабақ ${x.stats.entries ?? 0}, өзгерген ${x.stats.changed_groups ?? 0}, жаңа ${x.stats.new_groups ?? 0}, мәселе ${x.problem_count}, хабарлама ${x.stats.notified ?? 0}`,
                    `групп ${x.stats.groups ?? 0}, пар ${x.stats.entries ?? 0}, изменено ${x.stats.changed_groups ?? 0}, новых ${x.stats.new_groups ?? 0}, проблем ${x.problem_count}, уведомлений ${x.stats.notified ?? 0}`)} · {x.trigger}</span></span>
              </li>
            ))}
          </ul>
        ) : <p className="small muted">{tt('Әлі іске қосылмаған.', 'Ещё не запускался.')}</p>}
      </section>
      <section className="section">
        <SectionHead title={tt('Бет сілтемелері', 'Ссылки на странице')} />
        <ul className="group">
          {r.sources.map(s => (
            <li key={s.url} className="row">
              <span className="row-main"><span className="row-title">{s.institute || '—'} · {s.status}</span>
                <span className="row-sub">{[kind(s.kind), s.label_date ? tt('бетте: ', 'на странице: ') + s.label_date : '', s.fetched_at ? tt('жүктелді ', 'скачано ') + when(s.fetched_at) : '', s.error ?? ''].filter(Boolean).join(' · ')}</span></span>
            </li>
          ))}
        </ul>
      </section>
      <section className="section">
        <SectionHead title={tt(`Мәселелер (соңғы іске қосу${last ? ' #' + last.id : ''})`, `Проблемы (последний запуск${last ? ' #' + last.id : ''})`)} />
        {r.problems.length ? (
          <ul className="group" id="katuProblems">
            {r.problems.map((p, i) => (
              <li key={i} className="row"><span className="row-main"><span className="row-title">{p.reason}</span>
                <span className="row-sub">{[p.institute, p.file, p.sheet].filter(Boolean).join(' / ')}</span></span></li>
            ))}
          </ul>
        ) : <p className="small muted">{tt('Мәселе жоқ.', 'Проблем нет.')}</p>}
      </section>
    </>
  );
}
