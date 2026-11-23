-- The student's Platonus session (docs/PLATONUS.md): the sid + auth_token Platonus returned for ONE login, kept
-- AES-256-GCM encrypted under PLATONUS_SESSION_KEY with the user id as additional authenticated data, so a row
-- copied to another user does not decrypt. The password is never stored anywhere.
--
-- * Which Platonus account the row belongs to is users.platonus_subject (sha256 host:login, unique), so one
--   Platonus account cannot be linked to two SIVA users; this table holds only the session and a masked login.
-- * Only the server reads or writes it: RLS is on and app_user has no grant and no policy (the same approach as
--   cafe_kaspi_sessions); the status endpoint returns a few columns, never session_ciphertext.
-- * status 'expired': Platonus answered 401/403; there is no silent re-login (the password is not kept), the
--   student signs in again.
create table platonus_links (
  user_id            bigint primary key references users(id) on delete cascade,
  host               text not null check (host ~ '^[a-z0-9.-]{3,120}(:[0-9]{1,5})?$'),
  login_mask         text not null check (char_length(login_mask) between 1 and 40),
  session_ciphertext text not null check (char_length(session_ciphertext) <= 8000),
  status             text not null default 'active' check (status in ('active', 'expired')),
  connected_at       timestamptz not null default now(),
  last_checked_at    timestamptz,
  expires_hint       timestamptz
);

alter table platonus_links enable row level security;
