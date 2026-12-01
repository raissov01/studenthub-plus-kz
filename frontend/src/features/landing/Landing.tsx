'use client';
/* The public landing /welcome. Server-prerendered in Kazakh, then follows the device language (kk / ru / en).
   Without JavaScript, or with prefers-reduced-motion, it is a plain static page: the scroll film shows four still
   frames, the strips are lists, the numbers are final. GSAP / ScrollTrigger are loaded lazily (./motion.ts) and
   only here. Flat design: solid tokens and 1px borders, no gradients, blur or shadows. */
import { useEffect, useLayoutEffect, useRef, useState, useSyncExternalStore } from 'react';
import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { useApp } from '@/components/app';
import { Logo } from '@/components/Logo';
import { getAccount, loadMe } from '@/lib/account';
import { update } from '@/lib/store';
import type { Lang } from '@/lib/types';
import { AUTO_KEY, dismissLanding } from './gate';
import { HeroStack, MockCard } from './mock';
import { loadMotion, reducedMotion } from './motion';
import type { LandingStats } from './stats';
import './landing.css';

const noSubscribe = () => () => {};
const wideScreen = () => { try { return window.matchMedia('(min-width: 900px)').matches; } catch { return false; } };
const LANG_BTN: [Lang, string, string][] = [['kk', 'Қаз', 'Қазақша'], ['ru', 'Рус', 'Русский'], ['en', 'Eng', 'English']];

/** the cycling word of the headline: each letter is its own span, so GSAP can move them one by one */
function Cycler({ words }: { words: string[] }) {
  const [i, setI] = useState(0);
  const box = useRef<HTMLSpanElement>(null);
  const word = words[i % words.length];
  const first = useRef(true);

  // a new word: its letters rise in one after another
  useLayoutEffect(() => {
    if (first.current) { first.current = false; return; }
    if (reducedMotion() || !box.current) return;
    let dead = false;
    void loadMotion().then(({ gsap }) => {
      if (dead || !box.current) return;
      gsap.fromTo(box.current.querySelectorAll('.lp-ch'), { yPercent: 110, opacity: 0 }, { yPercent: 0, opacity: 1, duration: 0.5, stagger: 0.03, ease: 'power3.out', overwrite: true });
    });
    return () => { dead = true; };
  }, [i]);

  // every ~2.6 s the current letters fall away, then the next word is set
  useEffect(() => {
    if (reducedMotion()) return;
    let dead = false;
    let timer = 0;
    const tick = () => {
      void loadMotion().then(({ gsap }) => {
        if (dead || !box.current) return;
        gsap.to(box.current.querySelectorAll('.lp-ch'), {
          yPercent: -110, opacity: 0, duration: 0.35, stagger: 0.02, ease: 'power2.in',
          onComplete: () => { if (!dead) { setI(n => n + 1); timer = window.setTimeout(tick, 2300); } },
        });
      });
    };
    timer = window.setTimeout(tick, 2600);
    return () => { dead = true; window.clearTimeout(timer); };
  }, []);

  return (
    <span className="lp-cyc" ref={box} aria-hidden="true" key={words[0]}>
      {Array.from(word).map((ch, k) => <span className="lp-ch" key={`${i}-${k}`}>{ch === ' ' ? ' ' : ch}</span>)}
    </span>
  );
}

export function Landing({ stats }: { stats: LandingStats }) {
  const { tt, S } = useApp();
  const router = useRouter();
  const root = useRef<HTMLDivElement>(null);
  const [cap, setCap] = useState(0);
  const [filmOff, setFilmOff] = useState(false);
  const [heroOk, setHeroOk] = useState(true);
  // JavaScript and motion are on: the pinned film replaces the four still frames (which are the default markup)
  // ...and only on a wide screen: on a phone a 16:9 film pinned for a whole screen height is a thin strip in a big empty
  // stage, so phones keep the four stills with their captions
  const live = useSyncExternalStore(noSubscribe, () => !reducedMotion() && wideScreen(), () => false);
  const auto = useRef<boolean | null>(null);

  const start = () => { dismissLanding(); router.push('/'); };

  // a visitor the first-visit gate sent here, who turns out to be signed in (cookie session, empty storage), goes on to
  // the app; someone who opened /welcome on purpose (the «SIVA туралы» link) stays
  useEffect(() => {
    if (auto.current === null) {
      try { auto.current = window.sessionStorage.getItem(AUTO_KEY) === '1'; window.sessionStorage.removeItem(AUTO_KEY); } catch { auto.current = false; }
    }
    if (!auto.current) return;
    let dead = false;
    void loadMe().then(() => { if (!dead && getAccount().user) { dismissLanding(); router.replace('/'); } }, () => {});
    return () => { dead = true; };
  }, [router]);

  // scroll film, pinned strips, count-up and reveals; none of it runs with reduced motion
  useEffect(() => {
    const el = root.current;
    if (!el || !live) return;
    let dead = false;
    let cleanup = () => {};
    void loadMotion().then(({ gsap, ScrollTrigger }) => {
      if (dead) return;
      const mm = gsap.matchMedia();
      const disposers: (() => void)[] = [];
      const counts = Array.from(el.querySelectorAll<HTMLElement>('[data-count]'));
      const ctx = gsap.context(() => {
        // --- scroll film: progress drives video.currentTime, the captions follow the progress
        const stage = el.querySelector<HTMLElement>('.lp-film-stage');
        const video = el.querySelector<HTMLVideoElement>('.lp-film video');
        if (stage && video && wideScreen()) {
          let dur = 0;
          const proxy = { p: 0 };
          let tween: gsap.core.Tween | null = null;
          // no usable video: show the stills. Only while the stage is still below the top of the screen, so the page
          // does not jump; if the visitor is already past it, wait until they scroll back above it.
          let gave = false;
          const onScroll = () => { if (stage.getBoundingClientRect().top > 0) swap(); };
          const swap = () => {
            if (gave) return;
            gave = true;
            window.removeEventListener('scroll', onScroll);
            tween?.scrollTrigger?.kill(true); tween?.kill(); tween = null;
            setFilmOff(true);
            requestAnimationFrame(() => ScrollTrigger.refresh());
          };
          const giveUp = () => { if (stage.getBoundingClientRect().top > 0) swap(); else window.addEventListener('scroll', onScroll, { passive: true }); };
          const onMeta = () => { dur = video.duration || 0; if (!dur || !Number.isFinite(dur)) giveUp(); };
          video.addEventListener('loadedmetadata', onMeta);
          video.addEventListener('error', giveUp);
          const source = video.querySelector('source');
          source?.addEventListener('error', giveUp);
          video.load(); // iOS Safari does not fetch metadata for a muted inline video until asked
          const wait = window.setTimeout(() => { if (!dur) giveUp(); }, 6000);
          if (video.readyState >= 1) onMeta();
          let last = -1;
          tween = gsap.to(proxy, {
            p: 1, ease: 'none',
            scrollTrigger: { trigger: stage, start: 'top top', end: '+=300%', pin: true, scrub: 0.4 },
            onUpdate: () => {
              const n = Math.min(3, Math.round(proxy.p * 3)); // the film's four beats sit at progress 0, 1/3, 2/3, 1
              if (n !== last) { last = n; setCap(n); }
              if (dur) {
                const t = Math.min(proxy.p * dur, Math.max(0, dur - 0.04));
                if (Math.abs(video.currentTime - t) > 0.02) video.currentTime = t;
              }
            },
          });
          disposers.push(() => { window.clearTimeout(wait); video.removeEventListener('loadedmetadata', onMeta); video.removeEventListener('error', giveUp); source?.removeEventListener('error', giveUp); window.removeEventListener('scroll', onScroll); });
        }

        // --- «what's inside»: on a wide screen each strip is pinned and scrolls sideways
        mm.add('(min-width: 900px)', () => {
          const jobs = Array.from(el.querySelectorAll<HTMLElement>('.lp-job'));
          jobs.forEach(job => {
            const strip = job.querySelector<HTMLElement>('.lp-strip');
            const track = job.querySelector<HTMLElement>('.lp-track');
            const pin = job.querySelector<HTMLElement>('.lp-job-pin');
            if (!strip || !track || !pin) return;
            job.classList.add('is-h');
            const dist = () => Math.max(0, track.scrollWidth - strip.clientWidth);
            if (dist() < 40) return;
            gsap.to(track, { x: () => -dist(), ease: 'none', scrollTrigger: { trigger: pin, start: 'top top', end: () => `+=${dist()}`, pin: true, scrub: 0.4, invalidateOnRefresh: true } });
          });
          return () => jobs.forEach(j => j.classList.remove('is-h'));
        });

        // --- numbers count up once when they scroll into view
        counts.forEach(c => {
          const target = Number(c.dataset.count);
          c.textContent = '0';
          ScrollTrigger.create({
            trigger: c, start: 'top 92%', once: true,
            onEnter: () => {
              const o = { v: 0 };
              gsap.to(o, { v: target, duration: 1.4, ease: 'power2.out', onUpdate: () => { c.textContent = String(Math.round(o.v)); } });
            },
          });
        });

        // --- blocks fade up as they arrive
        const items = Array.from(el.querySelectorAll<HTMLElement>('.lp-reveal'));
        gsap.set(items, { opacity: 0, y: 24 });
        ScrollTrigger.batch(items, {
          start: 'top 92%', once: true,
          onEnter: batch => gsap.to(batch, { opacity: 1, y: 0, duration: 0.6, stagger: 0.08, ease: 'power2.out', overwrite: true, clearProps: 'transform' }),
        });
      }, el);
      const refresh = () => ScrollTrigger.refresh();
      window.addEventListener('load', refresh);
      void document.fonts?.ready.then(refresh);
      cleanup = () => {
        window.removeEventListener('load', refresh);
        disposers.forEach(d => d());
        mm.revert();
        ctx.revert();
        counts.forEach(c => { c.textContent = c.dataset.count ?? ''; });
      };
    });
    return () => { dead = true; cleanup(); };
  }, [live]);

  // the page frame (Shell) is not mounted here, so the document language follows the choice itself
  useEffect(() => {
    document.documentElement.lang = S.lang;
    // the prerendered title is Kazakh; it follows the language too
    document.title = S.lang === 'ru' ? 'SIVA — неофициальное приложение для студентов' : S.lang === 'en' ? 'SIVA — an unofficial app for students' : 'SIVA — студенттерге арналған ресми емес қосымша';
  }, [S.lang]);

  // another language changes line lengths: measure the pinned parts again
  useEffect(() => {
    if (reducedMotion()) return;
    const id = window.setTimeout(() => { void loadMotion().then(({ ScrollTrigger }) => ScrollTrigger.refresh()); }, 150);
    return () => window.clearTimeout(id);
  }, [S.lang]);

  const words = [tt('Сабақ кестесі', 'Расписание'), tt('Мерзімдер', 'Дедлайны'), tt('Гранттар', 'Гранты'), tt('Шетелде оқу', 'Учёба за рубежом')];
  const rest = tt('бір қосымшада', 'в одном приложении');
  const caps = [tt('Кестең әрқашан қолыңда', 'Расписание всегда под рукой'), tt('Мерзімді ұмытпайсың', 'Дедлайн не пропустите'), tt('Грантыңды тап', 'Найдите свой грант'), tt('Шетелге жол', 'Путь за рубеж')];
  const example = tt('Мысал деректер', 'Пример данных');

  const jobs = [
    {
      id: 'study', n: '01', title: tt('Оқу', 'Учёба'),
      text: tt('Күнделікті оқуға керек нәрсенің бәрі: кесте, мерзімдер, бағалар және емтиханға дайындық.', 'Всё для ежедневной учёбы: расписание, дедлайны, оценки и подготовка к экзаменам.'),
      chips: [tt('Сабақ кестесі', 'Расписание'), tt('Мерзімдер', 'Дедлайны'), 'GPA', tt('Емтиханға дайындық', 'Подготовка к экзаменам')],
      cards: [
        <MockCard key="a" tone="violet" tag={tt('Кесте', 'Расписание')} title={tt('Бүгінгі сабақтар', 'Пары на сегодня')} meta={tt('09:00 · 11:00 · 14:30', '09:00 · 11:00 · 14:30')} foot={tt('Келесі пән алдын ала ескертіледі', 'О следующей паре напомнят заранее')} />,
        <MockCard key="b" tone="rose" tag={tt('Мерзімдер', 'Дедлайны')} title={tt('Тапсырмалар мен емтихандар', 'Задания и экзамены')} meta={tt('Бір күнтізбеде, қанша күн қалғаны көрінеді', 'В одном календаре, видно сколько дней осталось')} />,
        <MockCard key="c" tone="mint" tag="GPA" title={tt('Орташа балл есептегіш', 'Калькулятор среднего балла')} meta={tt('Пәндер мен бағалар бойынша', 'По предметам и оценкам')} foot={<b className="num lp-big">3.42</b>} />,
        <MockCard key="d" tone="sky" tag={tt('Емтихан', 'Экзамен')} title={tt('Емтиханға дайындық', 'Подготовка к экзамену')} meta={tt('Карточкалар мен тест сұрақтары', 'Карточки и тестовые вопросы')} />,
      ],
    },
    {
      id: 'chances', n: '02', title: tt('Мүмкіндіктер', 'Возможности'),
      text: tt('Гранттар мен стипендиялар, шетелде оқу, тегін курстар және байқаулар бір жерде жиналған.', 'Гранты и стипендии, учёба за рубежом, бесплатные курсы и конкурсы собраны в одном месте.'),
      chips: [tt('Гранттар', 'Гранты'), tt('Шетелде оқу', 'Учёба за рубежом'), tt('Тегін курстар', 'Бесплатные курсы'), tt('Байқаулар', 'Конкурсы')],
      cards: [
        <MockCard key="a" tone="mint" tag={tt('Грант', 'Грант')} title={tt('Гранттар мен стипендиялар', 'Гранты и стипендии')} meta={tt('Талабы мен мерзімі бір карточкада', 'Условия и срок в одной карточке')} />,
        <MockCard key="b" tone="sky" tag={tt('Шетелде оқу', 'За рубежом')} title={tt('Алмасу, магистратура, Work & Travel', 'Обмен, магистратура, Work & Travel')} meta={tt('Шетелге жол бағыттары', 'Дорожные карты за рубеж')} />,
        <MockCard key="c" tone="violet" tag={tt('Курс', 'Курс')} title={tt('Тегін курстар', 'Бесплатные курсы')} meta={tt('Тіл, IT, дайындық материалдары', 'Языки, IT, материалы для подготовки')} />,
        <MockCard key="d" tone="peach" tag={tt('Байқау', 'Конкурс')} title={tt('Байқаулар мен хакатондар', 'Конкурсы и хакатоны')} meta={tt('Мерзімі күнтізбеге түседі', 'Сроки попадают в календарь')} />,
      ],
    },
    {
      id: 'life', n: '03', title: tt('Студенттік өмір', 'Студенческая жизнь'),
      text: tt('Университеттен тыс та, ішінде де қызық: клубтар, жеңілдіктер, материалдар және кампус картасы.', 'Интересно и вне пар: клубы, скидки, материалы и карта кампуса.'),
      chips: [tt('Клубтар', 'Клубы'), tt('Жеңілдіктер', 'Скидки'), tt('Материалдар', 'Материалы')],
      cards: [
        <MockCard key="a" tone="rose" tag={tt('Клуб', 'Клуб')} title={tt('Университет клубтары', 'Клубы университета')} meta={tt('Бағыты бойынша таңда', 'Выбирайте по направлению')} />,
        <MockCard key="b" tone="peach" tag={tt('Жеңілдік', 'Скидка')} title={tt('Студенттік билетпен жеңілдіктер', 'Скидки по студенческому билету')} meta={tt('Қайда және қанша екені тізімде', 'Где и сколько — в списке')} />,
        <MockCard key="c" tone="violet" tag={tt('Материал', 'Материал')} title={tt('Оқу материалдарының кітапханасы', 'Библиотека учебных материалов')} meta={tt('Емтихан, IELTS, жұмысқа дайындық', 'Экзамены, IELTS, подготовка к работе')} />,
        <MockCard key="d" tone="sky" tag={tt('Карта', 'Карта')} title={tt('Кампус картасы', 'Карта кампуса')} meta={tt('Корпустар мен аудиториялар', 'Корпуса и аудитории')} />,
      ],
    },
  ];

  const nums: [number, string][] = [
    [stats.opportunities, tt('барлық мүмкіндік', 'всего возможностей')],
    [stats.grants, tt('грант пен стипендия', 'грантов и стипендий')],
    [stats.courses, tt('курс', 'курсов')],
    [stats.clubs, tt('клуб', 'клубов')],
    [stats.materials, tt('оқу материалы', 'учебных материалов')],
    [stats.discounts, tt('студенттік жеңілдік', 'студенческих скидок')],
  ];

  const faq: [string, string][] = [
    [tt('Бұл университеттің ресми қосымшасы ма?', 'Это официальное приложение университета?'),
      tt('Жоқ. SIVA — студенттер жасаған ресми емес қосымша. Маңызды мәліметті (мерзім, өтінім талабы) ресми көзден де тексеріп отыр.', 'Нет. SIVA — неофициальное приложение, его делают студенты. Важные сведения (сроки, условия заявок) проверяйте ещё и в официальном источнике.')],
    [tt('Тегін бе?', 'Это бесплатно?'), tt('Иә, қолдану тегін.', 'Да, пользоваться бесплатно.')],
    [tt('Қай университеттер үшін?', 'Для каких университетов?'),
      tt('Қазір пилот кезеңі: қосымша С. Сейфуллин атындағы ҚАТУ-да сыналып жатыр. Жоспар — Қазақстанның барлық университеттері.', 'Сейчас пилот: приложение тестируется в КАТУ имени С. Сейфуллина. План — все университеты Казахстана.')],
    [tt('Тіркелу керек пе?', 'Нужно ли регистрироваться?'),
      tt('Міндетті емес. Кесте, мерзімдер, GPA және профиль тіркелусіз жұмыс істейді. Тіркелгі (Telegram, email немесе Google арқылы) тіркелу, жариялау, өтінім беру сияқты ортақ әрекеттерге ғана керек.', 'Необязательно. Расписание, дедлайны, GPA и профиль работают без регистрации. Аккаунт (через Telegram, email или Google) нужен только для общих действий: регистрации, публикации, подачи заявок.')],
    [tt('Қай тілдерде?', 'На каких языках?'), tt('Қазақша, орысша және ағылшынша. Тілді жоғарыдағы батырмамен ауыстыра аласың.', 'На казахском, русском и английском. Язык переключается кнопкой вверху.')],
    [tt('Деректерім қайда сақталады?', 'Где хранятся мои данные?'),
      tt('Тіркелгі деректері Қазақстандағы серверде сақталады. Профиль мен баптаулар негізінен өз құрылғыңда қалады.', 'Данные аккаунта хранятся на сервере в Казахстане. Профиль и настройки в основном остаются на вашем устройстве.')],
  ];

  return (
    <div className="lp" ref={root}>
      <header className="lp-top">
        <div className="lp-wrap lp-top-in">
          <Link href="/welcome" className="lp-brand" aria-label="SIVA"><Logo /><span>SIVA</span></Link>
          <div className="lp-langs" role="group" aria-label={tt('Тіл', 'Язык')}>
            {LANG_BTN.map(([l, short, name]) => (
              <button key={l} type="button" lang={l} aria-label={name} aria-pressed={S.lang === l} onClick={() => update(s => { s.lang = l; })}>{short}</button>
            ))}
          </div>
        </div>
      </header>

      <main id="main">
        <section className="lp-hero" aria-labelledby="lp-h1">
          <div className="lp-wrap lp-hero-grid">
            <div className="lp-hero-copy">
              <p className="lp-pill">{tt('Студенттер жасаған · Ресми емес · Тегін', 'Сделано студентами · Неофициально · Бесплатно')}</p>
              <h1 id="lp-h1" className="lp-h1">
                <span className="sr-only">{`${words.join(', ')} — ${rest}`}</span>
                <Cycler words={words} />
                <span className="lp-h1-rest" aria-hidden="true">— {rest}</span>
              </h1>
              <p className="lp-sub">{tt('SIVA — Қазақстан студенттері үшін студенттердің өзі жасаған ресми емес қосымша. Сабақ кестесі, мерзімдер, баға мен GPA, гранттар, жеңілдіктер — бәрі тегін.', 'SIVA — неофициальное приложение для студентов Казахстана, которое делают сами студенты. Расписание, дедлайны, оценки и GPA, гранты, скидки — всё бесплатно.')}</p>
              <div className="lp-cta">
                <button type="button" className="lp-btn" onClick={start}>{tt('Бастау', 'Начать')}</button>
                <a className="lp-btn lp-btn-ghost" href="#inside">{tt('Не бар екенін көру', 'Посмотреть, что внутри')}</a>
              </div>
              <p className="lp-note">{tt('Қазір сынақ кезеңі: бір университетте (С. Сейфуллин атындағы ҚАТУ). Кейін — Қазақстанның барлық университеттері.', 'Сейчас пилот в одном университете (КАТУ имени С. Сейфуллина). Дальше — все университеты Казахстана.')}</p>
            </div>
            <div className="lp-hero-vis">
              <div className="lp-hero-img">
                {/* eslint-disable-next-line @next/next/no-img-element -- plain file from /public/landing, swapped by the owner; hidden if missing */}
                {heroOk ? <img src="/landing/hero.webp" alt="" width={880} height={880} onError={() => setHeroOk(false)} /> : null}
              </div>
              <HeroStack />
              <p className="lp-ex">{example}</p>
            </div>
          </div>
        </section>

        <section className={`lp-film${live && !filmOff ? ' is-live' : ''}`} aria-labelledby="lp-film-h">
          <h2 id="lp-film-h" className="sr-only">{tt('SIVA күнделікті өмірде қалай көмектеседі', 'Как SIVA помогает в повседневной жизни')}</h2>
          <div className="lp-film-stage">
            <video muted playsInline preload="metadata" poster="/landing/film-poster.webp" aria-hidden="true" tabIndex={-1}>
              <source src="/landing/film.mp4" type="video/mp4" />
            </video>
            <div className="lp-film-cap">
              {caps.map((c, i) => <p key={i} className={`lp-film-line${i === cap ? ' on' : ''}`} aria-hidden={i !== cap}>{c}</p>)}
              <div className="lp-dots" aria-hidden="true">{caps.map((_, i) => <i key={i} className={i === cap ? 'on' : ''} />)}</div>
            </div>
          </div>
          <ol className="lp-film-static lp-wrap">
            {caps.map((c, i) => (
              <li key={i}>
                {/* eslint-disable-next-line @next/next/no-img-element -- static scene frames, supplied by the owner */}
                <img src={`/landing/scene-${i + 1}.webp`} alt="" width={1280} height={716} loading="lazy" />
                <p>{c}</p>
              </li>
            ))}
          </ol>
        </section>

        <section className="lp-inside" id="inside" aria-labelledby="lp-inside-h">
          <div className="lp-wrap lp-reveal">
            <h2 id="lp-inside-h" className="lp-h2">{tt('Ішінде не бар', 'Что внутри')}</h2>
            <p className="lp-lead">{tt('Үш негізгі іс: оқу, мүмкіндіктер, студенттік өмір. Оқу — бірінші орында.', 'Три главных дела: учёба, возможности, студенческая жизнь. Учёба — на первом месте.')}</p>
            <p className="lp-ex lp-ex-line">{example}</p>
          </div>
          {jobs.map(j => (
            <div className="lp-job" key={j.id} id={`job-${j.id}`}>
              <div className="lp-job-pin">
                <div className="lp-wrap lp-job-head lp-reveal">
                  <span className="lp-job-n num">{j.n}</span>
                  <h3 className="lp-h3">{j.title}</h3>
                  <p className="lp-job-text">{j.text}</p>
                  <ul className="lp-chips">{j.chips.map(c => <li key={c}>{c}</li>)}</ul>
                </div>
                <div className="lp-strip">
                  <div className="lp-track lp-wrap">{j.cards}</div>
                </div>
              </div>
            </div>
          ))}
        </section>

        <section className="lp-nums" aria-labelledby="lp-nums-h">
          <div className="lp-wrap">
            <h2 id="lp-nums-h" className="lp-h2 lp-reveal">{tt('Қазір қосымшада', 'Сейчас в приложении')}</h2>
            <ul className="lp-num-grid">
              {nums.map(([v, label]) => (
                <li key={label} className="lp-num-tile lp-reveal"><b className="num" data-count={v}>{v}</b><span>{label}</span></li>
              ))}
            </ul>
            <p className="lp-ex lp-ex-line lp-reveal">{tt('Нақты сандар, 2026 жылғы 20 қарашадағы жағдай бойынша. Қосымша толықтырылып отырады.', 'Реальные числа на 20 ноября 2026 года. Приложение постоянно пополняется.')}</p>
          </div>
        </section>

        <section className="lp-who" aria-labelledby="lp-who-h">
          <div className="lp-wrap lp-who-grid">
            <div className="lp-reveal">
              <h2 id="lp-who-h" className="lp-h2">{tt('Оны кім жасайды', 'Кто это делает')}</h2>
              <p className="lp-lead">{tt('SIVA — университеттің қосымшасы емес. Оны студенттер өз бетінше жасайды және тегін ұсынады.', 'SIVA — не приложение университета. Его самостоятельно делают студенты и дают пользоваться бесплатно.')}</p>
            </div>
            <ul className="lp-facts">
              <li className="lp-reveal"><b>{tt('Студенттер жасайды', 'Делают студенты')}</b><span>{tt('Студенттерге студенттің көзімен.', 'Для студентов, глазами студента.')}</span></li>
              <li className="lp-reveal"><b>{tt('Ресми емес', 'Неофициально')}</b><span>{tt('Университет атынан жарияланбайды.', 'Не публикуется от имени университета.')}</span></li>
              <li className="lp-reveal"><b>{tt('Қазір — пилот', 'Сейчас — пилот')}</b><span>{tt('Бір университетте сыналып жатыр: С. Сейфуллин атындағы ҚАТУ.', 'Тестируется в одном университете: КАТУ имени С. Сейфуллина.')}</span></li>
              <li className="lp-reveal"><b>{tt('Кейін — бүкіл ел', 'Дальше — вся страна')}</b><span>{tt('Жоспар: Қазақстанның барлық университеттері.', 'План: все университеты Казахстана.')}</span></li>
              <li className="lp-reveal"><b>{tt('Тегін', 'Бесплатно')}</b><span>{tt('Қолдану үшін ақы алынбайды.', 'За использование не берут плату.')}</span></li>
            </ul>
          </div>
        </section>

        <section className="lp-faq" aria-labelledby="lp-faq-h">
          <div className="lp-wrap lp-faq-in">
            <h2 id="lp-faq-h" className="lp-h2 lp-reveal">{tt('Жиі қойылатын сұрақтар', 'Частые вопросы')}</h2>
            <div className="lp-faq-list">
              {faq.map(([q, a]) => (
                <details key={q} className="lp-q lp-reveal"><summary>{q}</summary><p>{a}</p></details>
              ))}
            </div>
          </div>
        </section>

        <section className="lp-final" aria-labelledby="lp-final-h">
          <div className="lp-wrap">
            <div className="lp-final-box lp-reveal">
              <h2 id="lp-final-h" className="lp-h2">{tt('Бастауға дайынсың ба?', 'Готовы начать?')}</h2>
              <p>{tt('Тіркелусіз-ақ кесте мен мерзімдерді қосып, мүмкіндіктерді қарай бер.', 'Можно без регистрации: добавьте расписание и дедлайны, смотрите возможности.')}</p>
              <button type="button" className="lp-btn lp-btn-inv" onClick={start}>{tt('Бастау', 'Начать')}</button>
            </div>
          </div>
        </section>
      </main>

      <footer className="lp-foot">
        <div className="lp-wrap lp-foot-in">
          <span className="lp-brand"><Logo /><span>SIVA</span></span>
          <p>{tt('Студенттер жасаған ресми емес қосымша. Пилот: С. Сейфуллин атындағы ҚАТУ.', 'Неофициальное приложение, сделанное студентами. Пилот: КАТУ имени С. Сейфуллина.')}</p>
          <nav aria-label={tt('Сілтемелер', 'Ссылки')}>
            <Link href="/privacy">{tt('Құпиялылық саясаты', 'Политика конфиденциальности')}</Link>
            <button type="button" className="lp-link" onClick={start}>{tt('Қосымшаны ашу', 'Открыть приложение')}</button>
          </nav>
        </div>
      </footer>
    </div>
  );
}
