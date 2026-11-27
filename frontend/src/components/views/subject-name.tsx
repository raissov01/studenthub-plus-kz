'use client';
/* A Platonus subject name in the interface language (lib/platonus-view.ts subjectTitle: requested -> ru -> kk -> raw),
   with its code on a small second line. The names map comes from GET /api/me/platonus/data (`names`), so switching
   the language needs no new request.
   Lists, cards and table rows show the SHORT name: the student's own (this device only, lib/subject-short.ts) > the
   generated one (backend live/shortnames.go) > the full name; the full name stays in the title attribute and in the
   detail sheet (`full`), where «Атауын өзгерту» sets or resets the student's own short name. */
import { createContext, useContext, useMemo, useState, useSyncExternalStore, type ReactNode } from 'react';
import { useApp } from '@/components/app';
import { subjectShort, subjectTitle, type SubjectNames } from '@/lib/platonus-view';
import { parseOverrides, pickName, SHORT_KEY, SHORT_MAX, writeOverride } from '@/lib/subject-short';

const Ctx = createContext<SubjectNames | null>(null);

export function SubjectNamesProvider({ names, children }: { names: SubjectNames | null | undefined; children: ReactNode }) {
  return <Ctx.Provider value={names ?? null}>{children}</Ctx.Provider>;
}
/** the names map of the nearest provider (a sheet opened from a screen re-provides it) */
export const useSubjectNames = () => useContext(Ctx);

/* the student's own short names: localStorage read through useSyncExternalStore (the static shell has none) */
const subs = new Set<() => void>();
const subscribe = (f: () => void) => { subs.add(f); return () => { subs.delete(f); }; };
const storage = () => { try { return typeof window === 'undefined' ? null : window.localStorage; } catch { return null; } };
const rawOverrides = () => { try { return storage()?.getItem(SHORT_KEY) ?? ''; } catch { return ''; } };
/** set (or with '' reset) the student's own short name of a subject */
export function setSubjectShort(key: string, name: string) { writeOverride(storage(), key, name); subs.forEach(f => f()); }

/** the title and code of a subject, for attributes (aria-label) */
export function useSubjectTitle() {
  const names = useContext(Ctx);
  const { S } = useApp();
  return (raw: string, code?: string) => subjectTitle(names, raw, code, S.lang);
}

/** everything a screen needs to print a subject: full title, code, generated short, the own name, and the name to show */
export function useSubjectDisplay() {
  const names = useContext(Ctx);
  const { S } = useApp();
  const raw = useSyncExternalStore(subscribe, rawOverrides, () => '');
  const own = useMemo(() => parseOverrides(raw), [raw]);
  return (name: string, code?: string) => {
    const t = subjectTitle(names, name, code, S.lang);
    const s = subjectShort(names, name, code, S.lang);
    const override = own[s.key] ?? '';
    return { title: t.title, code: t.code, short: s.short, key: s.key, override, shown: pickName({ override, short: s.short, full: t.title }) };
  };
}

export function SubjectName({ raw, code, className, full }: { raw: string; code?: string; className?: string; full?: boolean }) {
  const d = useSubjectDisplay()(raw, code);
  const text = full ? d.title : d.shown;
  const cut = text !== d.title;
  return (
    <span className={className} title={cut ? d.title : undefined} aria-label={cut ? d.title : undefined}>
      {text}
      {d.code ? <span className="tiny muted subj-code">{d.code}</span> : null}
    </span>
  );
}

/** «Атауын өзгерту»: the student's own short name of the subject, this device only; empty or «Бастапқыға қайтару» resets */
export function SubjectRename({ raw, code }: { raw: string; code?: string }) {
  const { tt } = useApp();
  const d = useSubjectDisplay()(raw, code);
  const [edit, setEdit] = useState(false);
  const [val, setVal] = useState('');
  if (!edit) {
    return (
      <p className="small subj-rename" id="subjRename">
        <span className="muted">{tt('Қысқа атауы', 'Короткое название')}: </span><b data-shown>{d.shown}</b>{' '}
        <button className="link-btn" type="button" id="subjRenameBtn" onClick={() => { setVal(d.override || d.short || ''); setEdit(true); }}>{tt('Атауын өзгерту', 'Изменить название')}</button>
      </p>
    );
  }
  const save = (e: React.FormEvent) => { e.preventDefault(); setSubjectShort(d.key, val); setEdit(false); };
  return (
    <form className="subj-rename" id="subjRenameForm" onSubmit={save}>
      <div className="field"><label htmlFor="subjRenameIn">{tt('Қысқа атауы', 'Короткое название')}</label>
        <input className="input" id="subjRenameIn" value={val} maxLength={SHORT_MAX} autoFocus onChange={e => setVal(e.target.value)} placeholder={d.title} /></div>
      <p className="tiny muted">{tt('Тек осы құрылғыда сақталады.', 'Хранится только на этом устройстве.')}</p>
      <div className="btn-row">
        {d.override ? <button className="btn ghost" type="button" id="subjRenameReset" onClick={() => { setSubjectShort(d.key, ''); setEdit(false); }}>{tt('Бастапқыға қайтару', 'Сбросить')}</button> : <button className="btn ghost" type="button" onClick={() => setEdit(false)}>{tt('Бас тарту', 'Отмена')}</button>}
        <button className="btn" type="submit">{tt('Сақтау', 'Сохранить')}</button>
      </div>
    </form>
  );
}
