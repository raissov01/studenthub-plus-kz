-- «Студент ағыны: жауаптар» (docs/SOCIAL.md → «Жауап хабарламалары», internal/social/notify.go): a student hears
-- about a reply to their comment or a top-level comment on their own post, through the shared notify dispatcher.
--
-- * notify_prefs.social: the switch. ON by default, existing rows included (the owner's decision: an exception to the
--   opt-in rule of the mass mailings, since a reply is a personal answer). The student turns it off in Settings →
--   Хабарламалар; while it is off nothing is written at all (no inbox row, no push, no bot message).
-- * social_comments.notified_at: the comment's notification was handled (sent, throttled or nobody to tell). Set
--   once, so a comment published again after a report hold never notifies twice. Comments that exist already count
--   as handled.
-- * social_notify_last: when the student last got a notification about a post (one per post per hour; the next one
--   says how many replies arrived meanwhile).

alter table notify_prefs add column social boolean not null default true;

alter table social_comments add column notified_at timestamptz;
update social_comments set notified_at = created_at where status = 'published';

create table social_notify_last (
  user_id bigint not null references users(id) on delete cascade,
  post_id uuid not null references social_posts(id) on delete cascade,
  sent_at timestamptz not null,
  primary key (user_id, post_id)
);
create index social_notify_last_post on social_notify_last (post_id);

-- written by the server (connection owner); the student reads only their own rows («my data» export)
alter table social_notify_last enable row level security;
revoke all on social_notify_last from app_user;
grant select on social_notify_last to app_user;
create policy social_notify_last_self on social_notify_last for select to app_user using (user_id = app_user_id());
