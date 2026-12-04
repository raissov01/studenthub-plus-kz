'use client';
/* «Коворкингтер» in the admin area (/admin/coworking, FEATURE_COWORKING, admins only): spaces, seats with a live plan preview,
   QR rotation, today's bookings with cancel, and the printable A4 sheet of seat stickers (QR generated here, encodes the
   absolute address of the QR landing page, lib/coworking.ts seatUrl). API: lib/coworking-api.ts. */
import { useState, type ReactNode } from 'react';
import { createPortal } from 'react-dom';
import { useApp } from '@/components/app';
import { ConfirmSheet, Chip, Empty, Icon, Qr, SectionHead, Seg } from '@/components/ui';
import { AdminOnly, ErrorLine, errCode, errText, Feature, Loading, useLoad } from '@/components/views/common';
import { ApiError } from '@/lib/account';
import {
  adminBookingsPath, adminCancelBooking, adminCreateSeat, adminCreateSpace, adminDeleteSeat, adminDeleteSpace, adminRotateQr, adminSpacesPath,
  adminUpdateSeat, adminUpdateSpace, type AdminSeat, type AdminSpace, type Booking, type SeatInput, type SpaceInput,
} from '@/lib/coworking-api';
import { almatyDate, bookingSpaceName, hoursLabel, isActiveStatus, rangeLabel, seatUrl, spaceName } from '@/lib/coworking';

/* the two lines every sticker carries, whatever the interface language */
const SCAN_KK = 'Орын бос па? Сканерле';
const SCAN_RU = 'Свободно? Отсканируй';

export function AdminCoworking() {
  return <Feature name="coworking"><AdminOnly><AdminInner /></AdminOnly></Feature>;
}

type Tab = 'seats' | 'bookings' | 'qr';

function AdminInner() {
  const { tt, lang, toast, openSheet } = useApp();
  const q = useLoad<{ spaces: AdminSpace[] }>(adminSpacesPath());
  const [selId, setSelId] = useState<number | null>(null);
  const [tab, setTab] = useState<Tab>('seats');
  if (q.err && !q.data) return <ErrorLine err={q.err} />;
  if (!q.data) return <Loading />;
  const spaces = q.data.spaces;
  const sel = spaces.find(s => s.id === selId) ?? spaces[0] ?? null;
  const add = () => openSheet(<SpaceForm onDone={q.reload} />);
  const remove = (s: AdminSpace) => openSheet(
    <ConfirmSheet msg={tt(`«${spaceName(s, lang)}» коворкингін жоясыз ба? Брондары жоқ болса — орындарымен жойылады, брондары болса — тек өшіріледі (жасырылады). Белсенді брондаулар бас тартылады.`, `Удалить коворкинг «${spaceName(s, lang)}»? Если броней нет — он удалится вместе с местами, если есть — будет только выключен. Активные брони будут отменены.`)}
      yes={async () => {
        try { const r = await adminDeleteSpace(s.id, lang); toast((r.soft ? tt('Брондары бар: жойылмады, өшірілді (жасырылды).', 'Есть брони: не удалено, а выключено.') : tt('Жойылды', 'Удалено')) + cancelledNote(r.cancelled_bookings, tt)); setSelId(null); } catch (e) { toast(adminErr(e, tt)); }
        q.reload();
      }} />,
  );
  return (
    <div className="cw">
      <div className="cafe-staff-head">
        <h2>{tt('Коворкингтер', 'Коворкинги')}</h2>
        <button className="btn" type="button" id="cwAddSpace" onClick={add}><Icon n="plus" s={18} /> {tt('Коворкинг қосу', 'Добавить коворкинг')}</button>
      </div>
      {!spaces.length ? <Empty icon="users">{tt('Коворкингтер әлі жоқ. Алғашқысын қосыңыз.', 'Коворкингов пока нет. Добавьте первый.')}</Empty> : null}
      {spaces.length > 1 ? (
        <div className="chips wrap" role="group" aria-label={tt('Коворкинг таңдау', 'Выбор коворкинга')}>
          {spaces.map(s => <Chip key={s.id} pressed={s.id === sel?.id} onClick={() => setSelId(s.id)}>{spaceName(s, lang)}</Chip>)}
        </div>
      ) : null}
      {sel ? (
        <>
          <div className="card cw-admin-space" id="cwAdminSpace">
            <b className="row-title">{spaceName(sel, lang)}</b>
            <span className="small muted">{[sel.location, hoursLabel(sel.open_hour, sel.close_hour), sel.slug].filter(Boolean).join(' · ')}</span>
            <span className="badges">
              <span className={`badge ${sel.active ? 'b-ok' : 'b-line'}`}>{sel.active ? tt('Белсенді', 'Активен') : tt('Өшірулі', 'Выключен')}</span>
              <span className="badge b-line">{tt(`Орындар: ${sel.seats.length}`, `Мест: ${sel.seats.length}`)}</span>
            </span>
            <div className="btn-row">
              <button className="btn ghost" type="button" onClick={() => openSheet(<SpaceForm space={sel} onDone={q.reload} />)}>{tt('Өзгерту', 'Изменить')}</button>
              <button className="btn ghost danger" type="button" onClick={() => remove(sel)}>{tt('Жою', 'Удалить')}</button>
            </div>
          </div>
          <Seg filter label={tt('Бөлім', 'Раздел')} cur={tab} onPick={k => setTab(k as Tab)}
            items={[['seats', tt('Орындар', 'Места')], ['bookings', tt('Брондаулар', 'Брони')], ['qr', tt('QR парағы', 'QR-лист')]]} />
          {tab === 'seats' ? <SeatsPanel space={sel} onChanged={q.reload} /> : null}
          {tab === 'bookings' ? <BookingsPanel key={sel.id} space={sel} /> : null}
          {tab === 'qr' ? <QrPanel space={sel} /> : null}
        </>
      ) : null}
    </div>
  );
}

/* ---------- forms ---------- */
/** an admin call's failure in words: the field of an invalid input, the taken slug or label, a seat with future bookings */
function adminErr(e: unknown, tt: (kk: string, ru: string) => string): string {
  const code = errCode(e);
  if (code === 'slug_taken') return tt('Бұл сілтеме атауы бос емес.', 'Этот адрес уже занят.');
  if (code === 'label_taken') return tt('Бұл белгі осы коворкингте бар.', 'Такая метка в этом коворкинге уже есть.');
  if (code === 'seat_has_bookings') return tt('Болашақта 2 адамдық брондау бар: сыйымдылықты 1-ге түсіру мүмкін емес.', 'Есть будущая бронь на двоих: нельзя снизить вместимость до 1.');
  if (code === 'invalid_input') {
    const field = e instanceof ApiError && typeof e.detail.field === 'string' ? e.detail.field : '';
    return field ? `${field}: ${errText(e)}` : errText(e);
  }
  return errText(e);
}
/** «n active bookings were cancelled» after an action that switched something off */
const cancelledNote = (n: number | undefined, tt: (kk: string, ru: string) => string) =>
  n ? ' ' + tt(`Бас тартылған белсенді брондау: ${n}.`, `Отменено активных броней: ${n}.`) : '';
const WARN_CANCEL = ['Белсенді брондаулар бас тартылады: студенттер брондарынан айырылады.', 'Активные брони будут отменены: студенты потеряют свои места.'] as const;
const num = (v: string) => (v.trim() === '' ? NaN : Number(v));

function Field({ id, label, children }: { id: string; label: string; children: ReactNode }) {
  return <div className="field"><label htmlFor={id}>{label}</label>{children}</div>;
}

function SpaceForm({ space, onDone }: { space?: AdminSpace; onDone: () => void }) {
  const { tt, lang, toast, closeSheet } = useApp();
  const [f, setF] = useState({
    slug: space?.slug ?? '', name_kk: space?.name_kk ?? '', name_ru: space?.name_ru ?? '', name_en: space?.name_en ?? '', location: space?.location ?? '',
    open_hour: String(space?.open_hour ?? 9), close_hour: String(space?.close_hour ?? 21), layout_w: String(space?.layout_w ?? 1000), layout_h: String(space?.layout_h ?? 600),
    active: space?.active ?? true,
  });
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState('');
  const set = (k: keyof typeof f, v: string | boolean) => setF({ ...f, [k]: v });
  const open = num(f.open_hour), close = num(f.close_hour), lw = num(f.layout_w), lh = num(f.layout_h);
  const len = (v: string) => v.trim().length;
  const ok = /^[a-z0-9][a-z0-9-]{1,47}$/.test(f.slug) && len(f.name_kk) >= 2 && len(f.name_kk) <= 120 && len(f.name_ru) >= 2 && len(f.name_ru) <= 120
    && (len(f.name_en) === 0 || len(f.name_en) >= 2) && Number.isInteger(open) && Number.isInteger(close)
    && open >= 0 && close <= 24 && open < close && lw >= 100 && lw <= 5000 && lh >= 100 && lh <= 5000;
  const submit = async () => {
    setBusy(true); setErr('');
    const body: SpaceInput = {
      slug: f.slug.trim(), name_kk: f.name_kk.trim(), name_ru: f.name_ru.trim(), name_en: f.name_en.trim(), location: f.location.trim(),
      open_hour: open, close_hour: close, layout_w: lw, layout_h: lh, active: f.active,
    };
    try {
      const r = space ? await adminUpdateSpace(space.id, body, lang) : await adminCreateSpace(body, lang);
      closeSheet(); toast(tt('Сақталды', 'Сохранено') + cancelledNote((r as { cancelled_bookings?: number }).cancelled_bookings, tt)); onDone();
    } catch (e) { setErr(adminErr(e, tt)); } finally { setBusy(false); }
  };
  return (
    <form className="form" onSubmit={e => { e.preventDefault(); if (ok && !busy) void submit(); }}>
      <h2>{space ? tt('Коворкингті өзгерту', 'Изменить коворкинг') : tt('Коворкинг қосу', 'Добавить коворкинг')}</h2>
      <Field id="cwSlug" label={tt('Сілтеме атауы (латынша, мысалы main-hall)', 'Адрес (латиницей, например main-hall)')}>
        <input className="input" id="cwSlug" maxLength={60} value={f.slug} onChange={e => set('slug', e.target.value.toLowerCase())} required /></Field>
      <Field id="cwNameKk" label={tt('Атауы (қазақша)', 'Название (на казахском)')}><input className="input" id="cwNameKk" maxLength={120} value={f.name_kk} onChange={e => set('name_kk', e.target.value)} required /></Field>
      <Field id="cwNameRu" label={tt('Атауы (орысша)', 'Название (на русском)')}><input className="input" id="cwNameRu" maxLength={120} value={f.name_ru} onChange={e => set('name_ru', e.target.value)} required /></Field>
      <Field id="cwNameEn" label={tt('Атауы (ағылшынша)', 'Название (на английском)')}><input className="input" id="cwNameEn" maxLength={120} value={f.name_en} onChange={e => set('name_en', e.target.value)} /></Field>
      <Field id="cwLoc" label={tt('Орналасқан жері', 'Где находится')}><input className="input" id="cwLoc" maxLength={160} value={f.location} onChange={e => set('location', e.target.value)} /></Field>
      <div className="cw-grid2">
        <Field id="cwOpen" label={tt('Ашылу сағаты (0–23)', 'Открытие, час (0–23)')}><input className="input" id="cwOpen" inputMode="numeric" value={f.open_hour} onChange={e => set('open_hour', e.target.value.replace(/\D/g, ''))} /></Field>
        <Field id="cwClose" label={tt('Жабылу сағаты (1–24)', 'Закрытие, час (1–24)')}><input className="input" id="cwClose" inputMode="numeric" value={f.close_hour} onChange={e => set('close_hour', e.target.value.replace(/\D/g, ''))} /></Field>
        <Field id="cwLw" label={tt('Жоспар ені', 'Ширина плана')}><input className="input" id="cwLw" type="number" min="100" max="5000" step="1" value={f.layout_w} onChange={e => set('layout_w', e.target.value)} /></Field>
        <Field id="cwLh" label={tt('Жоспар биіктігі', 'Высота плана')}><input className="input" id="cwLh" type="number" min="100" max="5000" step="1" value={f.layout_h} onChange={e => set('layout_h', e.target.value)} /></Field>
      </div>
      <label className="check"><input type="checkbox" checked={f.active} onChange={e => set('active', e.target.checked)} /><span className="small">{tt('Студенттерге көрсету', 'Показывать студентам')}</span></label>
      {space && ((space.active && !f.active) || open !== space.open_hour || close !== space.close_hour) ? <p className="small urgent" id="cwCancelWarn" role="status">{tt(...WARN_CANCEL)}</p> : null}
      <ErrorLine err={err} />
      <div className="btn-row">
        <button className="btn ghost" type="button" onClick={closeSheet}>{tt('Бас тарту', 'Отмена')}</button>
        <button className="btn" type="submit" disabled={!ok || busy}>{tt('Сақтау', 'Сохранить')}</button>
      </div>
    </form>
  );
}

/** the plan as the admin edits it: the space's layout, the other seats muted, the edited one marked */
function PlanPreview({ w, h, seats, mark }: { w: number; h: number; seats: { label: string; x: number; y: number; w: number; h: number; capacity?: number; active?: boolean }[]; mark?: number }) {
  const { tt } = useApp();
  if (!(w > 0 && h > 0)) return null;
  const dims = seats.map(s => Math.min(s.w, s.h)).filter(v => v > 0);
  const u = dims.length ? Math.min(...dims) / 6 : w / 40;
  return (
    <svg className="cw-prev" viewBox={`0 0 ${w} ${h}`} role="img" aria-label={tt('Жоспардың алдын ала көрінісі', 'Предпросмотр плана')}>
      <rect x="0" y="0" width={w} height={h} className="cw-room" />
      {seats.map((s, i) => {
        const on = i === mark;
        const fs = Math.min(s.h * 0.42, (s.w * 0.86) / (Math.max(s.label.length, 2) * 0.62));
        return (
          <g key={i}>
            <rect x={s.x} y={s.y} width={s.w} height={s.h} rx={u} className={`cw-r ${on ? 'cw-mine' : s.active === false ? 'cw-none' : 'cw-free'}`} />
            <text x={s.x + s.w / 2} y={s.y + s.h / 2} fontSize={fs} textAnchor="middle" dominantBaseline="central" className="cw-t cw-t-free">{s.label}</text>
          </g>
        );
      })}
    </svg>
  );
}

function SeatForm({ space, seat, onDone }: { space: AdminSpace; seat?: AdminSeat; onDone: () => void }) {
  const { tt, lang, toast, closeSheet } = useApp();
  const [f, setF] = useState({
    label: seat?.label ?? '', capacity: String(seat?.capacity ?? 1), has_socket: seat?.has_socket ?? false, active: seat?.active ?? true,
    x: String(seat?.x ?? 40), y: String(seat?.y ?? 40), w: String(seat?.w ?? 60), h: String(seat?.h ?? 60),
  });
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState('');
  const set = (k: keyof typeof f, v: string | boolean) => setF({ ...f, [k]: v });
  const x = num(f.x), y = num(f.y), w = num(f.w), h = num(f.h);
  const whole = [x, y, w, h].every(Number.isInteger);
  const inside = whole && x >= 0 && y >= 0 && w >= 1 && h >= 1 && x + w <= space.layout_w && y + h <= space.layout_h;
  const ok = f.label.trim().length > 0 && f.label.trim().length <= 20 && inside;
  const others = space.seats.filter(s => s.id !== seat?.id);
  const preview = [...others.map(s => ({ ...s })), { label: f.label || '?', x: Number.isFinite(x) ? x : 0, y: Number.isFinite(y) ? y : 0, w: Number.isFinite(w) ? w : 0, h: Number.isFinite(h) ? h : 0 }];
  const submit = async () => {
    setBusy(true); setErr('');
    const body: SeatInput = { label: f.label.trim(), capacity: f.capacity === '2' ? 2 : 1, x, y, w, h, has_socket: f.has_socket, active: f.active };
    try {
      const r = seat ? await adminUpdateSeat(seat.id, body, lang) : await adminCreateSeat(space.id, body, lang);
      closeSheet(); toast(tt('Сақталды', 'Сохранено') + cancelledNote((r as { cancelled_bookings?: number }).cancelled_bookings, tt)); onDone();
    } catch (e) { setErr(adminErr(e, tt)); } finally { setBusy(false); }
  };
  return (
    <form className="form" onSubmit={e => { e.preventDefault(); if (ok && !busy) void submit(); }}>
      <h2>{seat ? tt('Орынды өзгерту', 'Изменить место') : tt('Орын қосу', 'Добавить место')}</h2>
      <PlanPreview w={space.layout_w} h={space.layout_h} seats={preview} mark={preview.length - 1} />
      <div className="cw-grid2">
        <Field id="cwSeatLabel" label={tt('Белгісі (мысалы A1)', 'Метка (например A1)')}><input className="input" id="cwSeatLabel" maxLength={20} value={f.label} onChange={e => set('label', e.target.value)} required /></Field>
        <Field id="cwSeatCap" label={tt('Сыйымдылығы', 'Вместимость')}>
          <select className="input" id="cwSeatCap" value={f.capacity} onChange={e => set('capacity', e.target.value)}>
            <option value="1">{tt('1 адам', '1 человек')}</option><option value="2">{tt('2 адам (үстел)', '2 человека (стол)')}</option>
          </select></Field>
        <Field id="cwSeatX" label="x"><input className="input" id="cwSeatX" type="number" min="0" step="1" value={f.x} onChange={e => set('x', e.target.value)} /></Field>
        <Field id="cwSeatY" label="y"><input className="input" id="cwSeatY" type="number" min="0" step="1" value={f.y} onChange={e => set('y', e.target.value)} /></Field>
        <Field id="cwSeatW" label={tt('Ені (w)', 'Ширина (w)')}><input className="input" id="cwSeatW" type="number" min="1" step="1" value={f.w} onChange={e => set('w', e.target.value)} /></Field>
        <Field id="cwSeatH" label={tt('Биіктігі (h)', 'Высота (h)')}><input className="input" id="cwSeatH" type="number" min="1" step="1" value={f.h} onChange={e => set('h', e.target.value)} /></Field>
      </div>
      {!inside ? <p className="small urgent" role="alert">{tt(`Орын жоспар шегінде болуы керек: ${space.layout_w} × ${space.layout_h}. x, y, w, h — бүтін сандар.`, `Место должно помещаться в план: ${space.layout_w} × ${space.layout_h}. x, y, w, h — целые числа.`)}</p> : null}
      {seat && seat.active && !f.active ? <p className="small urgent" id="cwCancelWarn" role="status">{tt(...WARN_CANCEL)}</p> : null}
      <label className="check"><input type="checkbox" checked={f.has_socket} onChange={e => set('has_socket', e.target.checked)} /><span className="small">{tt('Розетка бар', 'Есть розетка')}</span></label>
      <label className="check"><input type="checkbox" checked={f.active} onChange={e => set('active', e.target.checked)} /><span className="small">{tt('Брондауға ашық', 'Доступно для брони')}</span></label>
      <ErrorLine err={err} />
      <div className="btn-row">
        <button className="btn ghost" type="button" onClick={closeSheet}>{tt('Бас тарту', 'Отмена')}</button>
        <button className="btn" type="submit" disabled={!ok || busy}>{tt('Сақтау', 'Сохранить')}</button>
      </div>
    </form>
  );
}

/* ---------- seats ---------- */
function SeatsPanel({ space, onChanged }: { space: AdminSpace; onChanged: () => void }) {
  const { tt, lang, toast, openSheet } = useApp();
  const run = async (fn: () => Promise<unknown>, ok: string) => {
    try { const r = await fn(); toast(ok + cancelledNote((r as { cancelled_bookings?: number } | undefined)?.cancelled_bookings, tt)); } catch (e) { toast(adminErr(e, tt)); }
    onChanged();
  };
  return (
    <section className="section" aria-label={tt('Орындар', 'Места')}>
      <SectionHead title={tt('Орындар', 'Места')} more={<button className="btn" type="button" id="cwAddSeat" onClick={() => openSheet(<SeatForm space={space} onDone={onChanged} />)}><Icon n="plus" s={18} /> {tt('Орын қосу', 'Добавить место')}</button>} />
      <PlanPreview w={space.layout_w} h={space.layout_h} seats={space.seats} />
      {space.seats.length ? (
        <div className="list" id="cwAdminSeats">
          {space.seats.map(s => (
            <div className="card cw-admin-seat" key={s.id}>
              <div className="cw-booking-top">
                <b className="row-title">{s.label}</b>
                <span className={`badge ${s.active ? 'b-ok' : 'b-line'}`}>{s.active ? tt('Белсенді', 'Активно') : tt('Өшірулі', 'Выключено')}</span>
              </div>
              <span className="small muted num">{s.capacity === 2 ? tt('2 адамдық', 'На двоих') : tt('1 адамдық', 'На одного')}{s.has_socket ? ` · ${tt('розетка', 'розетка')}` : ''} · x {s.x}, y {s.y}, {s.w} × {s.h}</span>
              <div className="btn-row">
                <button className="btn ghost" type="button" onClick={() => openSheet(<SeatForm space={space} seat={s} onDone={onChanged} />)}>{tt('Өзгерту', 'Изменить')}</button>
                <button className="btn ghost" type="button" onClick={() => openSheet(
                  <ConfirmSheet msg={tt('QR кодты жаңартасыз ба? Ескі стикер істемей қалады, жаңасын басып шығарып жабыстырыңыз. Осы орындағы әлі расталмаған брондар болдырылады.', 'Обновить QR-код? Старая наклейка перестанет работать, распечатайте и наклейте новую. Неподтверждённые брони этого места будут отменены.')}
                    yesLabel={tt('Иә, жаңарту', 'Да, обновить')} yes={() => { void run(() => adminRotateQr(s.id, lang), tt('QR жаңартылды', 'QR обновлён')); }} />,
                )}>{tt('QR жаңарту', 'Обновить QR')}</button>
                <button className="btn ghost danger" type="button" onClick={() => openSheet(
                  <ConfirmSheet msg={tt(`${s.label} орнын жоясыз ба? Брондары жоқ болса — жойылады, брондары болса — тек өшіріледі. Белсенді брондаулар бас тартылады.`, `Удалить место ${s.label}? Если броней нет — оно удалится, если есть — будет только выключено. Активные брони будут отменены.`)} yes={() => { void (async () => {
                    try { const r = await adminDeleteSeat(s.id, lang); toast((r.soft ? tt('Брондары бар: орын жойылмады, өшірілді.', 'Есть брони: место не удалено, а выключено.') : tt('Жойылды', 'Удалено')) + cancelledNote(r.cancelled_bookings, tt)); } catch (e) { toast(adminErr(e, tt)); }
                    onChanged();
                  })(); }} />,
                )}>{tt('Жою', 'Удалить')}</button>
              </div>
            </div>
          ))}
        </div>
      ) : <Empty icon="users">{tt('Бұл коворкингте орын жоқ.', 'В этом коворкинге нет мест.')}</Empty>}
    </section>
  );
}

/* ---------- bookings ---------- */
function BookingsPanel({ space }: { space: AdminSpace }) {
  const { tt, lang, toast, openSheet } = useApp();
  const [date, setDate] = useState(() => almatyDate(Date.now()));
  const q = useLoad<{ bookings: Booking[] }>(adminBookingsPath(space.id, date));
  const cancel = async (b: Booking) => {
    try { await adminCancelBooking(b.id, lang); toast(tt('Брондаудан бас тартылды', 'Бронь отменена')); } catch (e) { toast(adminErr(e, tt)); }
    q.reload();
  };
  const statusText = (b: Booking) => b.status === 'booked' ? tt('Брондалған', 'Забронировано') : b.status === 'checked_in' ? tt('Келді', 'Пришёл') : b.status === 'cancelled' ? tt('Бас тартылған', 'Отменено') : tt('Келмеді', 'Не пришёл');
  return (
    <section className="section" aria-label={tt('Брондаулар', 'Брони')}>
      <Field id="cwBookDate" label={tt('Күні', 'Дата')}><input className="input" id="cwBookDate" type="date" value={date} onChange={e => e.target.value && setDate(e.target.value)} /></Field>
      {q.err && !q.data ? <ErrorLine err={q.err} /> : !q.data ? <Loading /> : q.data.bookings.length ? (
        <div className="list" id="cwAdminBookings">
          {q.data.bookings.map(b => (
            <div className="card cw-booking" key={b.id}>
              <div className="cw-booking-top"><b className="row-title">{bookingSpaceName(b, lang)}, {b.seat_label}</b><span className="badge b-line">{statusText(b)}</span></div>
              <span className="small num">{rangeLabel(b.starts_at, b.ends_at)}{b.party_size === 2 ? ` · ${tt('2 адам', '2 человека')}` : ''}{b.user ? ` · ${[b.user.name, b.user.username ? '@' + b.user.username : ''].filter(Boolean).join(' ')}` : ''}</span>
              {isActiveStatus(b) ? <button className="btn ghost" type="button" onClick={() => openSheet(
                <ConfirmSheet msg={tt(`${b.seat_label} орнының брондауынан бас тартасыз ба?`, `Отменить бронь места ${b.seat_label}?`)} yesLabel={tt('Иә, бас тарту', 'Да, отменить')} yes={() => { void cancel(b); }} />,
              )}>{tt('Брондаудан бас тарту', 'Отменить бронь')}</button> : null}
            </div>
          ))}
        </div>
      ) : <p className="small muted">{tt('Бұл күні брондау жоқ.', 'В этот день броней нет.')}</p>}
    </section>
  );
}

/* ---------- printable QR sheet ---------- */
function StickerCard({ s, space, origin }: { s: AdminSeat; space: AdminSpace; origin: string }) {
  const { lang } = useApp();
  return (
    <div className="cw-pcard">
      <span className="cw-pcard-space">{spaceName(space, lang)}</span>
      <span className="cw-pcard-label">{s.label}</span>
      <Qr text={seatUrl(origin, s.qr_token)} />
      <span className="cw-pcard-scan">{SCAN_KK}</span>
      <span className="cw-pcard-scan">{SCAN_RU}</span>
    </div>
  );
}

function QrPanel({ space }: { space: AdminSpace }) {
  const { tt } = useApp();
  const seats = space.seats.filter(s => s.active);
  const origin = typeof window === 'undefined' ? '' : window.location.origin;
  return (
    <section className="section" aria-label={tt('QR парағы', 'QR-лист')}>
      <SectionHead title={tt('QR стикерлер парағы', 'Лист QR-наклеек')} />
      <p className="small muted">{tt('Әр орынға бір карточка: QR-ды сканерлегенде орынның күйі көрінеді, кіру қажет емес. A4 форматында басып шығарыңыз.', 'Одна карточка на место: по QR видно состояние места, вход не нужен. Печатайте на A4.')}</p>
      {seats.length ? (
        <>
          <button className="btn" type="button" id="cwPrint" onClick={() => window.print()}><Icon n="printer" s={18} /> {tt('Басып шығару', 'Распечатать')}</button>
          <div className="cw-pgrid cw-pgrid-screen" id="cwQrPreview">{seats.map(s => <StickerCard key={s.id} s={s} space={space} origin={origin} />)}</div>
          {createPortal(<div className="cw-print-root" id="cwPrintRoot"><div className="cw-pgrid">{seats.map(s => <StickerCard key={s.id} s={s} space={space} origin={origin} />)}</div></div>, document.body)}
        </>
      ) : <Empty icon="qr">{tt('Басып шығаратын белсенді орын жоқ.', 'Нет активных мест для печати.')}</Empty>}
    </section>
  );
}
