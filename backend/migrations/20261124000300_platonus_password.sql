-- Owner decision 2026-11-24 (replaces «the password is never stored», docs/PLATONUS.md «Пароль»): Platonus tokens
-- expire within hours and Platonus has no refresh token or OAuth, so SIVA keeps the student's Platonus login and
-- password, encrypted, and signs in again by itself when the session expires (internal/auth/platonus_password.go).
--
-- * password_ciphertext: AES-256-GCM of {login, password} under PLATONUS_PASSWORD_KEY (or a key derived from
--   PLATONUS_SESSION_KEY with HKDF and a distinct label), AAD "pw:v1:<user id>". app_user gets no grant on it (the
--   table has column-level grants only: 20261123000200), the data export lists columns explicitly and leaves it out.
--   Wiped with the row: DELETE /api/me/platonus deletes the link, deleting the account cascades.
-- * expired_reason: why the link is expired: 'session' (Platonus rejected the session and no re-login was possible
--   now) or 'password_changed' (the re-login was refused: the password is deleted, the student signs in again).
-- * relogin_at: the last automatic re-login (at most one per user per 10 minutes, also limited by the rate limits).

alter table platonus_links add column password_ciphertext text
  check (password_ciphertext is null or char_length(password_ciphertext) <= 4000);
alter table platonus_links add column expired_reason text
  check (expired_reason is null or expired_reason in ('session', 'password_changed'));
alter table platonus_links add column relogin_at timestamptz;
grant select (expired_reason, relogin_at) on platonus_links to app_user;
