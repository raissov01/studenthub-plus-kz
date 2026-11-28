'use client';
/* «Бұл не?» for the grade words a first-year student meets on «Бағалар» (ТК, РК, Р, рұқсат, емтихан, қорытынды, н,
   н.п., ОСӨЖ, GPA, транскрипт): one sentence each, behind a small (i) button next to the word, and the «Бағалар қалай
   есептеледі» sheet that tells the whole formula in words with a worked example. The numbers come from lib/scores.ts
   GRADING, so the text follows the formula the screens use. */
import { useId, useState } from 'react';
import { useApp, type App } from '@/components/app';
import { Icon } from '@/components/ui';
import { final, fmtScore, GRADING, letter } from '@/lib/scores';

type TT = App['tt'];
export type GradeTerm = 'tk' | 'rk' | 'r' | 'adm' | 'exam' | 'final' | 'abs' | 'np' | 'srsp' | 'gpa' | 'transcript' | 'avg';

const pct = (x: number) => fmtScore(Math.round(x * 100));

/** the plain name of a term (with the abbreviation in brackets) and its one-sentence meaning */
export function termText(k: GradeTerm, tt: TT): { name: string; text: string } {
  const g = GRADING;
  switch (k) {
    case 'tk': return { name: tt('Ағымдағы бақылау (ТК)', 'Текущий контроль (ТК)'), text: tt('Әр сабақ түрінің апталық бағаларының орташасы, салмақпен қосылады: дәріс 0,2, ОСӨЖ 0,3, қалғаны практика мен зертханаға.', 'Средние недельных оценок по видам занятий, сложенные с весами: лекция 0,2, СРСП 0,3, остальное — практика и лабораторные.') };
    case 'rk': return { name: tt('Аралық бақылау (РК)', 'Рубежный контроль (РК)'), text: tt('Сабақ түрлері ТК-ының қарапайым орташасы (салмақсыз); Platonus оны бүтінге дейін кесіп көрсетеді. РК1 — 1–7 апта, РК2 — 8–15 апта.', 'Простое среднее ТК видов занятий (без весов); Platonus показывает его без дробной части. РК1 — недели 1–7, РК2 — недели 8–15.') };
    case 'r': return { name: tt('Рейтинг (Р1, Р2)', 'Рейтинг (Р1, Р2)'), text: tt('Жартыжылдықтың бағасы: Р = (ТК + РК) / 2. Р1 — 1–7 апта, Р2 — 8–15 апта.', 'Оценка половины семестра: Р = (ТК + РК) / 2. Р1 — недели 1–7, Р2 — недели 8–15.') };
    case 'adm': return { name: tt('Рұқсат рейтингі', 'Рейтинг допуска'), text: tt(`Екі рейтингтің орташасы, (Р1 + Р2) / 2: кемінде ${g.minAdmission} болса, емтиханға жіберіледі.`, `Среднее двух рейтингов, (Р1 + Р2) / 2: если не меньше ${g.minAdmission}, вас допускают к экзамену.`) };
    case 'exam': return { name: tt('Емтихан', 'Экзамен'), text: tt(`Сессиядағы қорытынды емтихан, 0–100 балл: пән жабылу үшін кемінде ${g.minExam} алу керек.`, `Итоговый экзамен в сессию, 0–100 баллов: чтобы закрыть предмет, нужно не меньше ${g.minExam}.`) };
    case 'final': return { name: tt('Қорытынды баға', 'Итоговая оценка'), text: tt(`Рұқсат рейтингінің ${pct(g.admission)} %-ы мен емтиханның ${pct(g.exam)} %-ы қосылады; осы балдан әріптік баға (A, B+ …) шығады.`, `Складываются ${pct(g.admission)} % рейтинга допуска и ${pct(g.exam)} % экзамена; из этого балла получается буквенная оценка (A, B+ …).`) };
    case 'abs': return { name: tt('н — қатыспады', 'н — отсутствие'), text: tt('Сабаққа келмедіңіз: бұл апта 0 балл болып есептеледі.', 'Вы не пришли на занятие: эта неделя считается как 0 баллов.') };
    case 'np': return { name: tt('н.п. — баға қарастырылмаған', 'н.п. — оценка не предусмотрена'), text: tt('Бұл аптада бұл сабақ түріне баға қойылмайды, сондықтан есепке кірмейді.', 'На этой неделе по этому виду занятий оценки нет, поэтому она не считается.') };
    case 'srsp': return { name: tt('ОСӨЖ', 'СРСП'), text: tt('Оқытушының басшылығымен студенттің өзіндік жұмысы: оқытушымен бірге орындайтын тапсырмалар.', 'Самостоятельная работа студента под руководством преподавателя: задания, которые вы делаете вместе с преподавателем.') };
    case 'gpa': return { name: 'GPA', text: tt('Әріптік бағалардың 0–4 шкаласындағы орташасы (A = 4,0), әр пән кредитіне қарай өлшенеді. Шәкіртақы мен грант кезінде жиі ескеріледі.', 'Среднее буквенных оценок по шкале 0–4 (A = 4,0), каждый предмет весит по своим кредитам. Его часто учитывают при стипендии и гранте.') };
    case 'transcript': return { name: tt('Транскрипт', 'Транскрипт'), text: tt('Өткен семестрлердің барлық қорытынды бағалары мен GPA жазылған ресми тізім.', 'Официальный список всех итоговых оценок прошлых семестров и GPA.') };
    case 'avg': return { name: tt('Орташа рейтинг', 'Средний рейтинг'), text: tt('Осы семестрдегі барлық пәннің қазіргі рейтингінің орташасы.', 'Среднее текущих рейтингов всех предметов этого семестра.') };
  }
}

/** a small (i) button after a word; a tap shows the one-sentence meaning right under it (no hover, works with a keyboard) */
export function Tip({ k, className }: { k: GradeTerm; className?: string }) {
  const { tt } = useApp();
  const [open, setOpen] = useState(false);
  const id = useId();
  const t = termText(k, tt);
  return (
    <span className={`tip${className ? ` ${className}` : ''}`} data-tip={k}>
      <button type="button" className="tip-btn" aria-expanded={open} aria-controls={id} aria-label={tt(`${t.name}: бұл не?`, `${t.name}: что это?`)}
        onClick={e => { e.stopPropagation(); setOpen(o => !o); }}><Icon n="info" s={16} /></button>
      {open ? <span className="tip-text" id={id} role="note">{t.text}</span> : null}
    </span>
  );
}

/** «Бағалар қалай есептеледі?»: a link-button that opens the explainer sheet */
export function HowButton({ id = 'gbHow' }: { id?: string }) {
  const { tt, openSheet } = useApp();
  return (
    <button type="button" className="link-btn small how-btn" id={id} onClick={() => openSheet(<HowSheet />)}>
      <Icon n="info" s={16} /> {tt('Бағалар қалай есептеледі?', 'Как считаются оценки?')}
    </button>
  );
}

/** the whole formula in words, step by step, with one worked example computed by the app's own formula */
export function HowSheet() {
  const { tt } = useApp();
  const g = GRADING;
  const ex = { rk1: 80, rk2: 70, exam: 85 };
  const adm = (ex.rk1 + ex.rk2) / 2;
  const fin = final(ex)!;
  const steps: { h: string; p: string }[] = [
    { h: tt('1. Апталық бағалар', '1. Оценки по неделям'), p: tt('Әр аптада оқытушы 0–100 балл қояды. «н» — қатыспадыңыз (0 балл), «н.п.» — бұл аптаға баға жоқ (есепке кірмейді). Сабақ түрлері: дәріс, практикалық, зертханалық, ОСӨЖ (оқытушымен өзіндік жұмыс).', 'Каждую неделю преподаватель ставит 0–100 баллов. «н» — вы отсутствовали (0 баллов), «н.п.» — оценки за неделю нет (не считается). Виды занятий: лекция, практика, лабораторная, СРСП (работа с преподавателем).') },
    { h: tt('2. Екі рейтинг: Р1 және Р2', '2. Два рейтинга: Р1 и Р2'), p: tt('Семестр екіге бөлінеді: 1–7 апта және 8–15 апта. Әр бөлікте әр сабақ түрінің апталық бағаларының орташасы алынады. Ағымдағы бақылау (ТК) — олардың салмақпен қосындысы (дәріс 0,2, ОСӨЖ 0,3, қалғаны практика мен зертхана). Аралық бақылау (РК) — сол орташалардың қарапайым орташасы. Рейтинг Р = (ТК + РК) / 2: 1-рейтинг (Р1) және 2-рейтинг (Р2).', 'Семестр делится на две части: недели 1–7 и 8–15. В каждой берётся среднее недельных оценок по каждому виду занятий. Текущий контроль (ТК) — их сумма с весами (лекция 0,2, СРСП 0,3, остальное — практика и лабораторные). Рубежный контроль (РК) — простое среднее тех же средних. Рейтинг Р = (ТК + РК) / 2: Р1 и Р2.') },
    { h: tt('3. Емтиханға рұқсат', '3. Допуск к экзамену'), p: tt(`Рұқсат рейтингі = (Р1 + Р2) / 2. Ол кемінде ${g.minAdmission} болса, емтиханға жіберілесіз; төмен болса — жоқ.`, `Рейтинг допуска = (Р1 + Р2) / 2. Если он не меньше ${g.minAdmission}, вас допускают к экзамену; если ниже — нет.`) },
    { h: tt('4. Қорытынды баға', '4. Итоговая оценка'), p: tt(`Қорытынды = ${fmtScore(g.admission)} × рұқсат + ${fmtScore(g.exam)} × емтихан. Емтиханнан кемінде ${g.minExam} алу керек. Қорытынды балл әріпке айналады.`, `Итог = ${fmtScore(g.admission)} × допуск + ${fmtScore(g.exam)} × экзамен. На экзамене нужно не меньше ${g.minExam}. Итоговый балл переводится в букву.`) },
  ];
  return (
    <div className="how" id="gbHowSheet">
      <h2>{tt('Бағалар қалай есептеледі', 'Как считаются оценки')}</h2>
      {steps.map(s => <section key={s.h} className="how-step"><h3 className="small">{s.h}</h3><p className="small">{s.p}</p></section>)}
      <section className="how-step how-ex" aria-labelledby="gbHowEx">
        <h3 className="small" id="gbHowEx">{tt('Мысал', 'Пример')}</h3>
        <ol className="small how-calc">
          <li>{tt(`Р1 = ${ex.rk1}, Р2 = ${ex.rk2} → рұқсат = (${ex.rk1} + ${ex.rk2}) / 2 = ${fmtScore(adm)}: емтиханға жіберілесіз.`, `Р1 = ${ex.rk1}, Р2 = ${ex.rk2} → допуск = (${ex.rk1} + ${ex.rk2}) / 2 = ${fmtScore(adm)}: вы допущены.`)}</li>
          <li>{tt(`Емтихан ${ex.exam} → қорытынды = ${fmtScore(g.admission)} × ${fmtScore(adm)} + ${fmtScore(g.exam)} × ${ex.exam} = ${fmtScore(fin)} → ${letter(fin)}.`, `Экзамен ${ex.exam} → итог = ${fmtScore(g.admission)} × ${fmtScore(adm)} + ${fmtScore(g.exam)} × ${ex.exam} = ${fmtScore(fin)} → ${letter(fin)}.`)}</li>
        </ol>
      </section>
      <section className="how-step" aria-labelledby="gbHowL">
        <h3 className="small" id="gbHowL">{tt('Әріптік бағалар', 'Буквенные оценки')}</h3>
        <ul className="how-letters tiny">
          {g.letters.filter(([l]) => l !== 'F').map(([l, min]) => <li key={l}><b>{l}</b> <span className="num">≥ {min}</span></li>)}
          <li><b>F</b> <span>{tt(`${g.minFinal}-ден төмен`, `ниже ${g.minFinal}`)}</span></li>
        </ul>
      </section>
      <section className="how-step">
        <h3 className="small">GPA</h3>
        <p className="small">{termText('gpa', tt).text}</p>
      </section>
      <p className="tiny muted">{tt('Бұл SIVA-ның түсіндірмесі, Platonus журналының нақты беттерімен тексерілген. Ресми ереже — университеттің академиялық саясатында.', 'Это объяснение SIVA, сверенное с реальными страницами журнала Platonus. Официальные правила — в академической политике университета.')}</p>
    </div>
  );
}
