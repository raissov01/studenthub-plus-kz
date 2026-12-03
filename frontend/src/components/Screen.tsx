'use client';
/* Renders the screen for a view id ('home', 'opps:jobs', 'job:j1', ...). */
import { Ai, Chat, DeckView, Interview, Match, PlanView, Resume, Study } from '@/components/views/ai';
import { JobView, OppView } from '@/components/views/detail';
import { Home, Notifications, Saved, Services } from '@/components/views/home';
import { Search, SectionScreen } from '@/components/views/search';
import { MapView } from '@/components/views/map';
import { Admission, DocView, Pay, Profile } from '@/components/views/profile';
import { AdminHealth } from '@/components/views/admin-health';
import { AdminKatuTT } from '@/components/views/admin-katu';
import { Admin } from '@/components/views/admin';
import { AdminUsers } from '@/components/views/admin-users';
import { AdminAudit, AdminExports, AdminModeration, AdminRoles, AdminVoice } from '@/components/views/admin-console';
import { AdminShop } from '@/components/views/admin-shop';
import { AdminLayout } from '@/components/views/admin-layout';
import dynamic from 'next/dynamic';
import { ScreenLoading } from '@/components/ScreenLoading';
// the materials list is ~180 KB of data: load it only when the screen is opened, not in every page's shared chunk
const Useful = dynamic(() => import('@/components/views/useful').then(m => m.Useful), { ssr: false, loading: () => <ScreenLoading /> });
import { Ambassador, CertificateView } from '@/components/views/ambassador';
import { Checkin, DbEventView, Organize } from '@/components/views/events';
import { Market } from '@/components/views/market';
import { AdminMentors, AmbassadorMentors, Mentors } from '@/components/views/mentors';
import { AdminAmbassadors, AdminMarket, AdminQueue, AdminReports } from '@/components/views/moderation';
import { NotFound } from '@/components/views/common';
import { Announcements } from '@/components/views/jobs-b2b';
import { AdminEmployers, AdminStaff, EmployerCabinet } from '@/components/views/employer';
import { UniversityCabinet } from '@/components/views/university';
import { AdminContent } from '@/components/views/admin-content';
import { AdminFeeds } from '@/components/views/feeds';
import { MySuggestionsPage, SuggestPage } from '@/components/views/suggest';
import { CalendarView } from '@/components/views/calendar';
import { AdminPoints } from '@/components/views/points';
import { CafeScreen } from '@/components/views/cafe';
import { AdminCafe } from '@/components/views/cafe-admin';
import { PrintScreen } from '@/components/views/print';
import { AdminPrint } from '@/components/views/print-admin';
import { SubjectsScreen } from '@/components/views/subjects';
import { FocusScreen } from '@/components/views/focus';
import { TimetableScreen } from '@/components/views/timetable';
import { VoiceStaff, WellbeingScreen } from '@/components/views/voice';
import { LostFoundScreen } from '@/components/views/lostfound';
import { QAScreen } from '@/components/views/qa';
import { RoommatesScreen } from '@/components/views/roommates';
import { CampusScreen } from '@/components/views/campus-feed';
import { AdminClubs, ClubScreen, ClubsScreen } from '@/components/views/clubs';
import { GroupScreen } from '@/components/views/group';
import { BoothScreen } from '@/components/views/fairs';
import { parseView } from '@/lib/routes';
import { sectionOfView } from '@/lib/sections';
import { CardCheckScreen, VerifyQueue } from '@/components/views/verify';
import { DocQueue } from '@/components/views/docreq';
import { DeanDash } from '@/components/views/deandash';
import { HubScreen, LearnScreen } from '@/components/views/hub';
import { AllServices } from '@/components/views/all';
import { FeedScreen } from '@/components/views/feed';
import { TabbedPage } from '@/components/views/tabbed';

/* loaded on their own: the guide texts, the scholarships and the internships stay out of the shared bundle */
const GuideView = dynamic(() => import('@/components/views/journey-guide').then(m => m.GuideView), { loading: () => <ScreenLoading /> });
/* the book reader (pdf.js, pdf-lib, the files catalogue): only on /read/<id> */
const Reader = dynamic(() => import('@/features/reader/Reader').then(m => m.Reader), { ssr: false, loading: () => <ScreenLoading /> });
const Masters = dynamic(() => import('@/components/views/abroad').then(m => m.Masters), { loading: () => <ScreenLoading /> });
/* «Құжаттарды дайындау»: the programme lists and the general guide */
const PrepScreen = dynamic(() => import('@/components/views/doccheck').then(m => m.PrepScreen), { loading: () => <ScreenLoading /> });
const DocGuideScreen = dynamic(() => import('@/components/views/doccheck').then(m => m.DocGuideScreen), { loading: () => <ScreenLoading /> });
/* «Студент ағыны» (docs/api/social.md): its own chunk, loaded when /feed opens */
const SocialScreen = dynamic(() => import('@/components/views/social').then(m => m.SocialScreen), { ssr: false, loading: () => <ScreenLoading /> });
const GradInternships = dynamic(() => import('@/components/views/abroad').then(m => m.GradInternships), { loading: () => <ScreenLoading /> });

/** the /admin/* screens (inside AdminLayout) */
function adminScreen(prm: string) {
  if (!prm) return <Admin />;
  const sub = prm.replace(/\?.*$/, '');
  if (sub === 'users') return <AdminUsers />;
  if (sub === 'audit') return <AdminAudit />;
  if (sub === 'roles') return <AdminRoles />;
  if (sub === 'exports') return <AdminExports />;
  if (sub === 'voice') return <AdminVoice />;
  if (sub === 'moderation') return <AdminModeration />;
  if (sub === 'shop') return <AdminShop />;
  if (sub === 'verify') return <VerifyQueue />;
  if (sub === 'docs') return <DocQueue />;
  if (sub === 'university') return <DeanDash />;
  if (prm === 'health') return <AdminHealth />;
  if (prm === 'timetable') return <AdminKatuTT />;
  if (prm === 'queue') return <AdminQueue />;
  if (prm === 'reports') return <AdminReports />;
  if (prm === 'mentors') return <AdminMentors />;
  if (prm === 'ambassadors') return <AdminAmbassadors />;
  if (prm === 'market') return <AdminMarket />;
  if (prm === 'employers') return <AdminEmployers />;
  if (prm === 'staff') return <AdminStaff />;
  if (prm === 'points') return <AdminPoints />;
  if (prm === 'cafe' || prm.startsWith('cafe?')) return <AdminCafe />;
  if (prm === 'print' || prm.startsWith('print?')) return <AdminPrint />;
  if (prm === 'clubs') return <AdminClubs />;
  if (prm === 'feeds') return <AdminFeeds />;
  if (prm === 'content' || prm.startsWith('content/') || prm.startsWith('content?')) return <AdminContent prm={prm} />;
  return <NotFound />;
}

export function Screen({ v }: { v: string }) {
  const [name, prm] = parseView(v);
  switch (name) {
    case 'search': return <Search />;
    // screens that are tabs of one menu entry (lib/pages.ts): «Оқу құралдары», «Бағалар» + GPA, «Параметрлер» + privacy…
    case 'tools': case 'notes': case 'cards': case 'review': case 'materials': case 'exam': case 'docs': case 'certificates': case 'roadmap': case 'grades': case 'gpa': case 'applications': case 'alerts':
    case 'feedback': case 'surveys': case 'portfolio': case 'points': case 'settings': case 'privacy': case 'mine': case 'edit':
      return <TabbedPage name={name} />;
    case 'notif': return <Notifications />;
    case 'profile': return <Profile />;
    case 'services': return <Services />;
    case 'saved': return <Saved />;
    // the sections (/jobs, /internships, /events, /courses, /discounts), each with its own sub-tabs
    case 'opps': case 'bonus': { const sec = sectionOfView(name, prm) ?? 'jobs'; return <SectionScreen key={sec} section={sec} />; }
    case 'job': return <JobView id={prm} />;
    case 'opp': return <OppView id={prm} />;
    case 'event': return /^\d+$/.test(prm) ? <DbEventView id={prm} /> : <NotFound />;
    case 'ai': return <Ai />;
    case 'chat': return <Chat />;
    case 'resume': return <Resume />;
    case 'interview': return <Interview />;
    case 'plan': return <PlanView id={prm} />;
    case 'deck': return <DeckView id={prm} />;
    case 'read': return <Reader key={prm} id={prm} />;
    case 'study': return <Study />;
    case 'match': return <Match id={prm || undefined} />;
    case 'doc': return <DocView id={prm} />;
    case 'admission': return <Admission />;
    case 'map': return <MapView tab={prm === 'near' ? 'near' : 'campus'} />;
    case 'pay': return <Pay />;
    case 'useful': return <Useful />;
    case 'journey': return prm ? <GuideView key={prm} k={prm} /> : <TabbedPage name={name} />;
    case 'masters': return <Masters />;
    case 'grad-internships': return <GradInternships />;
    case 'prep': return <PrepScreen key={prm} k={prm} />;
    case 'docguide': return <DocGuideScreen key={prm} type={prm} />;
    case 'admin': return <AdminLayout view={v}>{adminScreen(prm)}</AdminLayout>;
    case 'ambassador': return prm === 'mentors' ? <AmbassadorMentors /> : <Ambassador prm={prm} />;
    case 'mentors': return <Mentors prm={prm} />;
    case 'market': return <Market prm={prm} />;
    case 'organize': return <Organize prm={prm} />;
    case 'checkin': return <Checkin />;
    case 'certificate': return prm ? <CertificateView code={prm} /> : <NotFound />;
    case 'employer': return <EmployerCabinet prm={prm} />;
    case 'university': return <UniversityCabinet />;
    case 'announcements': return <Announcements />;
    case 'suggest': return <SuggestPage />;
    case 'suggestions': return <MySuggestionsPage />;
    case 'calendar': return <CalendarView />;
    case 'cafe': return <CafeScreen prm={prm} />;
    case 'print': return <PrintScreen prm={prm} />;
    case 'subjects': return <SubjectsScreen />;
    case 'focus': return <FocusScreen />;
    case 'timetable': return <TimetableScreen />;
    case 'wellbeing': return <WellbeingScreen />;
    case 'voice': return <VoiceStaff />;
    case 'lostfound': return <LostFoundScreen />;
    case 'qa': return <QAScreen />;
    case 'campus': return <CampusScreen />;
    case 'feed': return <SocialScreen />;
    case 'roommates': return <RoommatesScreen />;
    case 'clubs': return <ClubsScreen />;
    case 'club': return <ClubScreen />;
    case 'group': return <GroupScreen />;
    case 'booth': return <BoothScreen />;
    case 'v': return <CardCheckScreen />;
    // the tabs Оқу and Барлығы, the category pages Мүмкіндіктер and Кампус (lib/nav.ts)
    case 'foryou': return <FeedScreen />;
    case 'learn': return <LearnScreen />;
    case 'all': return <AllServices />;
    case 'opportunities': case 'campus-life': return <HubScreen key={name} hub={name} />;
    default: return <Home />;
  }
}
