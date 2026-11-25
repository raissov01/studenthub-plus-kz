'use client';
/* A Platonus subject name in the interface language (lib/platonus-view.ts subjectTitle: requested -> ru -> kk -> raw),
   with its code on a small second line. The names map comes from GET /api/me/platonus/data (`names`), so switching
   the language needs no new request. */
import { createContext, useContext, type ReactNode } from 'react';
import { useApp } from '@/components/app';
import { subjectTitle, type SubjectNames } from '@/lib/platonus-view';

const Ctx = createContext<SubjectNames | null>(null);

export function SubjectNamesProvider({ names, children }: { names: SubjectNames | null | undefined; children: ReactNode }) {
  return <Ctx.Provider value={names ?? null}>{children}</Ctx.Provider>;
}

/** the title and code of a subject, for attributes (aria-label) */
export function useSubjectTitle() {
  const names = useContext(Ctx);
  const { S } = useApp();
  return (raw: string, code?: string) => subjectTitle(names, raw, code, S.lang);
}

export function SubjectName({ raw, code, className }: { raw: string; code?: string; className?: string }) {
  const title = useSubjectTitle()(raw, code);
  return (
    <span className={className}>
      {title.title}
      {title.code ? <span className="tiny muted subj-code">{title.code}</span> : null}
    </span>
  );
}
