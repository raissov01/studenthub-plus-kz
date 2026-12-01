/* «Сива дегеніміз не»: the plain-text explanation of the landing, server-rendered in all three languages (the page
   language shows the full block, the other two are small lang-tagged paragraphs), so a search engine and an answer
   engine can read what SIVA is without running a script. Facts only: no claim that the app is official, and the
   university is named only as «for students of». The WhatsApp text follows docs/WHATSAPP_BOT.md. */
import type { Lang } from '@/lib/types';

type About = { h2: string; p: string; waH: string; waP: string };

export const ABOUT: Record<Lang, About> = {
  kk: {
    h2: 'Сива дегеніміз не?',
    p: 'SIVA (Сива) — студенттердің өзі жасаған ресми емес студент көмекшісі. Сабақ кестесі, мерзімдер, бағалар (Platonus), квиз, анықтама, гранттар мен стипендиялар, жеңілдіктер бір қосымшада. Қазір пилот кезеңінде С. Сейфуллин атындағы ҚАТУ студенттеріне арналған, қолдану тегін.',
    waH: 'WhatsApp-тағы Сива',
    waP: 'Сива WhatsApp-та да бар. Студенттер тобында хабарламаны «Сива, ...» деп бастасаң, бот емтихан, мерзім және оқу мәселелері бойынша жауап береді; жеке чатта аккаунтты байлауға көмектеседі. Шақырусыз жазбайды.',
  },
  ru: {
    h2: 'Что такое Сива?',
    p: 'SIVA (Сива) — неофициальный помощник студента, который делают сами студенты. Расписание, дедлайны, оценки (Platonus), квиз, справки, гранты и стипендии, скидки в одном приложении. Сейчас пилот для студентов КАТУ имени С. Сейфуллина, пользоваться бесплатно.',
    waH: 'Сива в WhatsApp',
    waP: 'Сива есть и в WhatsApp. Если в студенческой группе начать сообщение со слов «Сива, ...», бот ответит на вопросы про экзамены, дедлайны и учёбу; в личном чате поможет привязать аккаунт. Сам без приглашения не пишет.',
  },
  en: {
    h2: 'What is Siva?',
    p: 'SIVA (Siva, Сива) is an unofficial student assistant made by students themselves. Timetable, deadlines, grades (Platonus), quizzes, certificate requests, grants and scholarships, and discounts in one app. Currently a pilot for students of Seifullin Kazakh Agro Technical University, free to use.',
    waH: 'Siva in WhatsApp',
    waP: 'Siva is also in WhatsApp. Start a message in a student group with «Siva, ...» and the bot answers questions about exams, deadlines and studies; in a private chat it helps connect your account. It never writes first.',
  },
};
