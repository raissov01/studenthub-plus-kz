'use client';
import { useCallback, useEffect, useRef, useState } from 'react';
import { useApp } from '@/components/app';
import { GAME_POWERS, type GamePower, type GameState } from '@/lib/quiz-game';

export function useGameAudio(deadline = 0, active = false) {
  const [effects, setEffects] = useState(true), [music, setMusic] = useState(false);
  const preferences = useRef({ effects: true, music: false });
  const pool = useRef<Record<string, HTMLAudioElement>>({});
  const element = useCallback((name: string) => {
    const audio = pool.current[name] ??= new Audio(`/quiz-sounds/${name}.mp3`);
    audio.volume = name === 'lobby-loop' ? .14 : .45;
    audio.loop = name === 'lobby-loop' || name === 'ticktock';
    return audio;
  }, []);
  const play = useCallback((name: string) => {
    if (!preferences.current.effects) return;
    const a = element(name); a.currentTime = 0; void a.play().catch(() => {});
  }, [element]);
  const stop = useCallback((name: string) => { const a = pool.current[name]; if (a) { a.pause(); a.currentTime = 0; } }, []);
  const start = useCallback(() => {
    if (preferences.current.music) void element('lobby-loop').play().catch(() => {});
  }, [element]);
  const toggleEffects = () => {
    const enabled = !preferences.current.effects; preferences.current.effects = enabled; setEffects(enabled);
    try { localStorage.setItem('studenthub.quiz.sound', String(enabled)); } catch { /* unavailable */ }
    if (!enabled) ['correct', 'wrong', 'streak', 'ticktock'].forEach(stop);
  };
  const toggleMusic = () => {
    const enabled = !preferences.current.music; preferences.current.music = enabled; setMusic(enabled);
    try { localStorage.setItem('studenthub.quiz.music', String(enabled)); } catch { /* unavailable */ }
    if (enabled) start(); else stop('lobby-loop');
  };
  useEffect(() => {
    try {
      const e = localStorage.getItem('studenthub.quiz.sound') !== 'false', m = localStorage.getItem('studenthub.quiz.music') === 'true';
      preferences.current = { effects: e, music: m };
      queueMicrotask(() => { setEffects(e); setMusic(m); });
    } catch { /* defaults */ }
    const sounds = pool.current;
    return () => { Object.values(sounds).forEach(a => { a.pause(); a.src = ''; }); };
  }, []);
  useEffect(() => {
    if (!active || !deadline) { stop('ticktock'); return; }
    const timer = window.setInterval(() => {
      const remaining = deadline - Date.now();
      if (remaining > 0 && remaining <= 5000 && preferences.current.effects) {
        const a = element('ticktock'); if (a.paused) void a.play().catch(() => {});
      } else stop('ticktock');
    }, 500);
    return () => { clearInterval(timer); stop('ticktock'); };
  }, [deadline, active, element, stop]);
  return { effects, music, play, stop, start, toggleEffects, toggleMusic };
}
export function GameAudioControls({ audio, compact = false }: { audio: ReturnType<typeof useGameAudio>; compact?: boolean }) {
  const { tt } = useApp();
  return <div className={`quiz-actions${compact ? ' quiz-actions--compact' : ''}`} role="group" aria-label={tt('Дыбыс баптаулары', 'Настройки звука')}>
    <button className={`btn ghost${compact ? ' quiz-audio-control' : ''}`} type="button" aria-label={compact ? tt('Дыбыс әсерлері', 'Звуковые эффекты') : undefined} aria-pressed={audio.effects} onClick={audio.toggleEffects}>
      {compact ? <>{tt('Дыбыс', 'Звук')}<span className="visually-hidden">: {audio.effects ? tt('қосулы', 'включены') : tt('өшірулі', 'выключены')}</span></> : <>{tt('Дыбыс', 'Звук')}: {audio.effects ? tt('қосулы', 'вкл') : tt('өшірулі', 'выкл')}</>}
    </button>
    <button className={`btn ghost${compact ? ' quiz-audio-control' : ''}`} type="button" aria-label={compact ? tt('Фондық музыка', 'Фоновая музыка') : undefined} aria-pressed={audio.music} onClick={audio.toggleMusic}>
      {compact ? <>{tt('Музыка', 'Музыка')}<span className="visually-hidden">: {audio.music ? tt('қосулы', 'включена') : tt('өшірулі', 'выключена')}</span></> : <>{tt('Музыка', 'Музыка')}: {audio.music ? tt('қосулы', 'вкл') : tt('өшірулі', 'выкл')}</>}
    </button>
  </div>;
}
export function GamePowers({ state, busy, mcq, live = false, compact = false, activate }: { state: GameState; busy: boolean; mcq: boolean; live?: boolean; compact?: boolean; activate: (power: GamePower) => void }) {
  const { tt } = useApp();
  const labels: Record<GamePower, [string, string, string, string]> = {
    fifty_fifty: ['50/50', '50/50', 'Екі нұсқа қалады', 'Останется два варианта'],
    plus_time: [live ? 'Бәріне +10 с' : '+10 секунд', live ? 'Всем +10 с' : '+10 секунд', 'Қосымша уақыт', 'Дополнительное время'],
    double_score: ['Екі есе ұпай', 'Двойные баллы', 'Келесі дұрыс жауап ×2', 'Следующий верный ответ ×2'],
    skip: ['Өткізу', 'Пропустить', 'Ұпай берілмейді', 'Без начисления баллов'],
    streak_shield: ['Серияны сақтау', 'Защита серии', 'Бір қатеден қорғайды', 'Сохранит серию при одной ошибке'],
  };
  const compactLabels: Record<GamePower, [string, string]> = {
    fifty_fifty: ['50/50', '50/50'], plus_time: ['+10 с', '+10 с'], double_score: ['×2 ұпай', '×2 балла'],
    skip: ['Өткізу', 'Пропуск'], streak_shield: ['Қорғау', 'Защита'],
  };
  return <section className={`quiz-stack${compact ? ' quiz-stack--compact' : ''}`} aria-label={tt('Күшейткіштер', 'Усиления')}>
    <h2>{tt('Күшейткіштер', 'Усиления')}</h2>
    {!compact && <p className="note">{tt('Әрқайсысын бір ойында бір рет қолдана аласыз.', 'Каждое усиление можно использовать один раз за игру.')}</p>}
    <div className={`quiz-power-grid${compact ? ' quiz-power-grid--compact' : ''}`}>{GAME_POWERS.map(key => {
      const used = state.used.includes(key), l = labels[key];
      const unavailable = busy || used || (key === 'fifty_fifty' && !mcq);
      const description = tt(l[2], l[3]);
      const status = used
        ? tt('Осы ойында қолданылды', 'Уже использовано в этой игре')
        : busy ? tt('Әрекет орындалуда', 'Выполняется действие')
          : key === 'fifty_fifty' && !mcq ? tt('Тек жауап нұсқалары бар сұрақта қолжетімді', 'Доступно только для вопроса с вариантами ответа') : '';
      return <button className={`quiz-power${compact ? ' quiz-power--compact' : ''}`} type="button" key={key} disabled={unavailable} data-used={used || undefined}
        aria-label={compact ? tt(l[0], l[1]) : undefined}
        aria-describedby={compact ? `quiz-power-description-${key}` : undefined}
        onClick={() => activate(key)}>
        <strong>{compact ? tt(compactLabels[key][0], compactLabels[key][1]) : tt(l[0], l[1])}</strong>
        {compact
          ? <span className="visually-hidden" id={`quiz-power-description-${key}`}>{description}{status && ` · ${status}`}</span>
          : <span>{used ? tt('Қолданылды', 'Использовано') : description}</span>}
      </button>;
    })}</div>
    {(state.double || state.shield) && <p role="status">{[state.double && tt('Келесі дұрыс жауап ×2', 'Следующий верный ответ ×2'), state.shield && tt('Серия қорғалған', 'Серия защищена')].filter(Boolean).join(' · ')}</p>}
  </section>;
}
