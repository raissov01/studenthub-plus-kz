-- Social feed: fixes from the final backend review (docs/SOCIAL.md).
--
-- * social_reports.instant: the reporter could hide a student item at once with an urgent reason (trust level 1 or
--   more, and their last three decided reports were not all rejected). Without it an urgent report is an ordinary
--   weighted report, still first in the moderators' queue.
-- * social_reports.outcome: what the moderator decided on the reported item (upheld = removed, rejected = kept).
-- * account deletion removes other students' affinity to the deleted author (social_user_author_aff.target).

alter table social_reports add column instant boolean not null default false;
alter table social_reports add column outcome text check (outcome in ('upheld', 'rejected'));
create index social_reports_reporter_decided on social_reports (reporter_id, resolved_at desc) where resolved_at is not null;

create index social_user_author_aff_target on social_user_author_aff (target);
