'use client';
/* The test runner (/sim/a/<attemptId>): one client tree for the whole attempt, never a route change mid-test.
   Time authority is the server (lib/sim/clock.ts): the timer is deadline_at − (now + offset), at 00:00 the module is
   flushed and submitted (S18). Every action is an op in the IndexedDB outbox (lib/sim/outbox.ts) with a seq, synced
   every 3 s and on blur / visibility / online; offline the student keeps working (S19). One tab writes at a time:
   X-Exam-Session + 409 session_taken → the lock screen with «Осы жерде жалғастыру» (takeover). A reload resumes from
   GET /attempts/{id} merged with the ops still queued; without internet from the last saved state. */
import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { useCallback, useEffect, useMemo, useRef, useState, useSyncExternalStore } from 'react';
import { useApp } from '@/components/app';
import { useAccount } from '@/lib/account';
import { ApiError, examApi, SYNC_BATCH, SYNC_MAX_BYTES, type AnswerValue, type AttemptState, type Content, type Group, type Item, type NextStep, type OpType, type Run, type SubmitResp } from '@/lib/exam-api';
import { canHideTimer, clockOffset, crossedThreshold, elapsedMs, formatClock, isWarning, remainingMs } from '@/lib/sim/clock';
import { browserStore, halveBatch, Outbox } from '@/lib/sim/outbox';
import { applyOp, cells as cellsOf, counts as countsOf, mergeResponses, respOf, startIndex, type Responses } from '@/lib/sim/runner';
import { saveIndex, savedIndex, tabSession, watchTakeover } from '@/lib/sim/session';
import { DEFAULT_DISPLAY, fromApi, saveDisplay, savedDisplay, toApi, type Display } from '@/lib/sim/settings';
import { examName, G, MathText, SUPPORTED_SECTIONS, useSectionName } from './common';
import { ConfirmSubmit, CountsLine, Legend, LockScreen, Modal, NavGrid, OfflineBanner, ReviewScreen, SettingsSheet, SheetHead, TimeUpModal, Timer, type NetState, type TimeUpState } from './chrome';
import { ItemInput } from './items';
import { Passage, SplitPane } from './passage';
import { DesmosPanel, ReferenceSheet } from './desmos';

type Phase =
  | { k: 'loading' }
  | { k: 'error'; msg: string }
  | { k: 'signin' }
  | { k: 'locked' }
  | { k: 'next'; run: Run; first: boolean; newSection: boolean }
  | { k: 'break'; run: Run; endsAt: string }
  | { k: 'module'; run: Run; content: Content };

/** what the runner keeps for a reload without internet */
interface Snapshot { state: AttemptState; offset: number }

const SYNC_EVERY_MS = 3000;
const noSubscribe = () => () => {};
let cachedDisplay: Display | null = null;
/** read once per page load (useSyncExternalStore needs a stable snapshot) */
const deviceDisplay = () => (cachedDisplay ??= savedDisplay());

export function SimRunner({ attemptId }: { attemptId: number }) {
  const acc = useAccount();
  const { tt } = useApp();
  // the device default (localStorage) after hydration; the server render uses the standard look
  const device = useSyncExternalStore(noSubscribe, deviceDisplay, () => DEFAULT_DISPLAY);
  const [chosen, setDisplay] = useState<Display | null>(null);
  const display = chosen ?? device;
  if (!acc.loaded) return <div className="xr" data-exam-contrast={display.contrast} data-exam-text={display.text}><p className="xr-center" role="status">{tt('Жүктелуде…', 'Загрузка…')}</p></div>;
  if (!acc.user || acc.needsConsent)
    return (
      <div className="xr" data-exam-contrast={display.contrast} data-exam-text={display.text}>
        <main className="xr-center"><div className="xr-card">
          <h1>{tt('Аккаунтқа кіру керек', 'Нужно войти в аккаунт')}</h1>
          <Link className="xr-btn primary" href="/sim">{tt('Симуляторларға оралу', 'К симуляторам')}</Link>
        </div></main>
      </div>
    );
  return <Runner attemptId={attemptId} display={display} setDisplay={setDisplay} />;
}

function Runner({ attemptId, display, setDisplay }: { attemptId: number; display: Display; setDisplay: (d: Display | null) => void }) {
  const { tt, lang } = useApp();
  const acc = useAccount();
  const router = useRouter();
  const sec = useSectionName();

  const session = useMemo(() => tabSession(attemptId), [attemptId]);
  const store = useMemo(() => browserStore(), []);
  const outbox = useMemo(() => new Outbox(store, attemptId), [store, attemptId]);
  const offset = useRef(0);
  const attempt = useRef<AttemptState['attempt'] | null>(null);
  const lastState = useRef<AttemptState | null>(null);
  const langRef = useRef(lang);
  useEffect(() => { langRef.current = lang; }, [lang]);

  const [phase, setPhase] = useState<Phase>({ k: 'loading' });
  const phaseRef = useRef(phase);
  useEffect(() => { phaseRef.current = phase; }, [phase]);
  const [responses, setResponses] = useState<Responses>({});
  const [index, setIndex] = useState(0);
  const [view, setView] = useState<'q' | 'review'>('q');
  const [now, setNow] = useState(() => Date.now());
  const [net, setNet] = useState<NetState>('online');
  const [queued, setQueued] = useState(0);
  const [timeUp, setTimeUp] = useState<TimeUpState | null>(null);
  const timeUpRef = useRef(false);
  const [confirm, setConfirm] = useState(false);
  const [tool, setTool] = useState<'' | 'settings' | 'ref' | 'nav'>('');
  const [calcOpen, setCalcOpen] = useState(false);
  const [elim, setElim] = useState(false);
  const [timerHidden, setTimerHidden] = useState(false);
  const [announce, setAnnounce] = useState('');
  const [busy, setBusy] = useState(false);
  const [lockErr, setLockErr] = useState('');
  const [submitBlocked, setSubmitBlocked] = useState(false);
  const lastRemaining = useRef<number | null>(null);
  const qStart = useRef(Date.now());

  const isApi = (e: unknown, code: string) => e instanceof ApiError && e.code === code;
  const lock = useCallback(() => { setPhase({ k: 'locked' }); }, []);
  const toResult = useCallback(() => router.replace(`/sim/a/${attemptId}/result`), [router, attemptId]);

  /* ---------- loading the attempt ---------- */
  const nextPending = useCallback((s: AttemptState) => {
    const runs = s.runs;
    const next = runs.find(r => r.status === 'pending' || r.status === 'active');
    if (!next) return null;
    const ends = s.attempt.break_ends_at;
    if (ends && Date.parse(ends) > Date.now() + offset.current) return { k: 'break', run: next, endsAt: ends } as Phase;
    const prev = [...runs].reverse().find(r => r.position < next.position && r.status !== 'pending');
    return { k: 'next', run: next, first: !prev, newSection: !prev || prev.section_id !== next.section_id } as Phase;
  }, []);

  const enterModule = useCallback(async (run: Run, content: Content, s: AttemptState | null) => {
    const queuedOps = await outbox.pending(10_000);
    const r = mergeResponses(s?.responses ?? [], run.id, queuedOps, s?.last_seq ?? 0);
    setResponses(r);
    setIndex(startIndex(content.items, r, savedIndex(run.id)));
    setView('q');
    setTimeUp(null);
    timeUpRef.current = false;
    lastRemaining.current = null;
    setCalcOpen(false);
    setElim(false);
    qStart.current = Date.now();
    setQueued(queuedOps.length);
    setPhase({ k: 'module', run, content });
  }, [outbox]);

  const finishAttempt = useCallback(async () => {
    try { await examApi.finish(attemptId, session, langRef.current); } catch (e) { if (isApi(e, 'session_taken')) { lock(); return; } }
    toResult();
  }, [attemptId, session, lock, toResult]);

  const apply = useCallback(async (s: AttemptState) => {
    lastState.current = s;
    attempt.current = s.attempt;
    if (s.settings && (s.settings.contrast || s.settings.text_size)) setDisplay(fromApi(s.settings, savedDisplay()));
    if (s.attempt.status !== 'in_progress') { toResult(); return; }
    await outbox.init(s.last_seq);
    if (!s.session_ok) { lock(); return; }
    if (s.current) {
      void store.putContent(s.current.run.id, s.current.content).catch(() => {});
      await enterModule(s.current.run, s.current.content, s);
      return;
    }
    const p = nextPending(s);
    if (!p) { await finishAttempt(); return; }
    setPhase(p);
  }, [outbox, store, enterModule, nextPending, finishAttempt, lock, toResult, setDisplay]);

  const load = useCallback(async () => {
    try {
      const t0 = Date.now();
      const s = await examApi.state(attemptId, session, langRef.current);
      offset.current = clockOffset(s.server_now, t0, Date.now());
      void store.putSnapshot<Snapshot>(attemptId, { state: s, offset: offset.current }).catch(() => {});
      await apply(s);
    } catch (e) {
      // no internet or the server is down: the last state this tab saw, plus the queued ops
      if (e instanceof ApiError && ['offline', 'network', 'timeout', 'server'].includes(e.kind)) {
        const snap = await store.getSnapshot<Snapshot>(attemptId).catch(() => null);
        if (snap?.state.current && snap.state.session_ok) {
          offset.current = snap.offset;
          setNet('offline');
          await apply(snap.state);
          return;
        }
      }
      if (e instanceof ApiError && e.status === 401) { setPhase({ k: 'signin' }); return; }
      setPhase({ k: 'error', msg: (e as Error).message });
    }
  }, [attemptId, session, store, apply]);

  useEffect(() => { void load(); }, [load]);

  /* ---------- the other tab ---------- */
  const channel = useRef<{ announce: () => void; close: () => void } | null>(null);
  useEffect(() => {
    const c = watchTakeover(attemptId, session, lock);
    channel.current = c;
    return () => c.close();
  }, [attemptId, session, lock]);
  const takeover = async () => {
    setBusy(true);
    setLockErr('');
    try {
      await examApi.takeover(attemptId, session, langRef.current);
      channel.current?.announce();
      setPhase({ k: 'loading' });
      await load();
    } catch (e) {
      if (isApi(e, 'attempt_closed')) toResult();
      else setLockErr((e as Error).message);
    } finally { setBusy(false); }
  };

  /* ---------- sync ---------- */
  const flushing = useRef<Promise<boolean> | null>(null);
  // a server with a smaller batch limit answers 413 too_many_ops: send the old size of 100 from then on
  const batchSize = useRef(SYNC_BATCH);
  const flush = useCallback((): Promise<boolean> => {
    if (flushing.current) return flushing.current;
    const p = (async () => {
      let sent = false;
      // after a 413 body_too_large this request's ops are halved until one goes through
      let limit = batchSize.current;
      try {
        for (;;) {
          const b = await outbox.batch(limit, SYNC_MAX_BYTES);
          const { ops } = b;
          const more = b.more;
          if (!ops.length) {
            setQueued(0);
            if (sent) setNet(n => (n === 'syncing' || n === 'offline' ? 'synced' : n));
            return true;
          }
          if (typeof navigator !== 'undefined' && navigator.onLine === false) { setNet('offline'); setQueued(await outbox.count()); return false; }
          setNet(n => (n === 'offline' ? 'syncing' : n));
          const t0 = Date.now();
          let r;
          try {
            r = await examApi.sync(attemptId, session, ops, more, langRef.current);
          } catch (e) {
            if (isApi(e, 'too_many_ops') && batchSize.current > 100) { batchSize.current = limit = 100; continue; }
            if (isApi(e, 'body_too_large') && ops.length > 1) { limit = halveBatch(ops.length); continue; }
            throw e;
          }
          offset.current = clockOffset(r.server_now, t0, Date.now());
          limit = batchSize.current;
          await outbox.ack(r.applied_seq);
          sent = true;
          setQueued(await outbox.count());
          const ph = phaseRef.current;
          if (ph.k === 'module') {
            const mine = r.runs.find(x => x.id === ph.run.id);
            // the server closed this module (expired by its clock): the time-up flow picks up the next step
            if (mine && mine.status !== 'active' && !timeUpRef.current) runTimeUp.current();
          }
        }
      } catch (e) {
        if (isApi(e, 'session_taken')) { lock(); return false; }
        if (isApi(e, 'attempt_closed')) { toResult(); return false; }
        setNet('offline');
        setQueued(await outbox.count().catch(() => 0));
        return false;
      } finally { flushing.current = null; }
    })();
    flushing.current = p;
    return p;
  }, [attemptId, session, outbox, lock, toResult]);

  // «synced» shows for 3 s, then the banner goes away
  useEffect(() => {
    if (net !== 'synced') return;
    const t = setTimeout(() => setNet('online'), 3000);
    return () => clearTimeout(t);
  }, [net]);

  useEffect(() => {
    if (phase.k !== 'module') return;
    const tick = setInterval(() => { if (queuedRef.current > 0) void flush(); }, SYNC_EVERY_MS);
    const online = () => { setNet(n => (n === 'offline' ? 'syncing' : n)); void flush(); };
    const offline = () => setNet('offline');
    const vis = () => {
      void push('event', { kind: document.visibilityState === 'hidden' ? 'focus_lost' : 'focus_back' });
      if (document.visibilityState === 'hidden') void flush();
    };
    const blur = () => void flush();
    window.addEventListener('online', online);
    window.addEventListener('offline', offline);
    window.addEventListener('blur', blur);
    document.addEventListener('visibilitychange', vis);
    return () => {
      clearInterval(tick);
      window.removeEventListener('online', online);
      window.removeEventListener('offline', offline);
      window.removeEventListener('blur', blur);
      document.removeEventListener('visibilitychange', vis);
    };
    // push is stable for a module (it reads the run from phaseRef)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [phase.k, flush]);
  const queuedRef = useRef(0);
  useEffect(() => { queuedRef.current = queued; }, [queued]);

  // unsent answers: the browser asks before closing; Back does nothing mid-module
  useEffect(() => {
    if (phase.k !== 'module') return;
    const before = (e: BeforeUnloadEvent) => { if (queuedRef.current > 0) { e.preventDefault(); e.returnValue = ''; } };
    history.pushState({ sim: true }, '', location.href);
    const pop = () => history.pushState({ sim: true }, '', location.href);
    window.addEventListener('beforeunload', before);
    window.addEventListener('popstate', pop);
    return () => { window.removeEventListener('beforeunload', before); window.removeEventListener('popstate', pop); };
  }, [phase.k]);

  /* ---------- actions ---------- */
  const debounce = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const push = useCallback(async (type: OpType, payload: Record<string, unknown>) => {
    const ph = phaseRef.current;
    if (ph.k !== 'module') return;
    if (type !== 'event' && type !== 'time') setResponses(r => applyOp(r, { type, payload }));
    try {
      await outbox.push(ph.run.id, type, payload, elapsedMs(ph.run.started_at, Date.now(), offset.current));
      setQueued(await outbox.count());
    } catch { /* storage full or blocked: the answer stays on screen, the next push retries */ }
    clearTimeout(debounce.current);
    debounce.current = setTimeout(() => void flush(), 800);
  }, [outbox, flush]);

  const mod = phase.k === 'module' ? phase : null;
  const items = useMemo(() => mod?.content.items ?? [], [mod]);
  const groups = useMemo(() => new Map((mod?.content.groups ?? []).map(g => [g.id, g])), [mod]);
  const item: Item | undefined = items[index];
  const group: Group | undefined = item ? groups.get(item.group_id) : undefined;
  const exam = attempt.current?.exam ?? 'sat';
  const sat = exam === 'sat';
  const math = mod?.run.section_kind === 'math';
  const counts = useMemo(() => countsOf(items, responses), [items, responses]);
  const cells = useMemo(() => cellsOf(items, responses, view === 'review' ? -1 : index), [items, responses, index, view]);

  const go = (i: number) => {
    if (!mod || i < 0 || i >= items.length) return;
    // time spent on the question just left (review «time spent»)
    const spent = Date.now() - qStart.current;
    if (item && spent >= 1000) void push('time', { item_id: item.id, ms: Math.min(spent, 4 * 3600_000) });
    qStart.current = Date.now();
    setIndex(i);
    setView('q');
    saveIndex(mod.run.id, i);
  };

  const answer = (it: Item) => (v: AnswerValue) => void push('answer', { item_id: it.id, value: v });
  const eliminate = (it: Item) => (ids: string[]) => void push('eliminate', { item_id: it.id, ids });
  const toggleMark = (it: Item) => void push('mark', { item_id: it.id, on: !respOf(responses, it.id).marked });

  const changeDisplay = (d: Display) => {
    setDisplay(d);
    saveDisplay(d);
    examApi.settings(attemptId, session, toApi(d), langRef.current).catch(() => {});
  };

  /* ---------- clock ---------- */
  const remaining = mod ? remainingMs(mod.run.deadline_at, now, offset.current) : null;
  useEffect(() => {
    if (phase.k !== 'module' && phase.k !== 'break') return;
    const t = setInterval(() => setNow(Date.now()), 250);
    return () => clearInterval(t);
  }, [phase.k]);
  useEffect(() => {
    const m = crossedThreshold(lastRemaining.current, remaining, exam);
    if (m) setAnnounce(tt(`${m} минут қалды`, `Осталось ${m} минут`));
    lastRemaining.current = remaining;
    if (remaining === 0 && mod && !timeUpRef.current) runTimeUp.current();
  }, [remaining, exam, tt, mod]);

  /* ---------- submit ---------- */
  const nextLabel = useCallback((n: NextStep) => {
    if (n.kind === 'finished') return tt('Нәтижені көру', 'Посмотреть результат');
    if (n.kind === 'break') return tt('Үзіліске өту', 'Перейти к перерыву');
    const r = lastState.current?.runs.find(x => x.id === n.run_id);
    return r ? tt(`«${sec(r.section_kind)}» бөлімін бастау`, `Начать раздел «${sec(r.section_kind)}»`) : tt('Келесі модульді бастау', 'Начать следующий модуль');
  }, [tt, sec]);

  const startRun = useCallback(async (runId: number) => {
    setBusy(true);
    try {
      const t0 = Date.now();
      const r = await examApi.start(runId, session, langRef.current);
      offset.current = clockOffset(r.server_now, t0, Date.now());
      void store.putContent(r.run.id, r.content).catch(() => {});
      const s = lastState.current;
      if (s) {
        const next: AttemptState = { ...s, current: { run: r.run, content: r.content }, runs: s.runs.map(x => (x.id === r.run.id ? r.run : x)), session_ok: true, last_seq: outbox.lastSeq };
        lastState.current = next;
        void store.putSnapshot<Snapshot>(attemptId, { state: next, offset: offset.current }).catch(() => {});
      }
      await enterModule(r.run, r.content, lastState.current);
    } catch (e) {
      if (isApi(e, 'session_taken')) lock();
      else if (isApi(e, 'break_running') || isApi(e, 'run_locked') || isApi(e, 'run_not_active')) await load();
      else setPhase({ k: 'error', msg: (e as Error).message });
    } finally { setBusy(false); }
  }, [attemptId, session, store, outbox, enterModule, lock, load]);

  /** after a submit: the next module starts at once; a new section shows its intro card first, unless the student
      pressed the time-up modal's «… бөлімін бастау» (direct) */
  const proceed = useCallback(async (n: NextStep, direct = false) => {
    setTimeUp(null);
    if (n.kind === 'finished') { toResult(); return; }
    if (n.kind === 'module' || (direct && n.kind === 'section_intro')) { await startRun(n.run_id); return; }
    setPhase({ k: 'loading' });
    await load();
  }, [startRun, load, toResult]);

  /** flush, then submit; offline it waits for the network (the server keeps queued answers until writable_until) */
  const submit = useCallback(async (auto: boolean): Promise<SubmitResp | null> => {
    const ph = phaseRef.current;
    if (ph.k !== 'module') return null;
    const total = countsOf(ph.content.items, responsesRef.current).answered;
    for (let tries = 0; ; tries++) {
      if (auto) setTimeUp({ kind: 'saving', done: Math.max(0, total - queuedRef.current), total });
      const ok = await flush();
      if (phaseRef.current.k !== 'module') return null; // locked or left
      if (!ok) {
        if (!auto) { setSubmitBlocked(true); return null; }
        setTimeUp({ kind: 'offline', queued: await outbox.count() });
        await new Promise<void>(res => {
          const done = () => { window.removeEventListener('online', done); clearTimeout(t); res(); };
          const t = setTimeout(done, SYNC_EVERY_MS);
          window.addEventListener('online', done);
        });
        continue;
      }
      try {
        const r = await examApi.submit(ph.run.id, session, outbox.lastSeq, langRef.current);
        setSubmitBlocked(false);
        return r;
      } catch (e) {
        if (isApi(e, 'sync_pending') && tries < 5) continue;
        if (isApi(e, 'session_taken')) { lock(); return null; }
        if (isApi(e, 'attempt_closed')) { toResult(); return null; }
        if (e instanceof ApiError && ['offline', 'network', 'timeout'].includes(e.kind)) {
          if (!auto) { setSubmitBlocked(true); return null; }
          continue;
        }
        if (auto) setTimeUp({ kind: 'failed', message: (e as Error).message });
        else setPhase({ k: 'error', msg: (e as Error).message });
        return null;
      }
    }
  }, [flush, outbox, session, lock, toResult]);
  const responsesRef = useRef(responses);
  useEffect(() => { responsesRef.current = responses; }, [responses]);

  const autoNext = useRef<NextStep | null>(null);
  const runTimeUp = useRef<() => void>(() => {});
  runTimeUp.current = () => {
    if (timeUpRef.current) return;
    timeUpRef.current = true;
    setConfirm(false);
    setTool('');
    void (async () => {
      const r = await submit(true);
      if (!r) return;
      const answered = countsOf(items, responsesRef.current).answered;
      autoNext.current = r.next;
      setTimeUp({ kind: 'saved', total: answered, nextLabel: nextLabel(r.next), seconds: 10 });
    })();
  };
  // «… 10 секундтан кейін өзі басталады»
  useEffect(() => {
    if (timeUp?.kind !== 'saved') return;
    if (timeUp.seconds <= 0) { if (autoNext.current) void proceed(autoNext.current, true); return; }
    const t = setTimeout(() => setTimeUp(s => (s?.kind === 'saved' ? { ...s, seconds: s.seconds - 1 } : s)), 1000);
    return () => clearTimeout(t);
  }, [timeUp, proceed]);

  const manualSubmit = async () => {
    setConfirm(false);
    if (typeof navigator !== 'undefined' && navigator.onLine === false) { setSubmitBlocked(true); return; }
    setBusy(true);
    timeUpRef.current = true; // the clock no longer submits this module on its own
    const r = await submit(false);
    setBusy(false);
    if (!r) { timeUpRef.current = false; return; }
    await proceed(r.next);
  };

  // a module of a later slice (Listening / Writing / Speaking): start and hand it in empty
  const skipUnsupported = async (run: Run) => {
    setBusy(true);
    try {
      await examApi.start(run.id, session, langRef.current);
      const r = await examApi.submit(run.id, session, outbox.lastSeq, langRef.current);
      await proceed(r.next);
    } catch (e) {
      if (isApi(e, 'session_taken')) lock(); else setPhase({ k: 'error', msg: (e as Error).message });
    } finally { setBusy(false); }
  };

  /* ---------- render ---------- */
  const root = (body: React.ReactNode) => (
    <div className="xr" data-exam-contrast={display.contrast} data-exam-text={display.text} lang={lang}>
      {body}
      <div className="sr" aria-live="polite" role="status">{announce}</div>
    </div>
  );

  if (phase.k === 'loading') return root(<p className="xr-center" role="status">{tt('Жүктелуде…', 'Загрузка…')}</p>);
  if (phase.k === 'signin') return root(<main className="xr-center"><div className="xr-card"><h1>{tt('Сессия аяқталды', 'Сессия закончилась')}</h1><Link className="xr-btn primary" href="/settings">{tt('Қайта кіру', 'Войти снова')}</Link></div></main>);
  if (phase.k === 'error')
    return root(
      <main className="xr-center"><div className="xr-card">
        <h1>{tt('Тестті ашу мүмкін болмады', 'Не удалось открыть тест')}</h1>
        <p className="muted" role="alert">{phase.msg}</p>
        <button type="button" className="xr-btn primary" onClick={() => { setPhase({ k: 'loading' }); void load(); }}>{tt('Қайталау', 'Повторить')}</button>
        <Link className="xr-btn ghost" href="/sim">{tt('Симуляторларға оралу', 'К симуляторам')}</Link>
      </div></main>,
    );
  if (phase.k === 'locked') return root(<LockScreen onTakeover={takeover} busy={busy} error={lockErr} />);
  if (phase.k === 'break') return root(<BreakScreen endsAt={phase.endsAt} offset={offset.current} now={now} onDone={() => setPhase(p => (p.k === 'break' ? { k: 'next', run: p.run, first: false, newSection: true } : p))} />);
  if (phase.k === 'next') {
    const r = phase.run;
    const soon = !SUPPORTED_SECTIONS.includes(r.section_kind);
    return root(
      <main className="xr-center"><div className="xr-card">
        <span className="xr-tag accent">{examName(exam)}</span>
        <h1>{phase.first ? attempt.current?.form_title : phase.newSection ? tt(`Келесі бөлім: ${sec(r.section_kind)}`, `Следующий раздел: ${sec(r.section_kind)}`) : tt('Келесі модуль', 'Следующий модуль')}</h1>
        <div className="xr-box">
          <b>{sec(r.section_kind)}{r.stage > 1 ? ` · ${tt(`${r.stage}-модуль`, `модуль ${r.stage}`)}` : ''}</b>
          {soon ? (
            <p className="muted">{tt('Бұл бөлім жақында қосылады. Қазір оны өткізіп жіберуге болады — ол бос деп саналады.', 'Этот раздел появится скоро. Сейчас его можно пропустить — он будет засчитан пустым.')}</p>
          ) : (
            <p className="muted tn">{tt(`${r.questions} сұрақ · ${Math.round((r.duration_sec ?? 0) / 60)} минут. Таймер «Бастау» басқанда іске қосылады және тоқтамайды.`, `${r.questions} вопросов · ${Math.round((r.duration_sec ?? 0) / 60)} минут. Таймер запускается кнопкой «Начать» и не останавливается.`)}</p>
          )}
        </div>
        {soon ? (
          <button type="button" className="xr-btn primary" disabled={busy} onClick={() => skipUnsupported(r)}>{tt('Өткізіп жіберу', 'Пропустить')}</button>
        ) : (
          <button type="button" className="xr-btn primary" disabled={busy} onClick={() => startRun(r.id)}>{tt('Бастау', 'Начать')}<G n="right" /></button>
        )}
        <button type="button" className="xr-btn ghost" onClick={() => setTool('settings')}><G n="aa" />{tt('Көрініс', 'Вид')}</button>
        {tool === 'settings' ? <SettingsSheet value={display} onChange={changeDisplay} onClose={() => setTool('')} /> : null}
      </div></main>,
    );
  }

  /* module */
  const run = phase.run;
  const title = `${sec(run.section_kind)}${run.stage > 1 ? ` · ${tt(`${run.stage}-модуль`, `модуль ${run.stage}`)}` : ''}`;
  const qOf = tt(`Сұрақ ${index + 1} / ${items.length}`, `Вопрос ${index + 1} из ${items.length}`);
  const split = group?.layout === 'split' && group.stimulus_id !== null;
  const stimulus = split ? phase.content.stimuli.find(s => s.id === group!.stimulus_id) : undefined;
  const marked = item ? respOf(responses, item.id).marked : false;
  const disabled = !!timeUp;
  const warn = isWarning(remaining, exam);
  const last = index === items.length - 1;

  // in the footer on a desktop, next to the question number on a phone (design S11 / S12 390); CSS shows one of the two
  const markBtn = (where: 'foot' | 'bar') => item ? (
    <button type="button" className={'xr-mark ' + where} aria-pressed={marked} onClick={() => toggleMark(item)}
      aria-label={marked ? tt('Белгіленді', 'Отмечен') : tt('Қарауға белгілеу', 'Отметить для проверки')}>
      <G n="flag" s={18} /><span className="t" aria-hidden="true">{marked ? tt('Белгіленді', 'Отмечен') : tt('Қарауға белгілеу', 'Отметить для проверки')}</span>
    </button>
  ) : null;

  const one = (it: Item, cur: boolean) => {
    const g = groups.get(it.group_id);
    const rp = respOf(responses, it.id);
    return (
      <div key={it.id} className={split ? 'xr-qitem' + (cur ? ' cur' : '') : ''} id={`xr-item-${it.id}`}>
        {split ? null : (
          <div className="xr-qbar">
            <span className="xr-num tn" aria-hidden="true">{it.number}</span>
            {rp.marked ? <span className="xr-tag flag"><G n="flag" s={12} />{tt('Белгіленді', 'Отмечен')}</span> : null}
            {cur ? markBtn('bar') : null}
            <span className="grow" />
            {sat && (it.type === 'mcq') ? (
              <button type="button" className="xr-abc" aria-pressed={elim} onClick={() => setElim(v => !v)}>
                <G n="strike" s={18} /><span aria-hidden="true">ABC</span><span className="sr">{tt('Жауап жою құралы', 'Инструмент исключения ответов')}</span>
              </button>
            ) : null}
          </div>
        )}
        <h2 className="sr">{tt(`${it.number}-сұрақ`, `Вопрос ${it.number}`)}</h2>
        {!split && g?.instructions ? <p className="xr-instr">{g.instructions}</p> : null}
        {it.stem ? <p className="xr-stem">{split ? <b className="tn">{it.number}&nbsp;&nbsp;</b> : null}<MathText text={it.stem} /></p> : null}
        <ItemInput item={it} group={g} resp={rp} disabled={disabled} eliminator={sat && elim} onAnswer={answer(it)} onEliminate={eliminate(it)} />
      </div>
    );
  };

  const questionView = item ? (
    split && stimulus ? (
      <SplitPane
        qCount={`${index + 1}/${items.length}`}
        passage={<Passage s={stimulus} />}
        questions={
          <>
            {group?.instructions ? <p className="xr-instr">{group.instructions}</p> : null}
            {items.filter(x => x.group_id === item.group_id).map(x => one(x, x.id === item.id))}
          </>
        }
      />
    ) : (
      <div className="xr-main"><div className={'xr-q' + (math ? ' math' : '')}>{one(item, true)}</div></div>
    )
  ) : <div className="xr-main"><p>{tt('Бұл модульде сұрақ жоқ.', 'В этом модуле нет вопросов.')}</p></div>;

  return root(
    <>
      <header className="xr-head">
        <div className="xr-title"><b>{title}</b><span className="tn">{view === 'review' ? tt('Шолу', 'Обзор') : qOf}</span></div>
        <Timer ms={remaining} exam={exam} hidden={timerHidden} canHide={canHideTimer(exam)} onToggle={() => setTimerHidden(h => !h)} />
        <div className="xr-tools">
          {math ? (
            <>
              <button type="button" className="xr-tool" aria-pressed={calcOpen} aria-label={tt('Калькулятор', 'Калькулятор')} onClick={() => setCalcOpen(o => !o)}><G n="calc" /><span className="lbl" aria-hidden="true">{tt('Калькулятор', 'Калькулятор')}</span></button>
              <button type="button" className="xr-tool" aria-pressed={tool === 'ref'} aria-label={tt('Формулалар', 'Формулы')} onClick={() => setTool('ref')}><G n="formula" /><span className="lbl" aria-hidden="true">{tt('Формулалар', 'Формулы')}</span></button>
            </>
          ) : null}
          <button type="button" className="xr-tool" aria-pressed={tool === 'settings'} aria-label={tt('Көрініс', 'Вид')} onClick={() => setTool('settings')}><G n="aa" /><span className="lbl" aria-hidden="true">{tt('Көрініс', 'Вид')}</span></button>
        </div>
      </header>
      <OfflineBanner state={net} queued={queued} />
      <div className={'xr-body' + (math && calcOpen ? ' calc-open' : '')}>
        {math ? <DesmosPanel open={calcOpen} onClose={() => setCalcOpen(false)} runId={run.id} /> : null}
        {view === 'review' ? (
          <div className="xr-main">
            <ReviewScreen title={title} cells={cells} counts={counts} warn={warn} onPick={go} onBack={() => setView('q')}
              submitBlocked={submitBlocked} onSubmit={() => (counts.unanswered > 0 ? setConfirm(true) : void manualSubmit())} />
          </div>
        ) : questionView}
        {view === 'q' ? (
          <aside className="xr-side xr-nav" aria-labelledby="xr-nav-h">
            <h2 id="xr-nav-h">{tt('Сұрақтар', 'Вопросы')}</h2>
            <CountsLine c={counts} />
            <NavGrid cells={cells} onPick={go} label={tt('Сұрақтар навигаторы', 'Навигатор вопросов')} />
            <Legend />
            <button type="button" className="xr-btn block" style={{ marginTop: 16 }} onClick={() => setView('review')}>{tt('Шолу бетіне өту', 'Перейти к обзору')}</button>
          </aside>
        ) : null}
      </div>
      <footer className="xr-foot">
        <span className="who">{acc.user?.name}</span>
        {view === 'q' && !split ? markBtn('foot') : null}
        {view === 'q' && split && item ? (
          <label className="xr-mark split" style={{ cursor: 'pointer' }}>
            <input type="checkbox" checked={marked} onChange={() => toggleMark(item)} /><G n="flag" s={16} /><span className="t">{tt('Қарауға', 'На проверку')}</span>
          </label>
        ) : null}
        <span className="grow" />
        {view === 'q' ? (
          <button type="button" className="xr-btn inverse xr-navpill tn" aria-haspopup="dialog" aria-label={qOf} onClick={() => setTool('nav')}><span aria-hidden="true">{index + 1} / {items.length}</span><G n="up" s={18} /></button>
        ) : null}
        <button type="button" className="xr-btn" aria-label={tt('Артқа', 'Назад')} disabled={view === 'q' && index === 0}
          onClick={() => (view === 'review' ? setView('q') : go(index - 1))}><G n="left" /><span className="lbl-d" aria-hidden="true">{tt('Артқа', 'Назад')}</span></button>
        {view === 'q' ? (
          <button type="button" className="xr-btn primary" onClick={() => (last ? setView('review') : go(index + 1))}>
            {last ? tt('Шолу', 'Обзор') : tt('Келесі', 'Далее')}<G n="right" />
          </button>
        ) : (
          <button type="button" className="xr-btn primary" disabled={busy} onClick={() => (counts.unanswered > 0 ? setConfirm(true) : void manualSubmit())}>{tt('Модульді жіберу', 'Отправить модуль')}</button>
        )}
      </footer>

      {tool === 'nav' ? (
        <Modal labelledBy="xr-navs-h" onClose={() => setTool('')}>
          <SheetHead id="xr-navs-h" title={tt('Сұрақтар', 'Вопросы')} onClose={() => setTool('')} />
          <CountsLine c={counts} />
          <NavGrid cells={cells} onPick={i => { go(i); setTool(''); }} label={tt('Сұрақтар навигаторы', 'Навигатор вопросов')} />
          <Legend />
          <button type="button" className="xr-btn block" style={{ marginTop: 16 }} onClick={() => { setView('review'); setTool(''); }}>{tt('Шолу бетіне өту', 'Перейти к обзору')}</button>
        </Modal>
      ) : null}
      {tool === 'settings' ? <SettingsSheet value={display} onChange={changeDisplay} onClose={() => setTool('')} /> : null}
      {tool === 'ref' ? <ReferenceSheet onClose={() => setTool('')} /> : null}
      {confirm ? <ConfirmSubmit unanswered={counts.unanswered} onNo={() => setConfirm(false)} onYes={() => void manualSubmit()} /> : null}
      {timeUp ? <TimeUpModal s={timeUp} onNext={() => { if (autoNext.current) void proceed(autoNext.current, true); }} onRetry={() => { timeUpRef.current = false; runTimeUp.current(); }} /> : null}
    </>,
  );
}

function BreakScreen({ endsAt, offset, now, onDone }: { endsAt: string; offset: number; now: number; onDone: () => void }) {
  const { tt } = useApp();
  const left = remainingMs(endsAt, now, offset) ?? 0;
  useEffect(() => { if (left <= 0) onDone(); }, [left, onDone]);
  return (
    <main className="xr-center">
      <div className="xr-card">
        <div className="xr-ico accent"><G n="coffee" s={28} /></div>
        <h1>{tt('Үзіліс', 'Перерыв')}</h1>
        <p className="xr-big" role="timer" aria-label={tt('Үзілістің қалған уақыты', 'Осталось перерыва')}>{formatClock(left)}</p>
        <p className="muted">{tt('Үзіліс уақыты серверде жүреді — бетті жапсаң да. Біткенде келесі бөлімді бастай аласың.', 'Время перерыва идёт на сервере — даже если закрыть страницу. Когда он закончится, можно начать следующий раздел.')}</p>
        <button type="button" className="xr-btn primary" disabled aria-disabled="true">{tt('Тестке оралу', 'Вернуться к тесту')}</button>
      </div>
    </main>
  );
}
