'use client';
/* SAT Math tools. The graphing calculator is the real Desmos embed (the owner holds a licence): its script is loaded
   only when a student opens the calculator in a SAT Math module, with the key from NEXT_PUBLIC_DESMOS_API_KEY.
   `next dev` falls back to Desmos' documented demo key; a production build without a key shows «Калькулятор
   ашылмады». The panel stays mounted for the whole module, so the calculator keeps its state across questions.
   The reference sheet is our own drawing (no official sheet). */
import { useEffect, useRef, useState } from 'react';
import { useApp } from '@/components/app';
import { G } from './common';
import { Modal, SheetHead } from './chrome';

/** the demo key Desmos documents for trying the API (https://www.desmos.com/api) — development only */
const DEMO_KEY = 'dcb31709b452b1cf9dc26972add0fda6';
export const DESMOS_VERSION = 'v1.11';
export function desmosKey(): string {
  const k = process.env.NEXT_PUBLIC_DESMOS_API_KEY || '';
  if (k) return k;
  return process.env.NODE_ENV === 'development' ? DEMO_KEY : '';
}

interface DesmosCalc { destroy(): void; getState(): unknown; setState(s: unknown): void; resize(): void }
interface DesmosApi { GraphingCalculator(el: HTMLElement, opts?: Record<string, unknown>): DesmosCalc }
declare global { interface Window { Desmos?: DesmosApi } }

let loading: Promise<DesmosApi> | null = null;
function loadDesmos(): Promise<DesmosApi> {
  if (window.Desmos) return Promise.resolve(window.Desmos);
  const key = desmosKey();
  if (!key) return Promise.reject(new Error('no key'));
  loading ??= new Promise<DesmosApi>((resolve, reject) => {
    const s = document.createElement('script');
    s.src = `https://www.desmos.com/api/${DESMOS_VERSION}/calculator.js?apiKey=${encodeURIComponent(key)}`;
    s.async = true;
    s.onload = () => (window.Desmos ? resolve(window.Desmos) : reject(new Error('no Desmos')));
    s.onerror = () => reject(new Error('load failed'));
    document.head.appendChild(s);
  }).catch(e => { loading = null; throw e; });
  return loading;
}

export function DesmosPanel({ open, onClose, runId }: { open: boolean; onClose: () => void; runId: number }) {
  const { tt } = useApp();
  const host = useRef<HTMLDivElement>(null);
  const calc = useRef<DesmosCalc | null>(null);
  const [state, setState] = useState<'loading' | 'ready' | 'failed'>('loading');
  const [attempt, setAttempt] = useState(0);
  // mounted on first open, then kept for the whole module (hidden when closed) so the calculator keeps its state
  const [started, setStarted] = useState(open);
  if (open && !started) setStarted(true);

  useEffect(() => {
    if (!started || calc.current) return;
    let live = true;
    loadDesmos().then(D => {
      if (!live || !host.current) return;
      calc.current = D.GraphingCalculator(host.current, { keypad: true, expressions: true, settingsMenu: false, zoomButtons: true, border: false, language: 'en' });
      try {
        const saved = window.sessionStorage.getItem(`siva.sim.desmos.${runId}`);
        if (saved) calc.current.setState(JSON.parse(saved));
      } catch { /* ignore */ }
      setState('ready');
    }, () => { if (live) setState('failed'); });
    return () => { live = false; };
  }, [started, attempt, runId]);

  useEffect(() => () => {
    try { if (calc.current) window.sessionStorage.setItem(`siva.sim.desmos.${runId}`, JSON.stringify(calc.current.getState())); } catch { /* ignore */ }
    calc.current?.destroy();
    calc.current = null;
  }, [runId]);
  useEffect(() => { if (open) calc.current?.resize(); }, [open]);

  if (!started) return null;
  return (
    <aside className="xr-calc" hidden={!open} aria-label={tt('Desmos · графиктік калькулятор', 'Desmos · графический калькулятор')}>
      <div className="xr-calc-head">
        <span>{tt('Desmos · графиктік калькулятор', 'Desmos · графический калькулятор')}</span>
        <button type="button" className="xr-x" onClick={onClose} aria-label={tt('Калькуляторды жабу', 'Закрыть калькулятор')}><G n="x" /></button>
      </div>
      <div className="xr-calc-body">
        <div ref={host} style={{ position: 'absolute', inset: 0 }} />
        {state === 'loading' ? <p className="xr-calc-msg" role="status"><span className="xr-spin" aria-hidden="true" />&nbsp;{tt('Калькулятор жүктелуде', 'Калькулятор загружается')}</p> : null}
        {state === 'failed' ? (
          <div className="xr-calc-msg" role="alert">
            <div style={{ display: 'grid', gap: 10, justifyItems: 'center' }}>
              <span>{tt('Калькулятор ашылмады', 'Калькулятор не открылся')}</span>
              <button type="button" className="xr-btn" style={{ color: '#1D1930', background: '#fff' }} onClick={() => { setState('loading'); setAttempt(a => a + 1); }}>{tt('Қайта көру', 'Попробовать снова')}</button>
              <a href="https://www.desmos.com/calculator" target="_blank" rel="noopener noreferrer" style={{ color: '#4A35AE' }}>{tt('Desmos-ты жаңа қойындыда ашу', 'Открыть Desmos в новой вкладке')}</a>
            </div>
          </div>
        ) : null}
      </div>
    </aside>
  );
}

/** «Формулалар»: our own reference sheet, a drawer; Esc closes it */
export function ReferenceSheet({ onClose }: { onClose: () => void }) {
  const { tt } = useApp();
  const fig = (cap: string, svg: React.ReactNode, f: string) => (
    <figure>
      <svg viewBox="0 0 120 70" width="180" height="105" fill="none" stroke="currentColor" strokeWidth="1.5" aria-hidden="true">{svg}</svg>
      <figcaption>{cap}: <span className="tn">{f}</span></figcaption>
    </figure>
  );
  return (
    <Modal labelledBy="xr-ref-h" onClose={onClose}>
      <SheetHead id="xr-ref-h" title={tt('Формулалар', 'Формулы')} onClose={onClose} />
      <div className="xr-ref-body" style={{ padding: 0 }}>
        {fig(tt('Шеңбер', 'Окружность'), <><circle cx="60" cy="35" r="28" /><path d="M60 35h28" /><text x="70" y="31" fontSize="9" fill="currentColor" stroke="none">r</text></>, 'A = πr², C = 2πr')}
        {fig(tt('Тіктөртбұрыш', 'Прямоугольник'), <><rect x="20" y="15" width="80" height="40" /><text x="58" y="66" fontSize="9" fill="currentColor" stroke="none">l</text><text x="104" y="38" fontSize="9" fill="currentColor" stroke="none">w</text></>, 'A = lw')}
        {fig(tt('Үшбұрыш', 'Треугольник'), <><path d="M15 60h90L50 10z" /><path d="M50 10v50" strokeDasharray="3 3" /><text x="53" y="40" fontSize="9" fill="currentColor" stroke="none">h</text><text x="58" y="68" fontSize="9" fill="currentColor" stroke="none">b</text></>, 'A = ½bh')}
        {fig(tt('Тікбұрышты үшбұрыш', 'Прямоугольный треугольник'), <><path d="M20 60h80V12z" /><path d="M92 60v-8h8" /><text x="50" y="30" fontSize="9" fill="currentColor" stroke="none">c</text><text x="58" y="68" fontSize="9" fill="currentColor" stroke="none">a</text><text x="104" y="38" fontSize="9" fill="currentColor" stroke="none">b</text></>, 'c² = a² + b²')}
        {fig(tt('Арнайы үшбұрыштар', 'Особые треугольники'), <><path d="M10 60h45V20z" /><path d="M65 60h45V20z" /><text x="12" y="56" fontSize="8" fill="currentColor" stroke="none">30°</text><text x="67" y="56" fontSize="8" fill="currentColor" stroke="none">45°</text></>, 'x, x√3, 2x · s, s, s√2')}
        {fig(tt('Тікбұрышты параллелепипед', 'Прямоугольный параллелепипед'), <><path d="M20 25h60v35H20z" /><path d="M20 25l20-12h60L80 25M100 13v35L80 60" /></>, 'V = lwh')}
        {fig(tt('Цилиндр', 'Цилиндр'), <><ellipse cx="60" cy="14" rx="28" ry="7" /><path d="M32 14v40M88 14v40" /><path d="M32 54a28 7 0 0 0 56 0" /></>, 'V = πr²h')}
        {fig(tt('Шар', 'Шар'), <><circle cx="60" cy="35" r="28" /><ellipse cx="60" cy="35" rx="28" ry="8" strokeDasharray="3 3" /></>, 'V = 4/3 πr³')}
        {fig(tt('Конус', 'Конус'), <><path d="M60 8 32 56M60 8l28 48" /><ellipse cx="60" cy="56" rx="28" ry="7" /></>, 'V = 1/3 πr²h')}
        {fig(tt('Пирамида', 'Пирамида'), <><path d="M60 8 25 52h55l15-12zM60 8l35 32M60 8l20 44" /></>, 'V = 1/3 lwh')}
        <p className="xr-hint">{tt('Шеңбердегі доғаның градусы 360, радианы 2π. Үшбұрыш бұрыштарының қосындысы 180°.', 'Дуга окружности: 360° или 2π радиан. Сумма углов треугольника 180°.')}</p>
      </div>
    </Modal>
  );
}
