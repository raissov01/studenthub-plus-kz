/* «Студент ағыны» pure logic: the comment tree, the optimistic reaction reducer, the reaction model of each A/B variant,
   the feed query, links, time and the composer's checks. Run: npx tsx --test src/lib/social.test.ts */
import assert from 'node:assert/strict';
import test from 'node:test';
import {
  alsoInLinks, anchoredComment, commentDomId, sameAuthor, withoutAuthor, buildTree, countReplies, createReactQueue, deadlineDays, draftBody, draftIssues, feedPath, isDeletedComment, linkOk, mergePage, needsClamp, nextVote, ownMedia,
  reactReducer, reactionView, relTime, safeHref, shortUrl, splitLinks, trustLock, UGC_REL, withReaction, type CommentNode, type SocialComment, type SocialMe, type SocialPost,
  pollDays, pollInputs, pollLeft, pollOptions, pollView, type SocialPoll,
  ImpressionTracker, whyText,
} from './social';

const author = { type: 'user' as const, name: 'Аружан', handle: null, avatar_url: null, verified: false };
const com = (id: string, parent: string | null, over: Partial<SocialComment> = {}): SocialComment => ({
  id, post_id: 'p1', parent_id: parent, depth: 0, author, body: 'мәтін ' + id, created_at: '2026-12-01T10:00:00Z',
  counts: { up: 0, down: 0, likes: 0 }, my: { vote: 0, liked: false, is_author: false }, status: 'published', ...over,
});
const post = (over: Partial<SocialPost> = {}): SocialPost => ({
  id: 'p1', kind: 'student', author, topic: { slug: 'qa', title_kk: 'Сұрақ-жауап', title_ru: 'Вопросы' }, title: null, body: 'Сәлем, бәріне!',
  images: [], link: null, source_url: null, deadline: null, created_at: '2026-12-01T10:00:00Z',
  counts: { up: 3, down: 1, likes: 5, comments: 2 }, my: { vote: 0, liked: false, saved: false, is_author: false }, status: 'published', ...over,
});
const shape = (ns: CommentNode[]): unknown => ns.map(n => [n.c.id, n.depth, shape(n.children)]);

test('tree: threads by parent_id, server order kept among siblings', () => {
  const t = buildTree([com('a', null), com('b', null), com('a1', 'a'), com('a2', 'a'), com('a1x', 'a1'), com('b1', 'b')]);
  assert.deepEqual(shape(t), [['a', 0, [['a1', 1, [['a1x', 2, []]]], ['a2', 1, []]]], ['b', 0, [['b1', 1, []]]]]);
  assert.equal(countReplies(t[0]), 3);
});

test('tree: depth is capped at 3, a deeper reply hangs under the depth-2 comment as a depth-3 sibling', () => {
  const t = buildTree([com('r', null), com('d1', 'r'), com('d2', 'd1'), com('d3', 'd2'), com('d4', 'd3'), com('d5', 'd4')]);
  assert.deepEqual(shape(t), [['r', 0, [['d1', 1, [['d2', 2, [['d3', 3, []], ['d4', 3, []], ['d5', 3, []]]]]]]]]);
});

test('tree: a missing parent or a loop makes a top-level comment; nothing is lost', () => {
  const t = buildTree([com('x', 'gone'), com('l1', 'l2'), com('l2', 'l1'), com('ok', null)]);
  assert.deepEqual(t.map(n => n.c.id).sort(), ['l1', 'l2', 'ok', 'x']);
  assert.equal(buildTree([]).length, 0);
});

test('deleted comments', () => {
  assert.ok(isDeletedComment(com('a', null, { body: '[deleted]' })));
  assert.ok(isDeletedComment(com('a', null, { status: 'removed' })));
  assert.ok(!isDeletedComment(com('a', null)));
  // the author's own view of a moderator's removal keeps the text (with the reason and the appeal)
  const mod = { hold: null, reason: 'spam', appeal: 'none', can_appeal: true } as const;
  assert.ok(!isDeletedComment(com('a', null, { status: 'removed', moderation: mod })));
  assert.ok(isDeletedComment(com('a', null, { status: 'removed', body: '[deleted]', moderation: mod })));
});

test('variant rendering: votes show up − down with the vote, likes show the hearts', () => {
  const p = post({ my: { vote: 1, liked: true, saved: false, is_author: false } });
  assert.deepEqual(reactionView('votes', p.counts, p.my), { kind: 'votes', score: 2, vote: 1 });
  assert.deepEqual(reactionView('likes', p.counts, p.my), { kind: 'likes', likes: 5, liked: true });
  assert.deepEqual(reactionView('votes', { up: 0, down: 4, likes: 9 }, { vote: -1, liked: false }), { kind: 'votes', score: -4, vote: -1 });
});

test('vote buttons toggle: ▲ on an up-vote takes it back, ▼ switches', () => {
  assert.equal(nextVote(0, 1), 1);
  assert.equal(nextVote(1, 1), 0);
  assert.equal(nextVote(1, -1), -1);
  assert.equal(nextVote(-1, -1), 0);
});

test('optimistic reducer: votes move up/down once, likes and saves toggle, never below zero', () => {
  let p = post();
  p = reactReducer(p, { type: 'vote', value: 1 });
  assert.deepEqual([p.counts.up, p.counts.down, p.my.vote], [4, 1, 1]);
  p = reactReducer(p, { type: 'vote', value: -1 });
  assert.deepEqual([p.counts.up, p.counts.down, p.my.vote], [3, 2, -1]);
  p = reactReducer(p, { type: 'vote', value: 0 });
  assert.deepEqual([p.counts.up, p.counts.down, p.my.vote], [3, 1, 0]);
  const same = reactReducer(p, { type: 'vote', value: 0 });
  assert.equal(same, p, 'no change -> same object');
  p = reactReducer(p, { type: 'like', liked: true });
  assert.deepEqual([p.counts.likes, p.my.liked], [6, true]);
  p = reactReducer(p, { type: 'like', liked: false });
  assert.deepEqual([p.counts.likes, p.my.liked], [5, false]);
  p = reactReducer(p, { type: 'save', saved: true });
  assert.equal(p.my.saved, true);
  // a count the server already lowered cannot go negative
  const z = reactReducer(post({ counts: { up: 0, down: 0, likes: 0, comments: 0 }, my: { vote: 1, liked: true, saved: false, is_author: false } }), { type: 'vote', value: 0 });
  assert.equal(z.counts.up, 0);
  assert.equal(reactReducer(z, { type: 'like', liked: false }).counts.likes, 0);
  // comments have no «saved»: a save action leaves them alone
  const c = com('a', null);
  assert.equal(reactReducer(c, { type: 'save', saved: true }), c);
  assert.equal(reactReducer(c, { type: 'like', liked: true }).counts.likes, 1);
});

test('the server answer replaces the optimistic counts; the rest of the post stays', () => {
  const p = reactReducer(post(), { type: 'like', liked: true });
  const r = withReaction(p, { counts: { up: 3, down: 1, likes: 10, comments: 2 }, my: { vote: 0, liked: true, saved: false, is_author: false } });
  assert.equal(r.counts.likes, 10);
  assert.equal(r.body, p.body);
});

test('feed query: topic, sort, period only with top, cursor and limit', () => {
  assert.equal(feedPath({ topic: 'all', sort: 'hot', period: 'week' }), '/api/social/feed?topic=all&sort=hot&limit=20');
  assert.equal(feedPath({ topic: 'grants', sort: 'top', period: 'month', cursor: 'abc=', limit: 10 }), '/api/social/feed?topic=grants&sort=top&period=month&cursor=abc%3D&limit=10');
  const a = post({ id: 'a' }), b = post({ id: 'b' });
  assert.deepEqual(mergePage([a], [a, b]).map(p => p.id), ['a', 'b']);
});

test('links: http(s), www. and t.me become links; trailing punctuation stays text', () => {
  const s = splitLinks('Өтінім: https://daad.de/x. Арна t.me/studygrants, сайт www.bolashak.gov.kz!');
  assert.deepEqual(s.filter(x => x.t === 'link').map(x => (x.t === 'link' ? x.href : '')), ['https://daad.de/x', 'https://t.me/studygrants', 'https://www.bolashak.gov.kz']);
  assert.equal(s.map(x => x.v).join(''), 'Өтінім: https://daad.de/x. Арна t.me/studygrants, сайт www.bolashak.gov.kz!');
  assert.deepEqual(splitLinks('сілтеме жоқ'), [{ t: 'text', v: 'сілтеме жоқ' }]);
  assert.equal(shortUrl('https://t.me/studygrants/7673'), 't.me/studygrants/7673');
});

test('clamp, own media, relative time, deadline badge', () => {
  assert.ok(!needsClamp('қысқа'));
  assert.ok(needsClamp('а'.repeat(281)));
  assert.ok(needsClamp('1\n2\n3\n4\n5\n6\n7'));
  assert.equal(ownMedia('/uploads/a.jpg'), '/uploads/a.jpg');
  assert.equal(ownMedia('//evil.example/a.jpg'), null);
  assert.equal(ownMedia('/\\evil.example/a.jpg'), null);
  assert.equal(ownMedia('/api/social/images/a.jpg'), '/api/social/images/a.jpg');
  assert.equal(ownMedia('https://cdn.example/a.jpg', 'https://siva.kz'), null);
  assert.equal(ownMedia('https://siva.kz/u/a.jpg', 'https://siva.kz'), 'https://siva.kz/u/a.jpg');
  const now = Date.parse('2026-12-03T12:00:00Z');
  assert.deepEqual(relTime('2026-12-03T11:59:30Z', now), { unit: 'now' });
  assert.deepEqual(relTime('2026-12-03T11:55:00Z', now), { unit: 'min', n: 5 });
  assert.deepEqual(relTime('2026-12-03T09:00:00Z', now), { unit: 'h', n: 3 });
  assert.deepEqual(relTime('2026-12-01T12:00:00Z', now), { unit: 'd', n: 2 });
  assert.equal(relTime('2026-11-01T12:00:00Z', now).unit, 'date');
  assert.equal(deadlineDays('2026-12-03', '2026-12-03'), 0);
  assert.equal(deadlineDays('2027-01-02', '2026-12-03'), 30);
  assert.equal(deadlineDays('2027-01-03', '2026-12-03'), null);
  assert.equal(deadlineDays('2026-12-02', '2026-12-03'), null);
  assert.equal(deadlineDays(null), null);
});

test('composer: topic, body 10..4000, optional title and https link; body built from filled fields only', () => {
  const d = { topic: '', title: '', body: 'қысқа', link: 'daad.de' };
  assert.deepEqual(draftIssues(d), ['topic', 'body_short', 'link']);
  assert.deepEqual(draftIssues({ ...d, topic: 'qa', body: 'а'.repeat(4001), link: '' }), ['body_long']);
  assert.deepEqual(draftIssues({ topic: 'qa', title: '', body: 'Он таңбадан ұзын', link: 'https://daad.de/x' }), []);
  assert.deepEqual(draftIssues({ topic: 'qa', title: '', body: 'Он таңбадан ұзын', link: '' }, 5, 1), ['images', 'uploading']);
  assert.ok(linkOk('') && linkOk('https://a.kz') && !linkOk('ftp://a.kz') && !linkOk('https://localhost'));
  assert.deepEqual(draftBody({ topic: 'qa', title: '  ', body: ' Мәтін мәтін ', link: '' }, []), { topic: 'qa', body: 'Мәтін мәтін' });
  assert.deepEqual(draftBody({ topic: 'qa', title: 'T', body: 'B', link: 'https://a.kz' }, ['i1']), { topic: 'qa', title: 'T', body: 'B', link_url: 'https://a.kz', image_ids: ['i1'] });
});

test('links: markup and script schemes stay text; a closing bracket stays with its URL only when opened inside it', () => {
  const s = splitLinks('<script>alert(1)</script> javascript:alert(1) data:text/html,x');
  assert.deepEqual(s, [{ t: 'text', v: '<script>alert(1)</script> javascript:alert(1) data:text/html,x' }]);
  const paren = splitLinks('(see https://x.kz/a_(b))');
  assert.deepEqual(paren.filter(x => x.t === 'link').map(x => x.v), ['https://x.kz/a_(b)']);
  assert.equal(paren.at(-1)?.v, ')');
  const plain = splitLinks('(https://x.kz/a)');
  assert.deepEqual(plain.filter(x => x.t === 'link').map(x => x.v), ['https://x.kz/a']);
  assert.equal(plain.map(x => x.v).join(''), '(https://x.kz/a)');
});

test('safe hrefs: only http(s) with a host; one rel for every link', () => {
  assert.equal(safeHref('https://daad.de/kz'), 'https://daad.de/kz');
  assert.equal(safeHref('http://x.kz'), 'http://x.kz');
  for (const bad of ['javascript:alert(1)', 'JAVASCRIPT:alert(1)', 'data:text/html,x', '//evil.example', '/local', 'https://', '', null, undefined]) {
    assert.equal(safeHref(bad), null, String(bad));
  }
  assert.equal(UGC_REL, 'noopener noreferrer nofollow ugc');
});

test('linkOk: the limit is on the percent-encoded form (500), like the server', () => {
  assert.equal(linkOk('https://kk.wikipedia.org/wiki/' + 'Қ'.repeat(20)), true);
  assert.equal(linkOk('https://kk.wikipedia.org/wiki/' + 'Қ'.repeat(100)), false); // ~230 chars raw, ~630 encoded
  assert.equal(linkOk('https://daad.de/' + 'a'.repeat(500)), false);
});

test('react queue: quick like -> unlike sends the latest intent after the first request, server ends on the last tap', async () => {
  const sent: boolean[] = [];
  const gates: Array<() => void> = [];
  const done: Array<[boolean, boolean]> = [];
  const q = createReactQueue<{ type: 'like'; liked: boolean }, boolean, number>(
    a => new Promise(res => { sent.push(a.liked); gates.push(() => res(a.liked)); }),
    { done: (a, r, last) => done.push([r, last]), fail: () => assert.fail('no failure expected') },
  );
  q({ type: 'like', liked: true }, 0);
  q({ type: 'like', liked: false }, 0);
  q({ type: 'like', liked: true }, 0);
  q({ type: 'like', liked: false }, 0); // only this one is remembered
  assert.deepEqual(sent, [true]);
  gates[0]();
  await new Promise(r => setTimeout(r, 0));
  assert.deepEqual(sent, [true, false]);
  gates[1]();
  await new Promise(r => setTimeout(r, 0));
  assert.deepEqual(sent, [true, false]);
  assert.deepEqual(done, [[true, false], [false, true]]); // the first answer is not applied over the newer tap
});

test('react queue: a failure drops the remembered intent and hands back the snapshot of the burst start', async () => {
  const fails: Array<[unknown, number]> = [];
  const sent: number[] = [];
  const q = createReactQueue<{ type: 'vote'; value: number }, number, number>(
    a => { sent.push(a.value); return Promise.reject(new Error('x')); },
    { done: () => assert.fail('no success expected'), fail: (_a, e, snap) => fails.push([e, snap]) },
  );
  q({ type: 'vote', value: 1 }, 7);
  q({ type: 'vote', value: -1 }, 8);
  await new Promise(r => setTimeout(r, 0));
  assert.deepEqual(sent, [1]);
  assert.equal(fails.length, 1);
  assert.equal(fails[0][1], 7);
  q({ type: 'vote', value: 0 }, 9); // idle again: sends
  await new Promise(r => setTimeout(r, 0));
  assert.deepEqual(sent, [1, 0]);
});

test('comment anchors: the notification link #c-<uuid> names one comment, anything else none', () => {
  const id = '0b5c3a52-1f7e-4b8e-9c1a-2d3e4f5a6b7c';
  assert.equal(commentDomId(id), 'c-' + id);
  assert.equal(anchoredComment('#' + commentDomId(id)), id);
  assert.equal(anchoredComment('#C-' + id.toUpperCase()), id);
  for (const h of ['', '#', '#c-', '#c-123', '#page=12', '#/feed', 'c-' + id, '#c-' + id + 'x', null, undefined]) assert.equal(anchoredComment(h), null, String(h));
});

const me = (over: Partial<SocialMe> = {}): SocialMe => ({
  trust_level: 0, posts_held: true, demoted_until: null,
  limits: { posts_per_day: 1, comments_per_day: 10, posts_left: 1, comments_left: 10, links: false, images: false },
  next_level_hint: { level: 1, days_left: 2, comments_left: 3, activity_left: 0, reactions_left: 0, clean_days_left: 0 }, ...over,
});

test('trust lock: a new account is told what unlocks links and images, TL1+ and signed-out see none', () => {
  const both = { links: true, images: true };
  assert.deepEqual(trustLock(me()), { demoted: false, days: 2, comments: 3, ...both });
  assert.deepEqual(trustLock(me({ demoted_until: '2026-12-10T10:00:00Z' })), { demoted: true, days: 2, comments: 3, ...both });
  assert.equal(trustLock(null), null);
  assert.equal(trustLock(me({ trust_level: 1, limits: { posts_per_day: 5, comments_per_day: 60, posts_left: 5, comments_left: 60, links: true, images: true }, next_level_hint: null })), null);
  assert.deepEqual(trustLock(me({ next_level_hint: null })), { demoted: false, days: 0, comments: 0, ...both });
  // the server's two limits are separate: only the closed one is locked
  const lim = (links: boolean, images: boolean) => me({ limits: { posts_per_day: 1, comments_per_day: 10, posts_left: 1, comments_left: 10, links, images } });
  assert.deepEqual(trustLock(lim(true, false)), { demoted: false, days: 2, comments: 3, links: false, images: true });
  assert.deepEqual(trustLock(lim(false, true)), { demoted: false, days: 2, comments: 3, links: true, images: false });
});

test('mute: a channel leaves the list by name and handle, a student only with the post itself', () => {
  const ch = { type: 'channel' as const, name: 'StudyGrants', handle: 'studygrants', avatar_url: null, verified: true };
  const a = post({ id: 'a', kind: 'channel', author: ch });
  const b = post({ id: 'b', kind: 'channel', author: ch });
  const other = post({ id: 'c', kind: 'channel', author: { ...ch, name: 'Other', handle: 'other' } });
  const s1 = post({ id: 's1' }), s2 = post({ id: 's2' });
  assert.ok(sameAuthor(a, b));
  assert.ok(!sameAuthor(a, other));
  assert.ok(!sameAuthor(s1, s2), 'students have no public id: same name is not the same author');
  assert.deepEqual(withoutAuthor([a, other, b, s1, s2], a).map(p => p.id), ['c', 's1', 's2']);
  assert.deepEqual(withoutAuthor([a, s1, s2], s1).map(p => p.id), ['a', 's2']);
});

test('also_in: one entry per channel name, unsafe links dropped, missing field is empty', () => {
  assert.deepEqual(alsoInLinks(post()), []);
  const p = post({ also_in: [
    { name: 'Channel B', handle: 'b', url: 'https://t.me/b/1' },
    { name: 'Channel B', handle: 'b', url: 'https://t.me/b/2' },
    { name: '', handle: 'c', url: 'javascript:alert(1)' },
    { name: ' ', handle: null, url: null },
  ] });
  assert.deepEqual(alsoInLinks(p), [{ name: 'Channel B', href: 'https://t.me/b/1' }, { name: 'c', href: null }]);
});

/* ---------- polls ---------- */

const poll = (over: Partial<SocialPoll> = {}): SocialPoll => ({
  options: [{ id: 1, text: 'Таңертең', votes: null }, { id: 2, text: 'Кешке', votes: null }], total: null,
  closes_at: '2026-12-04T12:00:00Z', closed: false, my_choice: null, ...over,
});

test('pollView: the choice while counts are hidden, then bars with whole percents, the voter\'s option and the leaders', () => {
  assert.deepEqual(pollView(poll()), { kind: 'choose', options: poll().options });
  const v = pollView(poll({ total: 3, my_choice: 2, options: [{ id: 1, text: 'А', votes: 1 }, { id: 2, text: 'Б', votes: 2 }, { id: 3, text: 'В', votes: 0 }] }));
  assert.equal(v.kind, 'results');
  if (v.kind !== 'results') return;
  assert.deepEqual(v.rows.map(r => [r.pct, r.mine, r.lead]), [[33, false, false], [67, true, true], [0, false, false]]);
  assert.equal(v.total, 3);
  // nobody voted yet (the author's view): 0% everywhere and no leader
  const empty = pollView(poll({ total: 0, options: [{ id: 1, text: 'А', votes: 0 }, { id: 2, text: 'Б', votes: 0 }] }));
  assert.ok(empty.kind === 'results' && empty.rows.every(r => r.pct === 0 && !r.lead));
  // a tie: both lead
  const tie = pollView(poll({ total: 2, options: [{ id: 1, text: 'А', votes: 1 }, { id: 2, text: 'Б', votes: 1 }] }));
  assert.ok(tie.kind === 'results' && tie.rows.every(r => r.lead && r.pct === 50));
});

test('pollLeft: days, hours, minutes; null once closed by the flag or the clock', () => {
  const now = Date.parse('2026-12-01T12:00:00Z');
  assert.deepEqual(pollLeft(poll({ closes_at: '2026-12-04T12:00:00Z' }), now), { unit: 'd', n: 3 });
  assert.deepEqual(pollLeft(poll({ closes_at: '2026-12-01T17:30:00Z' }), now), { unit: 'h', n: 5 });
  assert.deepEqual(pollLeft(poll({ closes_at: '2026-12-01T12:00:30Z' }), now), { unit: 'min', n: 1 });
  assert.equal(pollLeft(poll({ closes_at: '2026-12-01T11:59:00Z' }), now), null);
  assert.equal(pollLeft(poll({ closed: true }), now), null);
  assert.equal(pollLeft(poll({ closes_at: 'junk' }), now), null);
});

test('composer poll: checks, the request body, and a stored draft of any shape', () => {
  const d = { topic: 'qa', title: '', body: 'Қашан кездесеміз, достар?', link: '' };
  assert.deepEqual(draftIssues({ ...d, poll: true, options: ['Дүйсенбі', '  '] }), ['poll_few']);
  assert.deepEqual(draftIssues({ ...d, poll: true, options: ['Дүйсенбі', 'а'.repeat(81)] }), ['poll_long']);
  assert.deepEqual(draftIssues({ ...d, poll: true, options: ['Сейсенбі', 'сейсенбі '] }), ['poll_dup']);
  assert.deepEqual(draftIssues({ ...d, poll: false, options: [] }), []);
  assert.deepEqual(draftBody({ ...d, poll: true, options: [' Дүйсенбі\nкеші ', '', 'Жұма'], days: 7 }, []),
    { topic: 'qa', body: 'Қашан кездесеміз, достар?', poll: { options: ['Дүйсенбі кеші', 'Жұма'], days: 7 } });
  assert.deepEqual(draftBody({ ...d, poll: true, options: ['А', 'Б'], days: 5 }, []).poll, { options: ['А', 'Б'], days: 3 });
  assert.equal(draftBody({ ...d, poll: false, options: ['А', 'Б'] }, []).poll, undefined);
  // a draft saved before polls, or tampered with: two inputs, never more than four, only strings
  assert.deepEqual(pollInputs(d), ['', '']);
  assert.deepEqual(pollInputs({ ...d, options: ['1', '2', '3', '4', '5'] }), ['1', '2', '3', '4']);
  assert.deepEqual(pollInputs({ ...d, options: [7 as unknown as string, 'x'] }), ['', 'x']);
  assert.deepEqual(pollOptions({ ...d, options: 'junk' as unknown as string[] }), []);
  assert.equal(pollDays({ ...d, days: 1 }), 1);
  assert.equal(pollDays(d), 3);
});

/* ---------- «Сен үшін»: the impression batches and the reason line ---------- */

test('impressions: a post counts after a second on screen; batches carry the time since the last one', () => {
  let now = 0;
  const t = new ImpressionTracker({ now: () => now });
  t.show('a'); t.show('b');
  now = 600;
  t.hide('b');                                   // 0.6 s: not an impression yet
  assert.deepEqual(t.flush(), []);
  now = 1500;
  assert.deepEqual(t.flush(), [{ post_id: 'a', dwell_ms: 1500, opened: false }]);
  now = 4000;
  t.show('b');                                   // back on screen: its earlier 0.6 s were kept
  now = 4500;
  assert.deepEqual(t.flush(), [{ post_id: 'a', dwell_ms: 3000, opened: false }, { post_id: 'b', dwell_ms: 1100, opened: false }]);
  t.hide('a'); t.hide('b');
  now = 9000;
  assert.deepEqual(t.flush(), [], 'nothing visible, nothing new');
});

test('impressions: «opened» is sent once, also for a post that was barely on screen', () => {
  let now = 0;
  const t = new ImpressionTracker({ now: () => now });
  t.show('a');
  now = 200;
  t.open('a'); t.hide('a');
  assert.deepEqual(t.flush(), [{ post_id: 'a', dwell_ms: 200, opened: true }]);
  assert.deepEqual(t.flush(), []);
  t.open('c');                                   // opened without ever being measured (a keyboard user)
  assert.deepEqual(t.flush(), [{ post_id: 'c', dwell_ms: 0, opened: true }]);
});

test('impressions: a hidden page stops the clocks; the per-post time and the batch size are capped', () => {
  let now = 0;
  const t = new ImpressionTracker({ now: () => now, batch: 2 });
  t.show('a');
  now = 2000;
  t.pause();                                     // the tab went to the background
  now = 600_000;
  assert.deepEqual(t.flush(), [{ post_id: 'a', dwell_ms: 2000, opened: false }]);
  t.resume();
  now = 601_000;
  assert.deepEqual(t.flush(), [{ post_id: 'a', dwell_ms: 1000, opened: false }]);
  now = 900_000;                                 // five minutes on screen: 60 s per post in all
  assert.deepEqual(t.flush(), [{ post_id: 'a', dwell_ms: 57_000, opened: false }]);
  now = 950_000;
  assert.deepEqual(t.flush(), [], 'the cap is reached');
  t.hide('a');
  for (const id of ['x', 'y', 'z']) t.show(id);
  now = 952_000;
  assert.deepEqual(t.flush().map(i => i.post_id), ['x', 'y']);
  assert.deepEqual(t.flush().map(i => i.post_id), ['z'], 'the rest of a full batch goes with the next one');
});

test('feed path and reason text of the personalized tab', () => {
  assert.equal(feedPath({ topic: 'foryou', sort: 'top', period: 'week' }), '/api/social/feed?topic=foryou&limit=20');
  assert.equal(feedPath({ topic: 'foryou', sort: 'hot', period: 'all', cursor: 'abc' }), '/api/social/feed?topic=foryou&cursor=abc&limit=20');
  const why = { code: 'follow_topic', text_kk: 'сен «Гранттар» тақырыбына жазылғансың', text_ru: 'вы подписаны на тему «Гранты»' };
  assert.equal(whyText(why, 'kk'), why.text_kk);
  assert.equal(whyText(why, 'ru'), why.text_ru);
  assert.equal(whyText(why, 'en'), 'you follow this topic');
  assert.equal(whyText({ ...why, code: 'future_code' }, 'en'), why.text_ru, 'an unknown code falls back to Russian');
  assert.equal(whyText(null, 'kk'), '');
  assert.equal(whyText(undefined, 'ru'), '');
});
