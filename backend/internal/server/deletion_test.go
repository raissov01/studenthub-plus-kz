package server

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/community"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/market"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/me"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/portfolio"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/quiz"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/testdb"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/verify"
)

type userReference struct {
	Schema, Table, Column, Rule string
	Keys                        []string
	Rows                        []json.RawMessage
}

// Discover actual schema references, not a hand-maintained feature/table list. Snapshot
// primary keys so we prove populated rows were removed or anonymized, not just FK syntax.
func populatedUserReferences(t *testing.T, uid int64) []userReference {
	t.Helper()
	ctx := context.Background()
	refs := []userReference{}
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `select ns.nspname, cl.relname, a.attname, c.confdeltype::text,
   array(select pa.attname::text from pg_index i join pg_attribute pa on pa.attrelid=i.indrelid and pa.attnum=any(i.indkey)
    where i.indrelid=cl.oid and i.indisprimary order by pa.attnum)
   from pg_constraint c join pg_class cl on cl.oid=c.conrelid join pg_namespace ns on ns.oid=cl.relnamespace
   join pg_attribute a on a.attrelid=c.conrelid and a.attnum=any(c.conkey)
   where c.contype='f' and c.confrelid='public.users'::regclass order by cl.relname,a.attname`)
		if err != nil {
			return err
		}
		refs, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (userReference, error) {
			var r userReference
			err := row.Scan(&r.Schema, &r.Table, &r.Column, &r.Rule, &r.Keys)
			return r, err
		})
		if err != nil {
			return err
		}
		for i := range refs {
			r := &refs[i]
			if r.Rule != "c" && r.Rule != "n" {
				return fmt.Errorf("%s.%s: missing deletion rule", r.Table, r.Column)
			}
			if len(r.Keys) == 0 {
				return fmt.Errorf("%s has no primary key for deletion proof", r.Table)
			}
			rows, err := tx.Query(ctx, "select to_jsonb(t) from "+pgx.Identifier{r.Schema, r.Table}.Sanitize()+" t where "+pgx.Identifier{r.Column}.Sanitize()+"=$1", uid)
			if err != nil {
				return err
			}
			r.Rows, err = pgx.CollectRows(rows, pgx.RowTo[json.RawMessage])
			if err != nil {
				return err
			}
			if len(r.Rows) == 0 {
				return fmt.Errorf("missing populated deletion fixture for %s.%s (new schema reference?)", r.Table, r.Column)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return refs
}

func TestAccountDeletionPopulatesEveryUserForeignKeyAndDeletesFiles(t *testing.T) {
	allFeatures(t)
	testdb.Need(t)
	uid, other, third := launchUser(t, "student"), launchUser(t, "student"), launchUser(t, "student")
	t.Setenv("UPLOAD_DIR", t.TempDir())
	if err := os.MkdirAll(market.UploadDir(), 0700); err != nil {
		t.Fatal(err)
	}
	names := []string{strings.Repeat("a", 32) + ".jpg", strings.Repeat("b", 32) + ".jpg", strings.Repeat("c", 32) + ".jpg", strings.Repeat("d", 32) + ".jpg"}
	for _, n := range names {
		if err := os.WriteFile(filepath.Join(market.UploadDir(), n), []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	lfFile := filepath.Join(community.PhotoDir(), strings.Repeat("e", 32)+".jpg")
	if err := os.MkdirAll(community.PhotoDir(), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lfFile, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	quizFile := strings.Repeat("f", 32) + ".jpg"
	if err := os.MkdirAll(quiz.UploadDir(), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(quiz.UploadDir(), quizFile), []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	certFile := strings.Repeat("e", 32) + ".pdf"
	if err := os.MkdirAll(portfolio.CertDir(), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(portfolio.CertDir(), certFile), []byte("%PDF-1.4 fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	verifyFile := strings.Repeat("9", 32) + ".jpg"
	if err := os.MkdirAll(verify.PhotoDir(), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(verify.PhotoDir(), verifyFile), []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	var company int64
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		exec := func(q string, args ...any) {
			t.Helper()
			if _, err := tx.Exec(ctx, q, args...); err != nil {
				t.Fatalf("seed %s: %v", q, err)
			}
		}
		id := func(q string, args ...any) int64 {
			t.Helper()
			var n int64
			if err := tx.QueryRow(ctx, q, args...).Scan(&n); err != nil {
				t.Fatalf("seed %s: %v", q, err)
			}
			return n
		}
		exec(`insert into reminders(user_id,opportunity_id,title,deadline) values ($1,'launch','fixture',current_date+7),($2,'launch','control',current_date+7)`, uid, other)
		exec(`insert into bot_daily_sends(user_id,day) values ($1,current_date)`, uid)
		exec(`insert into bot_events(kind,user_id) values ('launch',$1)`, uid)
		exec(`insert into audit_log(actor_id,target_id,action) values ($1,$1,'launch')`, uid)
		event := id(`insert into events(title_kk,cat,starts_at,ends_at,university,created_by) values ('fixture','other',now(),now()+interval '1 hour','LAUNCH',$1) returning id`, uid)
		exec(`insert into event_regs(event_id,user_id,ticket) values ($1,$2,'launch-delete-ticket')`, event, uid)
		exec(`insert into event_certificates(event_id,user_id) values ($1,$2)`, event, uid)
		exec(`insert into submissions(kind,payload,submitted_by,reviewed_by) values ('opportunity','{}',$1,$1),('opportunity','{}',$2,$1)`, uid, other)
		exec(`insert into reports(target_kind,target_id,reporter_id,reason) values ('event','launch',$1,'fixture')`, uid)
		exec(`insert into ambassador_applications(user_id,university,motivation,hours_per_week,reviewed_by)
    values ($1,'LAUNCH','fixture motivation','1-2',$1),($2,'LAUNCH','fixture motivation','1-2',$1)`, uid, other)
		exec(`insert into ambassador_terms(user_id,university,term_start,term_end,hours_per_week,ref_code,cert_issued_by)
    values ($1,'LAUNCH',current_date,current_date+30,2,'launchdel1',$1),($2,'LAUNCH',current_date,current_date+30,2,'launchdel2',$1)`, uid, other)
		exec(`insert into community_content(kind,payload,author_id) values ('opportunity','{}',$1)`, uid)
		exec(`insert into mentors(user_id,university,areas) values ($1,'LAUNCH','{study}')`, uid)
		req := id(`insert into mentor_requests(user_id,university,need) values ($1,'LAUNCH','study') returning id`, uid)
		pair := id(`insert into mentor_pairs(mentor_id,mentee_id,request_id,matched_by,ended_by,university,need,ended_at)
    values ($1,$2,$3,$1,$1,'LAUNCH','study',now()) returning id`, uid, other, req)
		exec(`insert into mentor_pairs(mentor_id,mentee_id,matched_by,ended_by,university,need,ended_at)
    values ($2,$1,$1,$1,'LAUNCH','study',now()),($2,$3,$1,$1,'LAUNCH','study',now())`, uid, other, third)
		exec(`insert into mentor_pair_prompts(pair_id,user_id,kind) values ($1,$2,'check3')`, pair, uid)
		exec(`insert into user_badges(user_id,badge) values ($1,'launch')`, uid)
		item := id(`insert into market_items(user_id,title,category,condition,university,photos) values ($1,'fixture','books','good','LAUNCH',$2) returning id`, uid, names[:2])
		exec(`insert into market_photos(name,user_id,item_id,bytes) values ($1,$2,$3,7)`, names[0], uid, item)
		// names[1] is legacy array-only storage; names[2] is an unattached upload.
		exec(`insert into market_photos(name,user_id,bytes) values ($1,$2,7),($3,$4,7)`, names[2], uid, names[3], other)
		exec(`insert into market_daily(user_id,day) values ($1,current_date)`, uid)
		exec(`insert into market_rules(user_id) values ($1)`, uid)
		exec(`insert into market_bans(user_id,until,reason,created_by) values ($1,now()+interval '1 day','fixture',$1),($2,now()+interval '1 day','fixture',$1)`, uid, other)
		exec(`insert into market_season_sends(user_id,season) values ($1,'launch')`, uid)
		exec(`insert into portfolio_settings(user_id,slug) values ($1,'launchuser')`, uid)
		exec(`insert into portfolio_items(user_id,kind,title) values ($1,'skill','fixture')`, uid)
		exec(`insert into portfolio_certificates(user_id,title,file_name,mime,bytes) values ($1,'fixture',$2,'application/pdf',16)`, uid, certFile)
		company = id(`insert into employers(owner_user_id,name,bin,website,contact_name,verified_by,status)
    values ($1,'Launch company','123456789012','https://example.org','Company contact',$1,'verified') returning id`, uid)
		exec(`insert into employer_members(employer_id,user_id,role,added_by) values ($1,$2,'owner',$2),($1,$3,'member',$2)`, company, uid, other)
		exec(`insert into employer_invites(code,employer_id,created_by,used_by,expires_at) values ('launchinvite',$1,$2,$2,now()+interval '1 day')`, company, uid)
		job := id(`insert into jobs(employer_id,created_by,title_kk,desc_kk,city,remote,pay,per,sched_kk,apply_kk,minor_ok)
    values ($1,$2,'Fixture job','A long enough fixture description','astana',true,100,'hour','flexible','Apply here',true) returning id`, company, uid)
		exec(`insert into applications(job_id,employer_id,user_id,shared_fields) values ($1,$2,$3,'{"name":"private"}')`, job, company, uid)
		exec(`insert into university_staff(user_id,university,granted_by) values ($1,'LAUNCH',$1),($2,'LAUNCH',$1)`, uid, other)
		exec(`insert into university_posts(university,author_id,kind,payload) values ('LAUNCH',$1,'announcement','{}')`, uid)
		exec(`insert into admin_content(kind,record,status,created_by,updated_by) values ('jobs','{}','hidden',$1,$1)`, uid)
		exec(`insert into feed_sources(id,kind,handle,name) values ('del-fixture','tg_public','del_fixture','Fixture')`)
		feedPost := id(`insert into feed_posts(source_id,external_id,url,text) values ('del-fixture','1','https://t.me/del_fixture/1','fixture') returning id`)
		exec(`insert into feed_items(post_id,source_id,status,category,data,title_norm,decided_by) values ($1,'del-fixture','rejected','other','{}','fixture',$2)`, feedPost, uid)
		exec(`insert into notify_prefs(user_id) values ($1)`, uid)
		exec(`insert into notify_outbox(user_id,category,text,not_before) values ($1,'events','fixture',now())`, uid)
		exec(`insert into notify_sends(user_id,category) values ($1,'events')`, uid)
		exec(`insert into notifications(user_id,category,text,link) values ($1,'events','fixture','/event/1'),($2,'events','control',null)`, uid, other)
		exec(`insert into push_subscriptions(user_id,endpoint,p256dh,auth) values ($1,'https://push.example/launch',repeat('a',87),repeat('b',22))`, uid)
		exec(`insert into task_reminders(user_id,task_key,title,due_at,h2_at) values ($1,'dlfixture','fixture',now()+interval '1 day',now()+interval '22 hours')`, uid)
		exec(`insert into mentor_meeting_notices(event_id,user_id) values ($1,$2)`, event, uid)
		exec(`insert into discount_checks(discount_id,user_id,worked) values ('d1',$1,true)`, uid)
		exec(`insert into revoked_sessions(sid,user_id,expires_at) values ('fixture-sid-1',$1,now()+interval '1 day')`, uid)
		exec(`update users set email='launch-delete@example.kz', email_verified_at=now(), google_sub='launch-delete-google-sub',
			platonus_subject=repeat('ab',32), university_verified_id='kazatu', university_verified_via='platonus', university_verified_at=now(),
			study_group='ИС-21', speciality='Информатика', profile_source='platonus', profile_imported_at=now() where id=$1`, uid)
		exec(`insert into platonus_links(user_id,host,login_mask,session_ciphertext) values ($1,'platonus.kazatu.kz','b.***li','v1:x:y')`, uid)
		exec(`insert into platonus_snapshots(user_id,kind,data) values ($1,'transcript','{"gpa":3.1}')`, uid)
		exec(`insert into platonus_sync(user_id,daily_at) values ($1,now())`, uid)
		exec(`insert into platonus_profile_fill(user_id,field,value) values ($1,'course','2')`, uid)
		exec(`insert into platonus_cert_requests(user_id,service_id,languages) values ($1,73,'{2}')`, uid)
		exec(`insert into user_passwords(user_id,hash) values ($1,'$argon2id$v=19$m=19456,t=2,p=1$c2FsdA$aGFzaA')`, uid)
		exec(`insert into auth_codes(user_id,purpose,email,code_hash,expires_at) values ($1,'reset_password','launch-delete@example.kz','\x00',now()+interval '15 minutes')`, uid)
		qz := id(`insert into quizzes(user_id,title,share_code) values ($1,'fixture','launchquiz') returning id`, uid)
		exec(`insert into quiz_attempts(quiz_id,user_id,score,max_score,percentage,correct_count,total) values ($1,$2,1,1,100,1,1)`, qz, uid)
		// quiz homework: given by the user, taken by the user
		hw := id(`insert into quiz_homework(quiz_id,owner_id,code,title,due_at) values ($1,$2,'DELHWK2345','fixture',now()+interval '1 day') returning id`, qz, uid)
		exec(`insert into quiz_homework_takers(homework_id,user_id) values ($1,$2)`, hw, uid)
		ha := id(`insert into quiz_homework_attempts(homework_id,user_id,score,max_score,percentage,correct_count,total) values ($1,$2,1,1,100,1,1) returning id`, hw, uid)
		exec(`insert into quiz_homework_answers(attempt_id,position,credit,is_correct) values ($1,1,1,true)`, ha)
		exec(`insert into quiz_media(name,user_id,quiz_id,kind,bytes) values ($1,$2,$3,'image',7)`, quizFile, uid, qz)
		exec(`insert into quiz_ai_usage(user_id,day,units) values ($1,current_date,1)`, uid)
		live := id(`insert into quiz_live_sessions(code,quiz_id,host_id,status) values ('123456',$1,$2,'finished') returning id`, qz, uid)
		exec(`insert into quiz_live_results(session_id,rank,nickname,user_id,score,correct) values ($1,1,'fixture',$2,10,1)`, live, uid)
		exec(`insert into points_wallets(user_id,coins,xp) values ($1,5,10),($2,5,0)`, uid, other)
		exec(`insert into xp_events(user_id,delta,reason,ref_type,ref_id,day) values ($1,10,'quiz','quiz','1',current_date)`, uid)
		exec(`insert into coin_ledger(user_id,delta,reason,ref_type,ref_id,actor_id,note,day)
    values ($1,5,'admin_adjust','admin_adjust','delete-fixture-1',$1,'fixture',current_date),($2,5,'admin_adjust','admin_adjust','delete-fixture-2',$1,'fixture',current_date)`, uid, other)
		exec(`insert into event_exhibitors(event_id,employer_id,booth,qr_secret,added_by) values ($1,$2,'A1',decode('00112233445566778899aabbccddeeff','hex'),$3)`, event, company, uid)
		exec(`insert into booth_checkins(event_id,employer_id,user_id) values ($1,$2,$3)`, event, company, uid)
		reward := id(`insert into rewards(kind,title_kk,title_ru,cost,created_by) values ('merch','Fixture','Fixture',5,$1) returning id`, uid)
		exec(`insert into reward_redemptions(user_id,reward_id,cost,idem_key,status,decided_by) values ($1,$3,5,'deletefixture1','approved',$1),($2,$3,5,'deletefixture2','approved',$1)`, uid, other, reward)
		cafe := id(`insert into cafes(name_kk,name_ru,created_by) values ('Fixture café','Fixture café',$1) returning id`, uid)
		exec(`insert into cafe_staff(cafe_id,user_id,role,added_by) values ($1,$2,'manager',$2),($1,$3,'barista',$2)`, cafe, uid, other)
		order := id(`insert into cafe_orders(cafe_id,user_id,items,total,pickup_at,pickup_code,payment_method,idem_key)
    values ($1,$2,'[{"itemId":1}]',50000,now(),'123','pickup','deletefixture1') returning id`, cafe, uid)
		exec(`insert into cafe_order_events(order_id,actor_id,actor_kind,kind) values ($1,$2,'student','created')`, order, uid)
		exec(`insert into cafe_kaspi_sessions(cafe_id,ciphertext,phone_hash,created_by) values ($1,'v1:x:y',repeat('a',64),$2)`, cafe, uid)
		// print shop: staff, a job with its file and audit, the shop's Kaspi session
		shop := id(`insert into print_shops(name_kk,name_ru,created_by) values ('Fixture print','Fixture print',$1) returning id`, uid)
		exec(`insert into print_staff(shop_id,user_id,role,added_by) values ($1,$2,'manager',$2),($1,$3,'operator',$2)`, shop, uid, other)
		pjob := id(`insert into print_jobs(shop_id,user_id,lines,total,pickup_code,payment_method,idem_key)
    values ($1,$2,'[{"kind":"goods"}]',30000,'123','pickup','deletefixture1') returning id`, shop, uid)
		exec(`insert into print_files(user_id,job_id,file_name,display_name,kind,bytes,sha256) values ($1,$2,$3,'fixture.pdf','pdf',10,repeat('a',64))`, uid, pjob, strings.Repeat("f", 32)+".pdf")
		exec(`insert into print_job_events(job_id,actor_id,actor_kind,kind) values ($1,$2,'student','created')`, pjob, uid)
		exec(`insert into print_kaspi_sessions(shop_id,ciphertext,phone_hash,created_by) values ($1,'v1:x:y',repeat('a',64),$2)`, shop, uid)
		// the Kaspi payment ledger: the student's payment attempt (anonymized, never deleted) and one the user resolved as an admin
		exec(`insert into kaspi_payments(shop_kind,shop_id,order_id,user_id,operation_id,amount,summary) values ('cafe',$1,$2,$3,'deletefixtureop1',50000,'{"items":[]}')`, cafe, order, uid)
		exec(`insert into kaspi_payments(shop_kind,shop_id,order_id,user_id,operation_id,amount,status,resolved_at,resolved_by,resolve_note)
    values ('print',$1,$2,$3,'deletefixtureop2',30000,'unverified',now(),$4,'fixture')`, shop, pjob, other, uid)
		// university voice: surveys, feedback tickets, wellbeing contacts
		survey := id(`insert into surveys(university,title,questions,marker_salt,created_by,anonymous) values ('LAUNCH','Fixture survey','[]',decode(repeat('ab',32),'hex'),$1,false) returning id`, uid)
		exec(`with r as (insert into survey_responses(survey_id,answers) values ($1,'{}') returning id) insert into survey_response_owners(response_id,user_id) select id,$2 from r`, survey, uid)
		rec := id(`insert into feedback_recipients(university,key,name_kk,name_ru) values ('LAUNCH','dean','Деканат','Деканат') returning id`)
		exec(`insert into feedback_recipient_staff(recipient_id,user_id) values ($1,$2)`, rec, uid)
		exec(`insert into feedback_tickets(recipient_id,category,body,anonymous,author_id,sla_due_at,created_at,updated_at) values ($1,'question','Fixture signed ticket',false,$2,now(),now(),now())`, rec, uid)
		anon := id(`insert into feedback_tickets(recipient_id,category,body,anonymous,token_hash,sla_due_at,created_at,updated_at) values ($1,'question','Fixture anonymous ticket',true,decode(repeat('cd',32),'hex'),now(),now(),now()) returning id`, rec)
		exec(`insert into feedback_messages(ticket_id,from_staff,staff_id,body,created_at) values ($1,true,$2,'Fixture reply',now())`, anon, uid)
		exec(`insert into wellbeing_contacts(university,name,place,updated_by) values ('LAUNCH','Fixture psychologist','Room 1',$1)`, uid)
		// community: lost & found, course Q&A, roommates
		lf := id(`insert into lostfound_posts(user_id,kind,category,title,happened_on,university) values ($1,'found','keys','Fixture keys',current_date,'LAUNCH') returning id`, other)
		exec(`insert into lostfound_posts(user_id,kind,category,title,happened_on,university) values ($1,'lost','bag','Fixture bag',current_date,'LAUNCH')`, uid)
		exec(`insert into lostfound_claims(post_id,claimant_id,message) values ($1,$2,'Fixture claim message')`, lf, uid)
		exec(`insert into lostfound_photos(name,user_id,bytes) values ($1,$2,7)`, strings.Repeat("e", 32)+".jpg", uid)
		q := id(`insert into qa_questions(user_id,university,subject_key,subject_name,title) values ($1,'LAUNCH','fixture','Fixture','Fixture question?') returning id`, other)
		exec(`insert into qa_answers(question_id,user_id,body) values ($1,$2,'Fixture answer')`, q, uid)
		exec(`insert into qa_questions(user_id,university,subject_key,subject_name,title,anonymous) values ($1,'LAUNCH','fixture','Fixture','My fixture question?',true)`, uid)
		exec(`insert into qa_votes(user_id,target_kind,target_id) values ($1,'question',$2)`, uid, q)
		exec(`insert into roommate_genders(user_id,gender) values ($1,'f')`, uid)
		// campus feed
		cp := id(`insert into campus_posts(user_id,university,kind,topic,title,poll_closes_at) values ($1,'LAUNCH','poll','food','Fixture campus poll',now() + interval '1 day') returning id`, other)
		exec(`insert into campus_poll_options(post_id,idx,label) values ($1,0,'A'),($1,1,'B')`, cp)
		exec(`insert into campus_poll_votes(post_id,user_id,idx) values ($1,$2,0)`, cp, uid)
		exec(`insert into campus_answers(post_id,user_id,body) values ($1,$2,'Fixture campus answer')`, cp, uid)
		exec(`insert into campus_posts(user_id,university,kind,topic,title,anonymous) values ($1,'LAUNCH','question','dorm','My fixture campus question',true)`, uid)
		exec(`insert into campus_votes(user_id,target_kind,target_id) values ($1,'post',$2)`, uid, cp)
		exec(`insert into campus_rules_ack(user_id) values ($1)`, uid)
		rl := id(`insert into roommate_listings(user_id,kind,housing,district,budget_min,budget_max,move_in,university) values ($1,'have_room','flat','Fixture',0,50000,current_date,'LAUNCH') returning id`, other)
		exec(`insert into roommate_listings(user_id,kind,housing,district,budget_min,budget_max,move_in,university) values ($1,'looking','flat','Fixture',0,50000,current_date,'LAUNCH')`, uid)
		exec(`insert into roommate_requests(listing_id,from_user) values ($1,$2)`, rl, uid)
		club := id(`insert into clubs(name_kk,university,created_by) values ('Fixture club','LAUNCH',$1) returning id`, uid)
		exec(`insert into club_admins(club_id,user_id,granted_by) values ($1,$2,$2),($1,$3,$2)`, club, uid, other)
		exec(`insert into club_members(club_id,user_id,status,decided_by) values ($1,$2,'member',$2),($1,$3,'member',$2)`, club, uid, other)
		exec(`insert into club_posts(club_id,author_id,body_kk,status) values ($1,$2,'fixture','published')`, club, uid)
		// study groups: the deleted starosta's group survives (another member becomes starosta), anonymized
		sg := id(`insert into study_groups(university,name,join_code,created_by) values ('LAUNCH','ВТ-00-1','DELFXK23',$1) returning id`, uid)
		exec(`insert into study_group_members(group_id,user_id,role) values ($1,$2,'starosta'),($1,$3,'member')`, sg, uid, other)
		exec(`insert into group_broadcasts(group_id,author_id,body) values ($1,$2,'fixture')`, sg, uid)
		// a poll in a starosta announcement, voted on by the user
		gb := id(`insert into group_broadcasts(group_id,author_id,body) values ($1,$2,'fixture poll') returning id`, sg, other)
		exec(`insert into group_broadcast_polls(broadcast_id,group_id,question,closes_at) values ($1,$2,'Fixture?',now()+interval '1 day')`, gb, sg)
		exec(`insert into group_poll_options(broadcast_id,idx,label) values ($1,0,'A'),($1,1,'B')`, gb)
		exec(`insert into group_poll_votes(broadcast_id,group_id,user_id,idx) values ($1,$2,$3,1)`, gb, sg, uid)
		// admin console: a scoped role granted to and by the user, a block, a day of activity
		exec(`insert into admin_grants(user_id,scope,granted_by,reason) values ($1,'moderator',$2,'fixture grant'),($2,'moderator',$1,'fixture grant')`, uid, other)
		exec(`insert into user_blocks(user_id,reason,blocked_by) values ($1,'fixture block',$2),($2,'fixture block',$1)`, uid, other)
		exec(`insert into user_active_days(user_id,day) values ($1,current_date)`, uid)
		exec(`insert into user_planning_days(user_id,day) values ($1,current_date)`, uid)
		// verified student status: own rows, a decision on someone else's request, card scans both ways
		exec(`insert into student_verifications(user_id,method,status,university,photo) values ($1,'manual','pending','LAUNCH',$2)`, uid, verifyFile)
		exec(`insert into student_verifications(user_id,method,status,university,reviewer_id,verified_at,expires_at) values ($1,'manual','verified','LAUNCH',$2,now(),now()+interval '30 days')`, other, uid)
		exec(`insert into student_verify_codes(user_id,university,email,code_hash,expires_at) values ($1,'LAUNCH','a@kazatu.edu.kz','\x00',now()+interval '1 hour')`, uid)
		exec(`insert into card_scans(user_id,scanner_id,purpose,verified) values ($1,$2,'check',false),($2,$1,'event',true)`, uid, other)
		// saved searches and their alerts
		ss := id(`insert into saved_searches(user_id,name,query) values ($1,'Fixture search','python') returning id`, uid)
		exec(`insert into saved_search_hits(user_id,item_key,search_id) values ($1,'jobs:fixture-1',$2)`, uid, ss)
		exec(`insert into saved_search_digests(user_id,day,items) values ($1,current_date,1)`, uid)
		// справка requests: own request, one handled for someone else, the university's list edited
		exec(`insert into doc_types(university,code,title_kk,title_ru,updated_by) values ('LAUNCH','study','Анықтама','Справка',$1)`, uid)
		dr := id(`insert into doc_requests(user_id,university,doc_type,title_kk,title_ru) values ($1,'LAUNCH','study','Анықтама','Справка') returning id`, uid)
		exec(`insert into doc_request_events(request_id,status,actor_id) values ($1,'requested',$2)`, dr, uid)
		dr2 := id(`insert into doc_requests(user_id,university,doc_type,title_kk,title_ru,status,handler_id) values ($1,'LAUNCH','study','Анықтама','Справка','in_progress',$2) returning id`, other, uid)
		exec(`insert into doc_request_events(request_id,status,actor_id) values ($1,'in_progress',$2)`, dr2, uid)
		// the book reader: a mark and the reading position
		exec(`insert into reader_annotations(user_id,file_id,id,page,kind,data,rev) values ($1,'374','fixturemark1',3,'bookmark','{"label":""}',1)`, uid)
		exec(`insert into reader_progress(user_id,file_id,page) values ($1,'374',3)`, uid)
		// exam simulators: a form the user imported and key-checked (published, so content is frozen), own attempt
		// with an annotation, a teacher score given on someone else's attempt, import batch, review row, asset, AI usage
		ef := id(`insert into exam_forms(exam_id,slug,title,source,rights_note,created_by) select id,'del-fixture','Fixture','siva_original','own',$1 from exams where code='sat' returning id`, uid)
		es := id(`insert into exam_sections(form_id,position,kind,title) values ($1,1,'math','Math') returning id`, ef)
		em := id(`insert into exam_modules(section_id,form_id,duration_sec) values ($1,$2,600) returning id`, es, ef)
		eg := id(`insert into exam_groups(module_id,form_id,position,layout) values ($1,$2,1,'single') returning id`, em, ef)
		ei := id(`insert into exam_items(form_id,module_id,group_id,position,number,type,review_status,key_checked_by,key_checked_at) values ($1,$2,$3,1,1,'mcq','approved',$4,now()) returning id`, ef, em, eg, uid)
		exec(`insert into exam_item_keys(item_id,form_id,key) values ($1,$2,'{"answer":"A"}')`, ei, ef)
		exec(`update exam_forms set status='published' where id=$1`, ef)
		exec(`insert into exam_item_reviews(item_id,actor_id,action) values ($1,$2,'key_ok')`, ei, uid)
		exec(`insert into exam_import_batches(exam_id,form_id,source_kind,created_by) select exam_id,$1,'bundle_json',$2 from exam_forms where id=$1`, ef, uid)
		exec(`insert into exam_assets(sha256,kind,mime,bytes,created_by) values (repeat('a',64),'image','image/png',10,$1)`, uid)
		ea := id(`insert into exam_attempts(user_id,form_id,exam_id,mode,active_session) select $1,id,exam_id,'full',gen_random_uuid() from exam_forms where id=$2 returning id`, uid, ef)
		exec(`insert into exam_annotations(attempt_id,user_id,client_id,item_id,kind,anchor) values ($1,$2,gen_random_uuid(),$3,'highlight','{}')`, ea, uid, ei)
		oa := id(`insert into exam_attempts(user_id,form_id,exam_id,mode,active_session) select $1,id,exam_id,'full',gen_random_uuid() from exam_forms where id=$2 returning id`, other, ef)
		exec(`insert into exam_scores(attempt_id,section_kind,source,reviewer_id) values ($1,'math','teacher',$2)`, oa, uid)
		exec(`insert into exam_ai_usage(user_id,day,units) values ($1,current_date,1)`, uid)
		// «Кітаптан сұра»: an own upload with a page and a passage (they cascade with it)
		nb := id(`insert into notebook_books(kind,owner_id,stored_name,title) values ('upload',$1,repeat('a',32)||'.pdf','Fixture notes') returning id`, uid)
		exec(`insert into notebook_pages(book_id,page,source,text) values ($1,1,'text','fixture')`, nb)
		exec(`insert into notebook_chunks(book_id,n,page,text,embedding) values ($1,0,1,'fixture',array_fill(0.1::real, array[64]))`, nb)
		// «Пәндерге пікір»: an own review with a tip in the queue, reported by another student
		exec(`insert into subject_reviews(user_id,ru_code,term,difficulty,usefulness,workload,tip,tip_status) values ($1,'PHIL 1101','2025-1',3,4,2,'Fixture tip','published')`, uid)
		exec(`insert into reports(target_kind,target_id,reporter_id,reason) select 'subject_review_tip',tip_key::text,$2,'fixture' from subject_reviews where user_id=$1`, uid, other)
		exec(`insert into doc_checklists(user_id,list_key,title,title_ru,done,total,changed_at) values ($1,'prog-sch-chevening','Chevening','Chevening','{passport}',3,now())`, uid)
		exec(`insert into doc_checklist_sync(user_id,pruned_through) values ($1,now())`, uid)
		exec(`insert into subject_review_changes(ru_code,user_id) values ('PHIL 1101',$1)`, uid)
		// official KATU timetable: the student's choice and an import run they (as an admin) started
		kg := id(`insert into study_groups(university,name,join_code,source) values ('Сейфуллин университеті','06-057-26-99','KATUDEL2','katu_official') returning id`)
		exec(`insert into katu_tt_follow(user_id,group_id,notify) values ($1,$2,true)`, uid, kg)
		exec(`insert into katu_tt_subgroup(user_id,group_id,subject_key,subgroup) values ($1,$2,'','A')`, uid, kg)
		exec(`insert into katu_tt_runs(trigger,by_user,status) values ('admin',$1,'ok')`, uid)
		// lesson reminders: the setting with the device timetable copy and one reminded class
		exec(`insert into lesson_remind_prefs(user_id,minutes,own_entries) values ($1,30,'[{"wd":0,"t":"08:00","end":"08:50","name":"Fixture","room":""}]')`, uid)
		exec(`insert into lesson_remind_sends(user_id,on_date,starts,subject) values ($1,current_date,'08:00','Fixture')`, uid)
		// the WhatsApp bot: a code, the binding, a dialog, a pending certificate, a reminded class, the owner's switches
		exec(`insert into wa_link_codes(code_hash,user_id,expires_at) values (decode(repeat('ab',32),'hex'),$1,now()+interval '10 minutes')`, uid)
		exec(`insert into wa_links(user_id,chat_hash,chat_enc) values ($1,decode(repeat('cd',32),'hex'),'v1:fixture')`, uid)
		exec(`insert into wa_sessions(chat_hash,user_id,state,expires_at) select chat_hash,user_id,'{}',now()+interval '10 minutes' from wa_links where user_id=$1`, uid)
		exec(`insert into wa_web_links(token_hash,user_id,chat_hash,expires_at) values (decode(repeat('ef',32),'hex'),$1,decode(repeat('cd',32),'hex'),now()+interval '10 minutes')`, uid)
		exec(`insert into wa_login_codes(user_id,chat_hash,code_hash,expires_at) values ($1,decode(repeat('cd',32),'hex'),decode(repeat('01',32),'hex'),now()+interval '5 minutes')`, uid)
		exec(`insert into wa_cert_pending(user_id,application_id) values ($1,7)`, uid)
		exec(`insert into wa_remind_sends(user_id,on_date,starts) values ($1,current_date,'08:00')`, uid)
		exec(`update wa_control set updated_by = $1`, uid)
		exec(`insert into wa_group_blocks(group_hash,created_by) values (repeat('a',24),$1)`, uid)
		// the assistant's durable memory: a message and a summary of the linked chat, a fact (all sealed text is a stand-in)
		exec(`insert into wa_mem_messages(kind,chat_hash,user_id,role,rev,body_enc,tokens,expires_at) select 'private',agent_chat_hash,user_id,'user',repeat('A',26),'v1:fixture',3,now()+interval '30 days' from wa_links where user_id=$1`, uid)
		exec(`insert into wa_mem_summaries(chat_hash,kind,user_id,rev,summary_enc,covered_through,expires_at) select agent_chat_hash,'private',user_id,repeat('A',26),'v1:fixture',1,now()+interval '30 days' from wa_links where user_id=$1`, uid)
		exec(`insert into wa_mem_facts(user_id,key,rev,value_enc,source) values ($1,'name',repeat('A',26),'v1:fixture','user')`, uid)
		// «Қате бар» on the campus map: an own report whose approved correction stays (unlinked)
		cr := id(`insert into campus_map_reports(user_id,target,target_name,reason) values ($1,'b1','Бас корпус','name') returning id`, uid)
		exec(`insert into campus_map_fixes(target,patch,report_id) values ('b1','{"note":"fixture"}',$1)`, cr)
		// social feed: an own post with an image, a comment that another student answered (it stays as «[deleted]»
		// without its author), a comment nobody answered, a reaction, a report and a followed topic
		exec(`insert into social_posts(kind,user_id,topic_id,body) values ('student',$1,(select id from social_topics where slug='general'),'Fixture social post'),
    ('student',$2,(select id from social_topics where slug='qa'),'Control social post')`, uid, other)
		exec(`insert into social_images(user_id,post_id,name,w,h,bytes) select $1,id,repeat('5',32)||'.jpg',10,10,100 from social_posts where user_id=$1`, uid)
		exec(`insert into social_comments(post_id,user_id,body) select id,$1,'Fixture comment with a reply' from social_posts where user_id=$2`, uid, other)
		exec(`insert into social_comments(post_id,parent_id,user_id,depth,body) select post_id,id,$2,1,'Control reply' from social_comments where user_id=$1`, uid, other)
		exec(`insert into social_comments(post_id,user_id,body) select id,$1,'Fixture comment without replies' from social_posts where user_id=$2`, uid, other)
		exec(`insert into social_reactions(user_id,post_id,kind,value) select $1,id,'vote',1 from social_posts where user_id=$2`, uid, other)
		exec(`insert into social_reports(reporter_id,post_id,reason) select $1,id,'spam' from social_posts where user_id=$2`, uid, other)
		exec(`insert into social_topic_follows(user_id,topic_id) select $1,id from social_topics where slug='grants'`, uid)
		// appeals: the student's own appeal of their removed post, and an appeal of the other student's post that
		// the student (an admin) decided (decided_by becomes null, the appeal stays)
		exec(`update social_posts set status='removed', removed_at=now(), mod_reason='spam' where user_id=$1`, uid)
		exec(`insert into social_appeals(user_id,post_id,note) select $1,id,'Fixture appeal' from social_posts where user_id=$1`, uid)
		exec(`insert into social_appeals(user_id,post_id,status,decided_by,decided_at) select $1,id,'upheld',$2,now() from social_posts where user_id=$1`, other, uid)
		exec(`insert into social_notify_last(user_id,post_id,sent_at) select $1,id,now() from social_posts where user_id=$2`, uid, other)
		exec(`insert into social_mutes(user_id,muted_user_id) values ($1,$2),($2,$1)`, uid, other)
		// a poll on the other student's post with the deleted student's vote (its counters follow the deletion)
		exec(`insert into social_polls(post_id,closes_at) select id,now()+interval '3 days' from social_posts where user_id=$1`, other)
		exec(`insert into social_poll_options(post_id,position,text) select id,0,'Fixture option' from social_posts where user_id=$1`, other)
		exec(`insert into social_poll_votes(post_id,user_id,option_id) select o.post_id,$1,o.id from social_poll_options o join social_posts s on s.id=o.post_id where s.user_id=$2`, uid, other)
		// «Сен үшін»: what was logged and learned about the student, and their feed session
		exec(`insert into social_impressions(user_id,post_id,session_id,dwell_ms) select $1,id,gen_random_uuid(),1500 from social_posts where user_id=$2`, uid, other)
		exec(`insert into social_feedback(user_id,kind,post_id) select $1,'not_interested',id from social_posts where user_id=$2`, uid, other)
		exec(`insert into social_user_topic_aff(user_id,topic_id,score) select $1,id,1 from social_topics where slug='grants'`, uid)
		exec(`insert into social_user_author_aff(user_id,target,score) values ($1,'u:'||$2::bigint,1)`, uid, other)
		// another student's learned taste for the deleted author goes too; for anyone else it stays
		exec(`insert into social_user_author_aff(user_id,target,score) values ($2,'u:'||$1::bigint,1),($2,'ch:1',1)`, uid, other)
		exec(`insert into social_feed_sessions(id,user_id,algo,ids,sources,reasons,propensity) values (gen_random_uuid(),$1,'rec_v1','{}','{}','{}','{}')`, uid)
		cwSpace := id(`insert into coworking_spaces(slug,name_kk,name_ru,open_hour,close_hour) values ('del-fixture','Fixture','Fixture',9,18) returning id`)
		cwSeat := id(`insert into coworking_seats(space_id,label,capacity,x,y,w,h,qr_token) values ($1,'A1',1,0,0,10,10,repeat('q',22)) returning id`, cwSpace)
		exec(`insert into coworking_bookings(seat_id,user_id,starts_at,ends_at,booking_date,party_size,checkin_deadline)
			values ($1,$2,'2026-12-10 10:00+05','2026-12-10 11:00+05','2026-12-10',1,'2026-12-10 10:15+05'),
			($1,$3,'2026-12-10 11:00+05','2026-12-10 12:00+05','2026-12-10',1,'2026-12-10 11:15+05')`, cwSeat, uid, other)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	refs := populatedUserReferences(t, uid)
	if len(refs) < 40 {
		t.Fatalf("unexpectedly incomplete catalog scan: %d", len(refs))
	}
	w := launchRequest(t, "DELETE", "/api/me", `{"confirm":"DELETE"}`, uid)
	if w.Code != 200 {
		t.Fatalf("delete: %d %s", w.Code, w.Body)
	}
	if launchCount(t, `select count(*) from users where id=$1`, uid) != 0 {
		t.Fatal("user survived")
	}
	if launchCount(t, `select count(*) from users where google_sub='launch-delete-google-sub'`) != 0 {
		t.Fatal("linked Google account survived")
	}
	if launchCount(t, `select count(*) from users where platonus_subject=repeat('ab',32)`) != 0 {
		t.Fatal("linked Platonus account survived")
	}
	for _, ref := range refs {
		table := pgx.Identifier{ref.Schema, ref.Table}.Sanitize()
		column := pgx.Identifier{ref.Column}.Sanitize()
		if launchCount(t, "select count(*) from "+table+" where "+column+"=$1", uid) != 0 {
			t.Errorf("%s.%s retained deleted id", ref.Table, ref.Column)
		}
		survivors := 0
		for _, raw := range ref.Rows {
			var full map[string]json.RawMessage
			if err := json.Unmarshal(raw, &full); err != nil {
				t.Fatal(err)
			}
			key := map[string]json.RawMessage{}
			for _, k := range ref.Keys {
				key[k] = full[k]
			}
			pk, _ := json.Marshal(key)
			exists := launchCount(t, "select count(*) from "+table+" t where to_jsonb(t) @> $1::jsonb", string(pk))
			if ref.Rule == "c" && exists != 0 {
				t.Errorf("%s.%s cascade row survived: %s", ref.Table, ref.Column, pk)
			}
			if ref.Rule == "n" && exists != 0 {
				survivors++
				if ref.Table == "employers" && ref.Column == "owner_user_id" {
					continue
				} // intentional ownership hand-over
				if launchCount(t, "select count(*) from "+table+" t where to_jsonb(t) @> $1::jsonb and "+column+" is null", string(pk)) != 1 {
					t.Errorf("%s.%s surviving row not anonymized", ref.Table, ref.Column)
				}
			}
		}
		if ref.Rule == "n" && survivors == 0 {
			t.Errorf("%s.%s: no surviving fixture proves SET NULL", ref.Table, ref.Column)
		}
	}
	for _, name := range names[:3] {
		if _, err := os.Stat(filepath.Join(market.UploadDir(), name)); !os.IsNotExist(err) {
			t.Errorf("deleted user's file survived: %s %v", name, err)
		}
	}
	if _, err := os.Stat(lfFile); !os.IsNotExist(err) {
		t.Errorf("deleted user's lost & found photo survived: %v", err)
	}
	if _, err := os.Stat(filepath.Join(portfolio.CertDir(), certFile)); !os.IsNotExist(err) {
		t.Errorf("deleted user's certificate file survived: %v", err)
	}
	if _, err := os.Stat(filepath.Join(verify.PhotoDir(), verifyFile)); !os.IsNotExist(err) {
		t.Errorf("deleted user's student-ID photo survived: %v", err)
	}
	if _, err := os.Stat(filepath.Join(quiz.UploadDir(), quizFile)); !os.IsNotExist(err) {
		t.Errorf("deleted user's quiz media survived: %v", err)
	}
	if _, err := os.Stat(filepath.Join(market.UploadDir(), names[3])); err != nil {
		t.Fatal("another user's file was deleted", err)
	}
	if launchCount(t, `select count(*) from employers where id=$1 and owner_user_id=$2 and status='verified'`, company, other) != 1 {
		t.Fatal("company not transferred to remaining member")
	}
	if launchCount(t, `select count(*) from employer_members where employer_id=$1 and user_id=$2 and role='owner'`, company, other) != 1 {
		t.Fatal("membership not transferred")
	}
	if launchCount(t, `select count(*) from study_group_members m join study_groups g on g.id=m.group_id where g.join_code='DELFXK23' and m.user_id=$1 and m.role='starosta'`, other) != 1 {
		t.Fatal("group left without a starosta after the starosta's account was deleted")
	}
	for _, tbl := range []string{"platonus_snapshots", "platonus_sync", "platonus_profile_fill"} {
		if launchCount(t, "select count(*) from "+tbl+" where user_id=$1", uid) != 0 {
			t.Errorf("deleted user's %s survived", tbl)
		}
	}
	if launchCount(t, `select count(*) from reports where target_kind='subject_review_tip' and reporter_id=$1`, other) != 0 {
		t.Error("reports on the deleted student's subject review tip survived")
	}
	if launchCount(t, `select count(*) from social_comments where user_id is null and body='[deleted]' and status='removed'`) != 1 {
		t.Error("the deleted student's answered comment did not stay as a placeholder")
	}
	if launchCount(t, `select count(*) from social_comments where body like 'Fixture comment%'`) != 0 {
		t.Error("the deleted student's comment text survived")
	}
	if launchCount(t, `select count(*) from social_posts where user_id=$1 and up=0 and comments=1`, other) != 1 {
		t.Error("social counters did not follow the deleted student's vote and comments")
	}
	if launchCount(t, `select count(*) from social_polls p join social_posts s on s.id=p.post_id join social_poll_options o on o.post_id=p.post_id
		where s.user_id=$1 and p.total=0 and o.votes=0`, other) != 1 {
		t.Error("poll counters did not follow the deleted student's vote")
	}
	if launchCount(t, `select count(*) from social_user_author_aff where target='u:'||$1::bigint`, uid) != 0 {
		t.Error("another student's affinity to the deleted author survived")
	}
	if launchCount(t, `select count(*) from social_user_author_aff where user_id=$1 and target='ch:1'`, other) != 1 {
		t.Error("another student's other affinity was removed")
	}
	if launchCount(t, `select count(*) from reminders where user_id=$1`, other) != 1 {
		t.Fatal("another user's data removed")
	}
	if w := launchRequest(t, "GET", "/api/me/export", "", uid); w.Code != 401 {
		t.Fatal("deleted user's session survived", w.Code)
	}
	t.Logf("Proved deletion/anonymization of populated rows across %d user foreign keys", len(refs))
}

func TestAccountDeletionRefusesPhotoFailureAndClosesOwnerlessCompany(t *testing.T) {
	allFeatures(t)
	testdb.Need(t)
	uid := launchUser(t, "student")
	ctx := context.Background()
	t.Setenv("UPLOAD_DIR", t.TempDir())
	name := strings.Repeat("e", 32) + ".jpg"
	// A nonempty directory at the file path deterministically produces a removal error,
	// including when tests run as root (chmod-based tests do not).
	path := filepath.Join(market.UploadDir(), name)
	if err := os.MkdirAll(path, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "blocked"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	launchExec(t, `insert into market_photos(name,user_id,bytes) values ($1,$2,1)`, name, uid)
	if err := me.Delete(ctx, uid); err == nil {
		t.Fatal("deletion ignored file failure")
	}
	if launchCount(t, `select count(*) from users where id=$1`, uid) != 1 {
		t.Fatal("failed deletion committed")
	}
	if err := os.Remove(filepath.Join(path, "blocked")); err != nil {
		t.Fatal(err)
	}
	var company int64
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `insert into employers(owner_user_id,name,bin,website,contact_name,status) values ($1,'Ownerless','987654321012','https://example.org','Contact','verified') returning id`, uid).Scan(&company); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `insert into employer_members(employer_id,user_id,role) values ($1,$2,'owner')`, company, uid)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := me.Delete(ctx, uid); err != nil {
		t.Fatal("retry failed", err)
	}
	if launchCount(t, `select count(*) from employers where id=$1 and owner_user_id is null and status='closed'`, company) != 1 {
		t.Fatal("ownerless company not closed")
	}
}
