-- markSamePost (internal/feeds/store.go) looks a post up by its permalink before the AI call: the category feeds of one
-- site list the same post. Only posts already read by the AI matter, so the index stays small.
create index if not exists feed_posts_url on feed_posts (url) where status in ('processed', 'irrelevant');
