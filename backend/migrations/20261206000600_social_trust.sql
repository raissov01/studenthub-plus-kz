-- Social feed: Discourse-style trust levels (docs/SOCIAL.md, «Сенім деңгейлері»). The level itself is computed
-- from the existing tables on every request; this migration only adds what the computation cannot derive:
--   removed_at  when a moderator took the item down (a removal drops the author to TL0 for 7 days and blocks TL2 for 30)
--   weight      what a report counts for toward the auto-hide (a TL2 member's report counts 2)
--   hold_reason 'trust': a TL0 author's post waits in the moderation queue
alter table social_posts add column removed_at timestamptz;
alter table social_comments add column removed_at timestamptz;
create index social_posts_removed on social_posts (user_id, removed_at desc) where removed_at is not null;
create index social_comments_removed on social_comments (user_id, removed_at desc) where removed_at is not null;

alter table social_reports add column weight smallint not null default 1 check (weight in (1, 2));

alter table social_posts drop constraint social_posts_hold_reason_check;
alter table social_posts add constraint social_posts_hold_reason_check check (hold_reason in ('filter', 'reports', 'trust'));
alter table social_comments drop constraint social_comments_hold_reason_check;
alter table social_comments add constraint social_comments_hold_reason_check check (hold_reason in ('filter', 'reports', 'trust'));

-- items removed before this migration were moderator decisions too: date them by the audit trail
update social_posts p set removed_at = coalesce((select max(a.created_at) from audit_log a
    where a.action = 'social_decision' and a.meta->>'target' = 'post' and a.meta->>'id' = p.id::text and a.meta->>'action' = 'remove'), p.created_at)
  where p.status = 'removed' and p.kind = 'student';
update social_comments c set removed_at = (select max(a.created_at) from audit_log a
    where a.action = 'social_decision' and a.meta->>'target' = 'comment' and a.meta->>'id' = c.id::text and a.meta->>'action' = 'remove')
  where c.status = 'removed';
