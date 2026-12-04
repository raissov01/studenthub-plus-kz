# Coworking API (FEATURE_COWORKING)

Сервер: `backend/internal/coworking`, миграция `backend/migrations/20261210000100_coworking.sql`, ережелер:
[../COWORKING.md](../COWORKING.md).

## Жалпы

- Барлық жол `FEATURE_COWORKING=true` кезінде ғана; өшік болса кез келгені `404 {"error":{"code":"not_found"}}`.
- Кіру: `sh_session` cookie не `Authorization: Bearer`. «auth optional» жолдар cookie болса оны оқиды, болмаса анонимді жауап береді.
- Жазу (POST/PUT/DELETE): `auth.Write` — `Origin` `ALLOWED_HOSTS`-та (`403 bad_origin`), `RATE_WRITE_PER_MIN`
  (`429 rate_limited`, `Retry-After`). Студенттің брондау / болдыру / растауына қосымша `COWORKING_WRITES_PER_HOUR`
  (әдепкі 30), QR бетіне `COWORKING_QR_PER_MIN` бір IP-ге (әдепкі 60) — асса `429 rate_limited`.
- Қате пішіні: `{"error":{"code":"<code>","message":"<kk|ru>"}}`; әкімші валидациясында қосымша `"field"`.
- Уақыт — RFC 3339, Алматы ығысуымен, толық секунд: `"2026-12-10T10:00:00+05:00"`. Күн — `YYYY-MM-DD`.
- Жалпы қателер: `400 bad_request` (JSON оқылмады не өріс типі қате, мыс. `hours: 1.5`), `401 unauthorized`,
  `403 consent_required` (брондау, келісім жоқ), `403 forbidden` (әкімші емес), `500 internal`.

### Booking объектісі

```json
{
  "id": 12, "seat_id": 31, "seat_label": "A1",
  "space_slug": "lib-2", "space_name_kk": "…", "space_name_ru": "…", "space_name_en": null,
  "starts_at": "2026-12-10T10:00:00+05:00", "ends_at": "2026-12-10T11:00:00+05:00",
  "party_size": 1,
  "status": "booked",
  "checkin_deadline": "2026-12-10T10:15:00+05:00",
  "checked_in_at": null
}
```

`status`: `booked` | `checked_in` | `cancelled` | `no_show`. Бұл «қазіргі» мән: растау мерзімі (не бронь соңы) өткен
`booked` бронь `no_show` болып қайтады, кестеде әлі жаңармаса да.

### Busy объектісі

```json
{"starts_at": "…", "ends_at": "…", "state": "booked", "mine": false}
```

Тек орынды ұстайтын броньдар: `checked_in`, не растау мерзімі өтпеген `booked`. Брондаушы туралы ешқандай дерек жоқ;
`mine: true` тек кірген қолданушының өз броньында. `starts_at` бойынша сұрыпталған.

## Студент / жария

### 1. `GET /api/coworking/spaces` — жария

```json
{"now": "2026-12-10T09:30:00+05:00",
 "spaces": [{"id":7,"slug":"lib-2","name_kk":"…","name_ru":"…","name_en":null,"location":"…",
  "open_hour":9,"close_hour":20,"seats_total":12,"seats_free_now":9}]}
```

Тек белсенді коворкингтер (`name_kk` бойынша). `seats_total` — белсенді орындар; `seats_free_now` — қазір ешбір бронь
ұстамаған белсенді орындар, коворкинг жабық болса `0`. `now` — сервер сағаты (құрылғы сағатына сенбеу үшін).

### 2. `GET /api/coworking/spaces/{slug}?date=YYYY-MM-DD` — жария, auth optional

`date` міндетті емес: жіберілмесе — **сервердің** бүгінгі Алматы күні, жауаптағы `date` соны көрсетеді (алғашқы ашылуда
құрылғыдан алынған күнді жібермеңіз); рұқсат: бүгін − 7 күн … бүгін + 6 күн, әйтпесе не пішіні қате болса `400 bad_request`.
Белгісіз не белсенді емес slug → `404 not_found`.

```json
{
  "space": {"id":7,"slug":"lib-2","name_kk":"…","name_ru":"…","name_en":null,"location":"…","open_hour":9,"close_hour":20,
            "seats_total":12,"seats_free_now":9,"layout_w":1000,"layout_h":600},
  "date": "2026-12-10",
  "now": "2026-12-10T09:30:00+05:00",
  "seats": [{"id":31,"label":"A1","capacity":1,"x":40,"y":40,"w":60,"h":60,"has_socket":true,
             "busy":[{"starts_at":"…","ends_at":"…","state":"booked","mine":false}]}]
}
```

`seats_free_now` әрқашан қазіргі сәт туралы (`date` қандай болса да). Тек белсенді орындар, `id` бойынша.

### 3. `POST /api/coworking/bookings` — кірген, келісім берген

```json
{"seat_id": 31, "starts_at": "2026-12-10T10:00:00+05:00", "hours": 1, "party_size": 1}
```

→ `201 {"booking": <Booking>}`. `starts_at` кез келген RFC 3339 ығысуымен келуі мүмкін (`…T05:00:00Z` = 10:00 Алматы),
бірақ Алматы бойынша толық сағат болуы керек. `party_size` жіберілмесе — 1.

| Код | Қашан |
|---|---|
| `404 seat_not_found` | орын жоқ, не орын / коворкинг белсенді емес |
| `422 invalid_time` | толық сағат емес, `hours` 1/2 емес, жұмыс уақытынан тыс, бірінші сағаты өтіп кеткен, бүгіннен бұрын не 6 күннен әрі, RFC 3339 емес |
| `422 invalid_party` | `party_size` < 1 не > `capacity` |
| `409 no_show_limit` | сол Алматы күні келмеген (`no_show`) броньыңыз бар |
| `409 daily_limit` | сол күні белсенді броньыңыз бар, не сол күнге 3 бронь жасалып қойған (кез келген мәртебе; әкімші болдырғандары саналмайды) |
| `409 seat_taken` | уақыт басқа белсенді броньмен қиылысады (сирек дерекқор deadlock-ы бір қайталаудан соң да болса — осы код) |

Тексеру реті: `seat_not_found` → `invalid_time` → `invalid_party` → `no_show_limit` → `daily_limit` → `seat_taken`.

### 4. `GET /api/coworking/bookings/mine` — кірген

`{"now": "<RFC3339>", "bookings": [<Booking>…]}`: алдымен белсенділер (`starts_at` өсу ретімен; `ends_at` келмеген және `checked_in` не
мерзімі өтпеген `booked`), сосын соңғы 10 өткен/болдырылған/келмеген (`starts_at` кему ретімен).

### 5. `DELETE /api/coworking/bookings/{id}` — кірген, иесі

→ `200 {"booking": <Booking>}` (`status: "cancelled"`). Басқаның броньы не жоқ id → `404 not_found`.
Мәртебе `booked`/`checked_in` емес, келмеу, не `ends_at` өтіп кеткен → `409 not_cancellable`.

### 6. `GET /api/coworking/seat/{qr_token}` — жария, auth optional

```json
{
  "seat": {"id":31,"label":"A1","capacity":1,"has_socket":true},
  "space": {"slug":"lib-2","name_kk":"…","name_ru":"…","name_en":null,"location":"…","open_hour":9,"close_hour":20},
  "now": "2026-12-10T13:05:00+05:00",
  "state": "booked",
  "free_until": null,
  "busy_until": "2026-12-10T16:00:00+05:00",
  "busy": [<Busy>…],
  "my_booking": null,
  "can_check_in": false
}
```

- `state` — қазір: `closed` (жұмыс уақытынан тыс), `occupied` (расталған бронь жүріп жатыр), `booked` (расталмаған бронь
  қазіргі сәтті қамтиды), әйтпесе `free`.
- `free_until` — тек `free` кезде: бүгінгі келесі броньның басы не жабылу уақыты; басқа кезде `null`.
- `busy_until` — тек `booked`/`occupied` кезде: қазіргі броньның соңы, артынша тұрған броньдармен (соңы = келесінің басы) жалғасқан; басқа кезде `null`.
- `busy` — бүгінгі ұстайтын броньдар (2-тармақтағы пішін).
- `my_booking` — кірген қолданушының осы орындағы бүгінгі белсенді броньы, әйтпесе `null`; `can_check_in` — ол `booked`
  және растау терезесі ашық (`starts_at − 10 мин` … `checkin_deadline`).
- Белгісіз, пішіні қате (`^[A-Za-z0-9_-]{22,64}$` емес), ауыстырылған token, не белсенді емес орын / коворкинг → `404 seat_not_found`.

### 7. `POST /api/coworking/seat/{qr_token}/check-in` — кірген

→ `200 {"booking": <Booking>}` (`status: "checked_in"`). Қайта сканерлеу сол расталған броньды қайтарады (200).

| Код | Қашан |
|---|---|
| `404 no_booking` | осы орында бүгін броньыңыз жоқ (не token белгісіз / белсенді емес) |
| `409 too_early` | `starts_at − 10 мин`-нан ерте |
| `409 expired` | `checkin_deadline` өтіп кеткен (бронь `no_show` болады) |

## Әкімші (`admin` рөлі; басқа рөл → `403 forbidden`)

Валидация қатесі: `400 {"error":{"code":"invalid_input","field":"<өріс>","message":"…"}}`.

| Жол | Дене / параметр | Жауап |
|---|---|---|
| `GET /api/admin/coworking/spaces` | | `{"spaces":[AdminSpace]}` — бәрі, белсенді еместер де, орындарымен (`qr_token` бар) |
| `POST /api/admin/coworking/spaces` | `slug`, `name_kk`, `name_ru`, `open_hour`, `close_hour` міндетті; `name_en`, `location`, `layout_w`, `layout_h`, `active` | `201 {"space":AdminSpace}`; `409 slug_taken` |
| `PUT /api/admin/coworking/spaces/{id}` | жіберілген өрістер ғана өзгереді; `name_en: ""` тазалайды | `{"space":AdminSpace,"cancelled_bookings":n}`; `404 not_found`, `409 slug_taken` |
| `DELETE /api/admin/coworking/spaces/{id}` | | `{"ok":true,"soft":bool,"cancelled_bookings":n}` — брондары болса `active=false`, әйтпесе өшеді (орындарымен) |
| `POST /api/admin/coworking/spaces/{id}/seats` | `label`, `capacity`, `x`, `y`, `w`, `h` міндетті; `has_socket`, `active` | `201 {"seat":AdminSeat}`; `404 not_found`, `409 label_taken` |
| `PUT /api/admin/coworking/seats/{id}` | жіберілген өрістер ғана | `{"seat":AdminSeat,"cancelled_bookings":n}`; `409 label_taken`; `capacity: 1` болашақтағы 2 адамдық бронь бар кезде → `409 seat_has_bookings` |
| `DELETE /api/admin/coworking/seats/{id}` | | `{"ok":true,"soft":bool,"cancelled_bookings":n}` — брондары болса `active=false` |
| `POST /api/admin/coworking/seats/{id}/rotate-qr` | | `{"qr_token":"…","seat":AdminSeat,"cancelled_bookings":n}` — ескі token бірден жарамсыз; аяқталмаған расталмаған броньдар болдырылады, `checked_in` қалады |
| `GET /api/admin/coworking/bookings?space_id=&date=` | `space_id` міндетті; `date` әдепкі бүгін (± 1 жыл) | `{"date":"…","bookings":[AdminBooking]}` — сол күннің барлық броньы, кез келген мәртебе |
| `POST /api/admin/coworking/bookings/{id}/cancel` | | `{"booking":<Booking>}`; `404 not_found`, `409 not_cancellable`; `audit_log` |

`cancelled_bookings` — сол транзакцияда болдырылған аяқталмаған белсенді броньдар саны (жоқ болса `0`): орын не
коворкинг `active:false` болғанда не soft-өшірілгенде — бәрі; `rotate-qr` кезінде — орынның расталмаған (`booked`) броньдары; `open_hour`/`close_hour` өзгергенде — жаңа уақытқа
(өз күнінің `open..close` аралығына) сыймайтындары. Әрқайсысына `audit_log` `coworking_booking_cancel` (`reason`:
`seat_inactive`, `seat_deleted`, `space_inactive`, `space_deleted`, `hours_changed`, `qr_rotated`). Мұндай броньдар
(және `POST /bookings/{id}/cancel`) әкімші болдырған деп белгіленеді, студенттің күніне 3 брондау санына кірмейді;
студентке тек `status: "cancelled"` көрінеді. Студентке хабарлама жіберілмейді.

Шектеулер: `slug` `^[a-z0-9][a-z0-9-]{1,47}$`; `name_kk`/`name_ru` 2..120, `name_en` бос не 2..120; `location` ≤ 200;
`open_hour` 0..23, `close_hour` 1..24, `open_hour < close_hour`; `layout_w`/`layout_h` 100..5000 (әдепкі 1000×600);
`label` 1..20; `capacity` 1|2; `w` 1..`layout_w`, `h` 1..`layout_h`, `x ≥ 0`, `y ≥ 0`, `x+w ≤ layout_w`, `y+h ≤ layout_h`.
Басқару таңбалары бар мәтін қабылданбайды. Коворкинг сызбасын кішірейту бар орындарды қайта тексермейді.

```json
// AdminSpace
{"id":7,"slug":"lib-2","name_kk":"…","name_ru":"…","name_en":null,"location":"…","open_hour":9,"close_hour":20,
 "layout_w":1000,"layout_h":600,"active":true,"created_at":"…","seats":[AdminSeat]}
// AdminSeat
{"id":31,"space_id":7,"label":"A1","capacity":1,"x":40,"y":40,"w":60,"h":60,"has_socket":true,"qr_token":"…","active":true}
// AdminBooking = Booking + 
{"user":{"id":5,"name":"…","username":"…"},"created_at":"…","cancelled_at":null}
```
