-- Saved searches with new-match alerts (internal/alerts, FEATURE_ALERTS, docs/ALERTS.md) and
-- document (справка) requests with status (internal/docreq, FEATURE_DOCREQ, docs/DOCREQ.md).
-- All additive: new tables only, nothing existing changes.
--
-- * saved_searches: a student's search (query + filters), at most 10 per user (checked in the API).
-- * content_first_seen: when the daily alert run first saw each /api/content item ("jobs:b2b-3"), so
--   «new» means new since the search was saved. Server-only.
-- * saved_search_hits: an item already alerted to a student (one alert per item per student). Server-only
--   writes; the student reads own rows.
-- * saved_search_digests: the Almaty day a student's alert digest went out (one per day). Server-only.
-- * doc_types: a university's list of documents students may request (admin / that university's staff
--   edit it); when a university has no rows the API offers the built-in list.
-- * doc_requests: one request; status requested → in_progress → ready → collected, or rejected /
--   cancelled. doc_request_events is its history.

create table saved_searches (
  id          bigint generated always as identity primary key,
  user_id     bigint not null references users(id) on delete cascade,
  name        text not null check (length(name) between 1 and 80),
  query       text not null default '' check (length(query) <= 100),
  scope       text not null default 'all' check (scope in ('all', 'jobs', 'opps')),
  filters     jsonb not null default '{}' check (jsonb_typeof(filters) = 'object'),
  alerts      boolean not null default true,
  last_alert_at timestamptz,
  created_at  timestamptz not null default now(),
  updated_at  timestamptz not null default now()
);
create index saved_searches_user on saved_searches (user_id, id);
create index saved_searches_alerts on saved_searches (user_id) where alerts;

create table content_first_seen (
  item_key   text primary key check (length(item_key) between 3 and 200),
  first_seen timestamptz not null default now()
);

create table saved_search_hits (
  user_id    bigint not null references users(id) on delete cascade,
  item_key   text not null check (length(item_key) between 3 and 200),
  search_id  bigint references saved_searches(id) on delete set null,
  alerted_at timestamptz not null default now(),
  primary key (user_id, item_key)
);
create index saved_search_hits_search on saved_search_hits (search_id);

create table saved_search_digests (
  user_id bigint not null references users(id) on delete cascade,
  day     date not null,
  items   int not null default 0,
  primary key (user_id, day)
);

create table doc_types (
  id         bigint generated always as identity primary key,
  university text not null check (length(university) between 1 and 120),
  code       text not null check (code ~ '^[a-z0-9_]{2,32}$'),
  title_kk   text not null check (length(title_kk) between 1 and 120),
  title_ru   text not null check (length(title_ru) between 1 and 120),
  active     boolean not null default true,
  sort       int not null default 0,
  updated_by bigint references users(id) on delete set null,
  unique (university, code)
);

create table doc_requests (
  id          bigint generated always as identity primary key,
  user_id     bigint not null references users(id) on delete cascade,
  university  text not null check (length(university) between 1 and 120),
  doc_type    text not null check (doc_type ~ '^[a-z0-9_]{2,32}$'),
  title_kk    text not null,
  title_ru    text not null,
  purpose     text not null default '' check (length(purpose) <= 300),
  copies      int not null default 1 check (copies between 1 and 5),
  status      text not null default 'requested'
              check (status in ('requested', 'in_progress', 'ready', 'collected', 'rejected', 'cancelled')),
  pickup      text check (pickup is null or length(pickup) <= 200),
  reason      text check (reason is null or length(reason) <= 300),
  handler_id  bigint references users(id) on delete set null,
  created_at  timestamptz not null default now(),
  updated_at  timestamptz not null default now(),
  check (status <> 'ready' or pickup is not null),
  check (status <> 'rejected' or reason is not null)
);
create index doc_requests_user on doc_requests (user_id, created_at desc);
create index doc_requests_queue on doc_requests (university, status, created_at);

create table doc_request_events (
  id         bigint generated always as identity primary key,
  request_id bigint not null references doc_requests(id) on delete cascade,
  status     text not null,
  note       text check (note is null or length(note) <= 300),
  actor_id   bigint references users(id) on delete set null,
  at         timestamptz not null default now()
);
create index doc_request_events_request on doc_request_events (request_id, id);

alter table saved_searches enable row level security;
alter table content_first_seen enable row level security;
alter table saved_search_hits enable row level security;
alter table saved_search_digests enable row level security;
alter table doc_types enable row level security;
alter table doc_requests enable row level security;
alter table doc_request_events enable row level security;
revoke all on saved_searches, content_first_seen, saved_search_hits, saved_search_digests, doc_types, doc_requests, doc_request_events from app_user;

grant select, insert, update, delete on saved_searches to app_user;
create policy saved_searches_own on saved_searches for all to app_user
  using (user_id = app_user_id()) with check (user_id = app_user_id());
grant select on saved_search_hits to app_user;
create policy saved_search_hits_own on saved_search_hits for select to app_user using (user_id = app_user_id());
grant select on doc_requests, doc_request_events to app_user;
create policy doc_requests_own on doc_requests for select to app_user using (user_id = app_user_id());
create policy doc_request_events_own on doc_request_events for select to app_user
  using (exists (select 1 from doc_requests r where r.id = request_id and r.user_id = app_user_id()));
