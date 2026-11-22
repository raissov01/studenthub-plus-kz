'use client';
/* HTML/CSS look-alikes of SIVA's own cards (not screenshots). The data in them is an example, and the landing says so. */
import { useEffect, useRef, useState, type ReactNode } from 'react';
import { useApp } from '@/components/app';
import { loadMotion, reducedMotion } from './motion';

export type Tone = 'violet' | 'rose' | 'mint' | 'peach' | 'sky';

/** a generic card of the «what's inside» strips */
export function MockCard({ tone, tag, title, meta, foot }: { tone: Tone; tag: string; title: string; meta?: string; foot?: ReactNode }) {
  return (
    <article className={`lp-m lp-t-${tone}`}>
      <span className="lp-tag">{tag}</span>
      <h4 className="lp-m-title">{title}</h4>
      {meta ? <p className="lp-m-meta">{meta}</p> : null}
      {foot ? <div className="lp-m-foot">{foot}</div> : null}
    </article>
  );
}

const pad = (n: number) => String(n).padStart(2, '0');

/** the animated stack in the hero: next class, a deadline counting down, a grant whose badge flips, a discount */
export function HeroStack() {
  const { tt } = useApp();
  const root = useRef<HTMLDivElement>(null);
  const badge = useRef<HTMLSpanElement>(null);
  const [left, setLeft] = useState(2 * 86400 + 4 * 3600 + 12 * 60 + 33);
  const [closing, setClosing] = useState(false);
  // the hero is on screen: off screen the countdown and every tween rest
  const visible = useRef(true);

  // the countdown ticks once a second (static with reduced motion)
  useEffect(() => {
    if (reducedMotion()) return;
    const id = setInterval(() => { if (visible.current) setLeft(s => (s > 0 ? s - 1 : s)); }, 1000);
    return () => clearInterval(id);
  }, []);

  useEffect(() => {
    if (reducedMotion() || !root.current) return;
    let dead = false;
    let revert = () => {};
    const anims: { pause(): unknown; resume(): unknown }[] = [];
    const io = new IntersectionObserver(([e]) => {
      visible.current = e.isIntersecting;
      anims.forEach(a => (e.isIntersecting ? a.resume() : a.pause()));
    });
    io.observe(root.current);
    void loadMotion().then(({ gsap }) => {
      if (dead || !root.current) return;
      const ctx = gsap.context(() => {
        gsap.timeline()
          .from('.lp-hc', { y: 36, opacity: 0, duration: 0.7, stagger: 0.12, ease: 'power3.out', clearProps: 'opacity' })
          .add(() => {
            anims.push(gsap.to('.lp-hc', { y: (i: number) => (i % 2 ? -7 : 7), duration: 2.6, yoyo: true, repeat: -1, ease: 'sine.inOut', stagger: { each: 0.35, from: 'start' } }));
          });
        anims.push(gsap.to('.lp-hc-pulse', { scale: 1.06, duration: 0.9, yoyo: true, repeat: -1, ease: 'sine.inOut' }));
        // the grant badge flips every few seconds: turn edge-on, swap the label, turn back
        const flip = () => {
          if (!badge.current) return;
          gsap.to(badge.current, {
            rotationX: 90, duration: 0.18, ease: 'power1.in',
            onComplete: () => { setClosing(c => !c); gsap.to(badge.current, { rotationX: 0, duration: 0.22, ease: 'power1.out' }); },
          });
        };
        gsap.delayedCall(2.4, function again() { if (dead) return; if (visible.current) flip(); gsap.delayedCall(3.2, again); });
      }, root);
      revert = () => ctx.revert();
    });
    return () => { dead = true; io.disconnect(); revert(); };
  }, []);

  const d = Math.floor(left / 86400), h = Math.floor((left % 86400) / 3600), m = Math.floor((left % 3600) / 60), s = left % 60;
  return (
    <div className="lp-stack" ref={root} aria-hidden="true">
      <article className="lp-hc lp-m lp-t-violet">
        <div className="lp-m-row"><span className="lp-tag">{tt('Келесі пән', 'Следующая пара')}</span><span className="lp-m-time num">09:00</span></div>
        <h3 className="lp-m-title">{tt('Математикалық талдау', 'Математический анализ')}</h3>
        <p className="lp-m-meta">{tt('А-214 аудитория · дәріс', 'Ауд. А-214 · лекция')}</p>
        <div className="lp-bar"><i style={{ width: '62%' }} /></div>
        <p className="lp-m-foot">{tt('15 минуттан кейін басталады', 'Начнётся через 15 минут')}</p>
      </article>
      <article className="lp-hc lp-m lp-t-rose">
        <div className="lp-m-row"><span className="lp-tag">{tt('Мерзім', 'Дедлайн')}</span></div>
        <h3 className="lp-m-title">{tt('Курстық жұмыс: тақырыпты бекіту', 'Курсовая: утвердить тему')}</h3>
        <div className="lp-count num">
          {([[d, tt('күн', 'дн')], [h, tt('сағ', 'ч')], [m, tt('мин', 'мин')], [s, tt('сек', 'сек')]] as const).map(([v, l]) => (
            <span key={l}><b>{pad(v)}</b><small>{l}</small></span>
          ))}
        </div>
      </article>
      <article className="lp-hc lp-m lp-t-mint">
        <div className="lp-m-row">
          <span className="lp-tag">{tt('Грант', 'Грант')}</span>
          <span className={`lp-badge-flip ${closing ? 'soon' : 'open'}`} ref={badge}>{closing ? tt('Мерзімі жақын', 'Срок близко') : tt('Қабылдау ашық', 'Приём открыт')}</span>
        </div>
        <h3 className="lp-m-title">{tt('Магистратураға шетелде оқу гранты', 'Грант на магистратуру за рубежом')}</h3>
        <p className="lp-m-meta">{tt('Өтінім беруге 3 апта қалды', 'До подачи заявки 3 недели')}</p>
      </article>
      <article className="lp-hc lp-m lp-t-peach">
        <div className="lp-m-row"><span className="lp-tag">{tt('Жеңілдік', 'Скидка')}</span><span className="lp-hc-pulse lp-off num">−20%</span></div>
        <h3 className="lp-m-title">{tt('Кофейня · студенттік билетпен', 'Кофейня · по студенческому билету')}</h3>
      </article>
    </div>
  );
}
