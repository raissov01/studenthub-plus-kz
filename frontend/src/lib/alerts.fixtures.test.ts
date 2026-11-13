/* Shared fixtures of lib/alerts.test.ts and lib/foryou.test.ts (the same items as backend/internal/alerts/alerts_test.go). */
import type { Job, Opportunity } from './types';

const bi = (kk: string, ru = kk) => ({ kk, ru });
const prov = { source_url: '', posted_at: '2026-11-10', verified_at: '', verified_by: '', contact: {}, is_demo: false };
export const jobPy: Job = {
  ...prov, id: 'j1', title: bi('Python әзірлеуші', 'Python-разработчик'), org: bi('Kaspi'), desc: bi('', 'Кешкі ауысым'), city: 'astana',
  pay: 2500, per: 'hour', hours: 4, sched: bi(''), tags: ['noexp', 'evening'], skills: ['python'], spec: ['it'], req: [], deadline: '2026-11-20',
};
export const jobFull: Job = { ...jobPy, id: 'j2', subtype: 'fulltime', title: bi('Бухгалтер'), org: bi(''), desc: bi(''), city: 'almaty', pay: 0, tags: ['remote'], skills: [], spec: ['acc'], deadline: null, posted_at: '2026-10-01' };
export const oppGrant: Opportunity = {
  ...prov, id: 'o1', type: 'grant', subtype: 'scholarship', funded: true, title: bi('Болашақ гранты', 'Грант Болашак'), org: bi(''), desc: bi(''),
  city: 'remote', req: { course: 2, skills: [] }, spec: ['all'], docs: [], steps: [], deadline: '2026-12-31',
};
export const oppIntern: Opportunity = { ...oppGrant, id: 'o2', type: 'company', subtype: undefined, funded: false, title: bi('Python тағылымдама', 'Стажировка Python'), city: 'astana', req: { course: 3, skills: ['python'] }, spec: ['it'], deadline: null };
