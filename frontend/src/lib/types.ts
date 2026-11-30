import type { RoadmapState } from '@/features/roadmap/logic';
import type { CalPin, OwnDeadline } from '@/lib/calendar';
import type { IconName } from '@/lib/icons';
import type { ScoreEntry } from '@/lib/scores';
import type { GpaSim } from '@/lib/gpa-sim';
import type { TrackedApp } from '@/lib/applications';
import type { DocCheck } from '@/features/doccheck/logic';

export type { IconName };
export type Lang = 'kk' | 'ru' | 'en';
/** Bilingual text. `en` exists on a few dictionaries (specs, skills) used by the English résumé. */
export type LText = { kk: string; ru: string; en?: string };
/** [kk, ru] label pair, as in the legacy dictionaries. */
export type Pair = [string, string];

/* ---------- content served by GET /api/content (same shape as data/*.json) ---------- */
export interface Contact { phone?: string; email?: string; site?: string }
export interface Provenance {
  source_url: string;
  posted_at: string;
  verified_at: string;
  verified_by: string;
  contact: Contact;
  is_demo: boolean;
  /** YYYY-MM-DD or null when there is no deadline */
  deadline: string | null;
  city: string;
}
export interface Job extends Provenance {
  /** 'feed' on opportunity-feed jobs (id 'feed-<n>', docs/feeds.md) */
  source?: string;
  feed?: FeedMeta;
  apply?: LText;
  id: string;
  today?: boolean;
  title: LText;
  org: LText;
  pay: number;
  per: 'shift' | 'month' | 'hour';
  hours: number;
  sched: LText;
  tags: string[];
  skills: string[];
  spec: string[];
  desc: LText;
  req: LText[];
  /** which «Жұмыс» sub-tab: 'parttime' (default when absent), 'youthpractice', 'fulltime' (lib/sections.ts) */
  subtype?: string;
}
export type OppType = 'mobility' | 'intl' | 'company' | 'grant';
/** AI-structured item of the opportunity feed (GET /api/content, source 'feed', id 'feed-<n>'; docs/feeds.md) */
export interface FeedMeta {
  category: string;
  source_id: string;
  source_name: string;
  /** the post the item was read from: always shown, the AI text is only a summary of it */
  original_url: string;
  apply_url: string;
  event_date: string;
  online: boolean;
  eligibility: string;
  /** who may apply, localized (preferred over `eligibility` when present) */
  audience?: { kk?: string; ru?: string };
  funding: 'fully' | 'partly' | 'none' | 'unknown';
  country: string;
  /** an admin approved it; false = published automatically from a trusted source */
  reviewed: boolean;
  note: LText;
  extra_sources: { name: string; url: string }[];
  confidence: number;
}
export interface Opportunity extends Provenance {
  /** 'admin' | 'student' | 'ambassador' | 'feed' ...; absent on sheet / data/*.json records */
  source?: string;
  /** present only on opportunity-feed records */
  feed?: FeedMeta;
  id: string;
  type: OppType;
  /** optional refinement of `type`: 'workandtravel', 'exchange', 'scholarship', 'competition', 'camp', 'summit', 'research', 'practice', 'conference' (lib/sections.ts oppPlace) */
  subtype?: string;
  funded: boolean;
  title: LText;
  org: LText;
  req: { course: number; gpa?: number; en?: string; skills?: string[] };
  spec: string[];
  desc: LText;
  docs: LText[];
  steps: LText[];
}
export interface Discount extends Provenance {
  id: string;
  cat: string;
  pct: string;
  name: LText;
  what: LText;
  cond: LText;
  /** student perks: where to sign up, how to get it, how it is verified (DEAL_VERIFY), whether it is confirmed to work in Kazakhstan */
  url?: string;
  steps?: LText[];
  verify?: 'edu_email' | 'sheerid' | 'isic' | 'student_id' | 'university_license' | 'other';
  kz?: 'yes' | 'unclear';
}
/** a useful place an ambassador or student suggested and an admin approved (GET /api/content → places[]) */
export interface CommunityPlace {
  id: string; cat: string; name: LText; desc: LText; address: string; building_id: string; hours: string;
  source_url: string; posted_at: string; university: string; source: 'ambassador';
}
/** Public event feed: intentionally excludes attendee and management data. */
export interface ContentEvent {
  id: number; title_kk: string; title_ru: string | null; desc_kk: string | null; desc_ru: string | null;
  cat: string; starts_at: string; ends_at: string; university: string; place_text: string | null;
  building_id: string | null; is_demo?: boolean;
}
export interface Content {
  events?: ContentEvent[];
  places?: CommunityPlace[];
  opportunities: Opportunity[];
  jobs: Job[];
  discounts: Discount[];
  source: string;
  updated_at: string;
}

/* ---------- static reference data (lib/data) ---------- */
export interface Course {
  id: string;
  title: LText;
  platform: string;
  url: string;
  weeks: number;
  cert: 'free' | 'paid' | 'badge';
  spec: string[];
  skills: string[];
}
export interface DocItem { id: string; title: LText; why: LText; where: LText; need: LText[]; online: LText }
/** a class on a given day (from the student's own timetable): one name for both languages */
export interface ClassItem { t: string; end: string; name: string; room: string; kind: string }
/** one weekly class of the student's own timetable («Сабақ кестесі», stored on the device) */
export interface TimetableEntry {
  id: string;
  name: string;
  /** weekday, Monday = 0 … Sunday = 6 (lib/calendar weekdayMon) */
  wd: number;
  /** 'HH:MM' */
  t: string;
  end: string;
  room: string;
  /** lecture / practice / seminar …, free text, may be empty */
  kind: string;
}
export interface Building {
  id: string;
  a?: string;
  n: number;
  corp?: number;
  kind: 'study' | 'dorm' | 'other';
  name: LText;
  has: LText;
}
/** a university building in Astana outside the campus plan; lat/lon from OSM (by address), absent when the spot is not confirmed */
export interface CitySite {
  id: string;
  kind: 'study' | 'dorm' | 'other';
  name: LText;
  has: LText;
  a: LText;
  lat?: number;
  lon?: number;
}
export interface NearPlace {
  c: string;
  n: string;
  a?: string;
  d: number;
  dir: string;
  h: string;
  lat?: number;
  lon?: number;
  src: 'osm' | '2gis';
  note?: string;
}

/* ---------- device-local state (localStorage "studenthub.v1") ---------- */
export interface Profile {
  name: string;
  /** matching category: one of the old specialty keys (static.ts SPECS), derived from the programme (data/katu.ts specCategory) */
  spec: string;
  /** KATU institute key (data/katu.ts) and programme code, absent on profiles saved before the structure existed */
  institute?: string;
  programme?: string;
  course: number;
  gpa: number | null;
  credits: number;
  en: string;
  city: string;
  skills: string[];
  exp: string;
  about: string;
  phone: string;
  email: string;
  /** legacy: true only on old devices that picked the removed sample profile; load() replaces such a profile */
  demo?: boolean;
}
export interface PlanItem { d: number; k: 'learn' | 'test' | 'review' | 'mock'; t: string; done: boolean }
export interface Plan { id: string; subject: string; exam: string; lectures: number; hard: string; created: string; items: PlanItem[] }
/** `src`: where the card came from in an uploaded file («б. 3»), shown on the back; not part of the SRS key */
export interface Card { q: string; a: string; src?: string }
/** `subject`: the «Пәндер» subject id (lib/subjects.ts) a deck made from a note belongs to; older decks link by name */
export interface Deck { id: string; name: string; cards: Card[]; subject?: string }
/** an assistant answer's action card: a Platonus certificate draft the student can confirm (never submitted by itself) */
export interface ChatAction { type: 'platonus_certificate'; draft: { languages: ('kz' | 'ru' | 'en')[]; orgName: string; regionQuery: string; regionId: number; regionName: string; institute?: string }; done?: boolean; appId?: number; trackingRef?: string }
export interface ChatMsg { role: 'user' | 'assistant'; content: string; action?: ChatAction }
export interface AppState {
  v: 1;
  lang: Lang;
  onboarded: boolean;
  theme: 'light' | 'dark' | string;
  noteSeen: boolean;
  profile: Profile;
  /** Absent until the student explicitly changes the no-experience filter. */
  jobNoExperience?: boolean;
  applied: Record<string, number>;
  saved: Record<string, number>;
  oppDocs: Record<string, Record<string, boolean>>;
  fav: Record<string, number>;
  read: Record<string, number>;
  remind: Record<string, boolean>;
  done: Record<string, number>;
  certs: { title: string; org: string; date: string }[];
  plans: Plan[];
  decks: Deck[];
  chat: ChatMsg[];
  gpaPlan: { n: string; cr: number; g: string }[];
  /** «Симулятор» in the GPA calculator (lib/gpa-sim.ts): standing, past subjects, own threshold, retake; device-only, load() cleans it */
  gpaSim: GpaSim;
  photo?: string;
  /** «Даму жоспары» (features/roadmap); added later, so load() fills it in for older stored data */
  roadmap: RoadmapState;
  /** «Күнтізбе»: the student's own deadlines (lib/calendar.ts); added later, so load() fills it in for older stored data */
  deadlines: OwnDeadline[];
  /** «Күнтізбеге қосу»: opportunities, vacancies and events pinned into the calendar (lib/calendar.ts CalPin); added later */
  calendarPins: CalPin[];
  /** «Сабақ кестесі»: the student's own weekly timetable (lib/timetable.ts); added later */
  timetable: TimetableEntry[];
  /** spec 04 «Бағалар»: own RK/exam scores and absences per subject (lib/scores.ts); added later, load() fills it in */
  scores: ScoreEntry[];
  /** spec 06 «Менің өтінімдерім»: applications with stage, follow-up and note (lib/applications.ts); added later,
      load() fills it in and migrates the old `applied` marks */
  applications: TrackedApp[];
  /** «Құжаттарды дайындау»: the student's document checklists (features/doccheck/logic.ts); added later, load() fills it
      in. A signed-in student's lists are also kept on the server (features/doccheck/sync.ts) */
  docChecks: DocCheck[];
  /** «Көрілгенді жасыру» (FEATURE_ALERTS): vacancy / opportunity pages opened on this device, id -> time; added later, optional */
  seen?: Record<string, number>;
}
