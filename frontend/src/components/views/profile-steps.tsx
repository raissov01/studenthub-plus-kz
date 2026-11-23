'use client';
/* «Мен» additions: the «3 қадам → +50 XP» checklist with a progress ring (lib/setup.ts), and the «Менің прогресім»
   rows (Ұпай, Өтінімдерім, Бағалар, Тапсырмалар, Тобым). */
import { useState } from 'react';
import { useApp } from '@/components/app';
import { Icon, Row, SectionHead } from '@/components/ui';
import { ConsentSheet, LinkTelegramSheet, SignInSheet } from '@/components/views/account';
import { errText, hasAccount, useFeature } from '@/components/views/common';
import { openModule } from '@/components/views/hub';
import { useGuestXpTotal } from '@/components/views/guestxp';
import { api, syncProfile, useAccount } from '@/lib/account';
import { CITIES, SPECS } from '@/lib/data/static';
import { moduleById } from '@/lib/nav';
import { awardText, pointsChanged, type PointsReply } from '@/lib/points';
import { SETUP_STEPS, SETUP_XP, ringDash, setupCount, setupDone, type SetupStep } from '@/lib/setup';
import { SEIFULLIN } from '@/lib/universities';
import { facultyValue, studyLabel } from '@/lib/data/katu';

const CLAIMED_KEY = 'studenthub.setupxp';
const readClaimed = () => { try { return window.localStorage.getItem(CLAIMED_KEY) || ''; } catch { return ''; } };

export function ProfileChecklist() {
  const app = useApp();
  const { S, tt, L, go, toast, openSheet, lang } = app;
  const acc = useAccount();
  const points = useFeature('points');
  const verifyOn = useFeature('verify');
  const signedIn = hasAccount(acc);
  const u = acc.user;
  const done = setupDone({
    signedIn,
    account: u ? { university: u.university, faculty: u.faculty, course: u.course, telegram: !!u.telegramId, verified: !!acc.studentVerified } : null,
    device: { spec: S.profile.spec, course: S.profile.course },
  });
  const n = setupCount(done);
  const [claimed, setClaimed] = useState(() => readClaimed());
  const [busy, setBusy] = useState(false);
  const mine = u ? String(u.id) : '';
  if (mine && claimed === mine) return null;

  const signIn = () => openSheet(u ? <ConsentSheet /> : <SignInSheet />);
  const sync = async () => {
    const p = S.profile;
    setBusy(true);
    try {
      await syncProfile({ name: p.name.trim(), lang: S.lang, university: SEIFULLIN, faculty: facultyValue(p) || (SPECS[p.spec] && p.spec !== 'other' ? L(SPECS[p.spec]) : ''), course: p.course, city: CITIES[p.city] ? L(CITIES[p.city]) : '' }, S.lang);
      toast(tt('Аккаунтқа жазылды', 'Сохранено в аккаунте'));
    } catch (e) { toast(errText(e, tt('Болмады', 'Не получилось'))); } finally { setBusy(false); }
  };
  const claim = async () => {
    setBusy(true);
    try {
      const r = await api<PointsReply>('/api/points/claim', { method: 'POST', body: { action: 'profile_setup', ref: 'profile' }, lang });
      try { window.localStorage.setItem(CLAIMED_KEY, mine); } catch { /* ignore */ }
      setClaimed(mine);
      toast(awardText(r.award, tt) || tt('Бұл сыйлық бұрын алынған', 'Эта награда уже получена'));
      pointsChanged();
    } catch (e) { toast(errText(e, tt('Болмады', 'Не получилось'))); } finally { setBusy(false); }
  };
  const step: Record<SetupStep, { title: string; sub: string; act?: () => void; actLabel: string }> = {
    university: {
      title: tt('Университетті көрсету', 'Указать университет'), sub: u?.university || tt('Аккаунтқа жазылады', 'Сохраняется в аккаунте'),
      act: signedIn ? sync : signIn, actLabel: signedIn ? tt('Жазу', 'Сохранить') : tt('Кіру', 'Войти'),
    },
    study: {
      title: tt('Факультет пен курс', 'Факультет и курс'),
      sub: [studyLabel(S.profile, S.lang), S.profile.course ? tt(`${S.profile.course}-курс`, `${S.profile.course} курс`) : ''].filter(Boolean).join(' · ') || tt('Профильде таңдаңыз', 'Выберите в профиле'),
      // the account learns them with the same sync as the university
      act: !S.profile.spec || !S.profile.course ? () => go('edit') : signedIn ? sync : signIn,
      actLabel: !S.profile.spec || !S.profile.course ? tt('Таңдау', 'Выбрать') : signedIn ? tt('Жазу', 'Сохранить') : tt('Кіру', 'Войти'),
    },
    trust: {
      title: verifyOn ? tt('Студент мәртебесін растау не Telegram байланыстыру', 'Подтвердить статус студента или привязать Telegram') : tt('Telegram байланыстыру', 'Привязать Telegram'),
      sub: tt('Сыйлықтар мен еске салулар үшін', 'Для наград и напоминаний'),
      act: !signedIn ? signIn : verifyOn ? () => document.getElementById('verify')?.scrollIntoView({ block: 'start' }) : () => openSheet(<LinkTelegramSheet />),
      actLabel: !signedIn ? tt('Кіру', 'Войти') : verifyOn ? tt('Растау', 'Подтвердить') : tt('Байланыстыру', 'Привязать'),
    },
  };
  const all = n === SETUP_STEPS.length;
  const R = 22;
  return (
    <section className="card setup" id="setupSteps" aria-labelledby="setupH">
      <div className="setup-head">
        <svg className="setup-ring" viewBox="0 0 56 56" width="56" height="56" role="img" aria-label={tt(`${SETUP_STEPS.length} қадамның ${n}-і орындалды`, `Выполнено ${n} из ${SETUP_STEPS.length}`)}>
          <circle cx="28" cy="28" r={R} fill="none" stroke="var(--line)" strokeWidth="5" />
          <circle cx="28" cy="28" r={R} fill="none" stroke="var(--primary)" strokeWidth="5" strokeLinecap="round" strokeDasharray={ringDash(n, SETUP_STEPS.length, R)} transform="rotate(-90 28 28)" />
          <text x="28" y="33" textAnchor="middle" fontSize="15" fontWeight="700" fill="currentColor">{n}/{SETUP_STEPS.length}</text>
        </svg>
        <div className="setup-txt">
          <h2 id="setupH">{points ? tt(`3 қадам → +${SETUP_XP} XP`, `3 шага → +${SETUP_XP} XP`) : tt('Профильді 3 қадамда толтыру', 'Профиль за 3 шага')}</h2>
          <p className="small muted">{tt('Сізге сәйкес мүмкіндіктер мен еске салулар дәлірек болады.', 'Подборка и напоминания станут точнее.')}</p>
        </div>
      </div>
      <ol className="setup-steps">
        {SETUP_STEPS.map(k => {
          const s = step[k];
          return (
            <li key={k} className={`setup-step${done[k] ? ' done' : ''}`}>
              <span className="setup-mark" aria-hidden="true"><Icon n={done[k] ? 'check' : 'plus'} s={16} /></span>
              <span className="setup-main"><span className="row-title">{s.title}</span><span className="row-sub">{done[k] ? tt('Дайын', 'Готово') : s.sub}</span></span>
              <span className="sr-only">{done[k] ? tt('орындалды', 'выполнено') : tt('орындалмады', 'не выполнено')}</span>
              {!done[k] && s.act ? <button type="button" className="btn ghost setup-act" disabled={busy} onClick={s.act} aria-label={`${s.actLabel}: ${s.title}`}>{s.actLabel}</button> : null}
            </li>
          );
        })}
      </ol>
      {all && signedIn && points ? <button type="button" className="btn" id="setupClaim" disabled={busy} onClick={claim}>{tt(`+${SETUP_XP} XP алу`, `Получить +${SETUP_XP} XP`)}</button> : null}
    </section>
  );
}

/** «Менің прогресім»: the student's own progress, one tap away */
export function ProgressRows() {
  const app = useApp();
  const { S, tt } = app;
  const points = useFeature('points'), groups = useFeature('groups');
  const guestXp = useGuestXpTotal();
  const open = S.deadlines.filter(d => !d.done).length;
  const assign = moduleById('assignments')!;
  return (
    <section className="section" aria-labelledby="progressH">
      <SectionHead title={<span id="progressH">{tt('Менің прогресім', 'Мой прогресс')}</span>} />
      <div className="group" id="progressRows">
        {points ? <Row go="points" icon="trophy" title={tt('Ұпай', 'Баллы')} sub={tt('XP, серия, сыйлықтар', 'XP, серия, награды')} end={guestXp ? <span className="badge b-line num">{guestXp} XP</span> : undefined} /> : null}
        <Row go="applications" icon="file" title={tt('Өтінімдерім', 'Мои отклики')} end={S.applications.length ? <span className="badge b-line num">{S.applications.length}</span> : undefined} />
        <Row go="grades" icon="grades" title={tt('Бағалар', 'Оценки')} />
        <Row onClick={() => openModule(app, assign)} icon="check" title={tt('Тапсырмалар', 'Задания')} end={open ? <span className="badge b-line num">{open}</span> : undefined} />
        {groups ? <Row go="group" icon="users" title={tt('Тобым', 'Моя группа')} /> : null}
      </div>
    </section>
  );
}
