-- =============================================================================
-- dear-baby 数据库约束/行为测试
-- 前置：已在空库按顺序执行 000001~000017 迁移。
-- 用法：psql -v ON_ERROR_STOP=0 -f constraints_test.sql
-- 判定：输出全部为 PASS；出现 FAILED 或 ERROR 即失败。
-- =============================================================================
\set ON_ERROR_STOP off
\pset pager off

-- ============ seed ============
INSERT INTO families (id, family_code, name, super_admin_email, status) VALUES
 ('11111111-1111-1111-1111-111111111111','100001','Family A','a@example.com','active'),
 ('22222222-2222-2222-2222-222222222222','100002','Family B','b@example.com','active');

INSERT INTO members (id, family_id, username, role, password_hash) VALUES
 ('aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa','11111111-1111-1111-1111-111111111111','妈妈','super_admin','x'),
 ('bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb','22222222-2222-2222-2222-222222222222','爸爸','super_admin','y');

INSERT INTO babies (id, family_id, nickname, birthday, privacy_consent_at, privacy_consent_member_id) VALUES
 ('cccccccc-cccc-cccc-cccc-cccccccccccc','11111111-1111-1111-1111-111111111111','宝宝A','2025-01-01', now(), 'aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa'),
 ('dddddddd-dddd-dddd-dddd-dddddddddddd','22222222-2222-2222-2222-222222222222','宝宝B','2025-01-01', now(), 'bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb');

INSERT INTO admin_users (id, name, email, role, password_hash)
VALUES ('eeeeeeee-eeee-eeee-eeee-eeeeeeeeeeee','Admin','admin@example.com','platform_super','x');

-- valid care record sanity
INSERT INTO care_records (id, family_id, baby_id, creator_id, category, sub_type, start_time, status, detail_payload)
VALUES ('99999999-9999-9999-9999-999999999999','11111111-1111-1111-1111-111111111111','cccccccc-cccc-cccc-cccc-cccccccccccc','aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa','feeding','bottle', now(), 'completed', '{"amount_ml":90}');
\echo 'SANITY valid care record inserted'

-- ============ expected failures ============
\echo 'T1 cross-family care record'
DO $$ BEGIN
  BEGIN
    INSERT INTO care_records (id, family_id, baby_id, creator_id, category, sub_type, start_time, detail_payload)
    VALUES (gen_random_uuid(),'11111111-1111-1111-1111-111111111111','dddddddd-dddd-dddd-dddd-dddddddddddd','aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa','feeding','bottle', now(), '{}');
    RAISE EXCEPTION 'FAILED: cross-family care record accepted';
  EXCEPTION WHEN foreign_key_violation THEN RAISE NOTICE 'PASS rejected cross-family';
  END;
END $$;

\echo 'T2 category/sub_type mismatch'
DO $$ BEGIN
  BEGIN
    INSERT INTO care_records (id, family_id, baby_id, creator_id, category, sub_type, start_time, detail_payload)
    VALUES (gen_random_uuid(),'11111111-1111-1111-1111-111111111111','cccccccc-cccc-cccc-cccc-cccccccccccc','aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa','feeding','poop', now(), '{}');
    RAISE EXCEPTION 'FAILED: feeding/poop accepted';
  EXCEPTION WHEN check_violation THEN RAISE NOTICE 'PASS rejected category/sub_type mismatch';
  END;
END $$;

\echo 'T3 feeding in_progress'
DO $$ BEGIN
  BEGIN
    INSERT INTO care_records (id, family_id, baby_id, creator_id, category, sub_type, start_time, status, detail_payload)
    VALUES (gen_random_uuid(),'11111111-1111-1111-1111-111111111111','cccccccc-cccc-cccc-cccc-cccccccccccc','aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa','feeding','bottle', now(), 'in_progress', '{}');
    RAISE EXCEPTION 'FAILED: feeding in_progress accepted';
  EXCEPTION WHEN check_violation THEN RAISE NOTICE 'PASS rejected feeding in_progress';
  END;
END $$;

\echo 'T4 completed sleep with end_time NULL'
DO $$ BEGIN
  BEGIN
    INSERT INTO care_records (id, family_id, baby_id, creator_id, category, sub_type, start_time, status, detail_payload)
    VALUES (gen_random_uuid(),'11111111-1111-1111-1111-111111111111','cccccccc-cccc-cccc-cccc-cccccccccccc','aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa','sleep','nap', now(), 'completed', '{}');
    RAISE EXCEPTION 'FAILED: completed sleep without end_time accepted';
  EXCEPTION WHEN check_violation THEN RAISE NOTICE 'PASS rejected completed sleep without end_time';
  END;
END $$;

\echo 'T5 in_progress sleep with end_time'
DO $$ BEGIN
  BEGIN
    INSERT INTO care_records (id, family_id, baby_id, creator_id, category, sub_type, start_time, end_time, status, detail_payload)
    VALUES (gen_random_uuid(),'22222222-2222-2222-2222-222222222222','dddddddd-dddd-dddd-dddd-dddddddddddd','bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb','sleep','nap', now(), now(), 'in_progress', '{}');
    RAISE EXCEPTION 'FAILED: in_progress sleep with end_time accepted';
  EXCEPTION WHEN check_violation THEN RAISE NOTICE 'PASS rejected in_progress sleep with end_time';
  END;
END $$;

\echo 'T6 non-sleep with end_time'
DO $$ BEGIN
  BEGIN
    INSERT INTO care_records (id, family_id, baby_id, creator_id, category, sub_type, start_time, end_time, detail_payload)
    VALUES (gen_random_uuid(),'22222222-2222-2222-2222-222222222222','dddddddd-dddd-dddd-dddd-dddddddddddd','bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb','diaper','pee', now(), now(), '{}');
    RAISE EXCEPTION 'FAILED: non-sleep with end_time accepted';
  EXCEPTION WHEN check_violation THEN RAISE NOTICE 'PASS rejected non-sleep end_time';
  END;
END $$;

\echo 'T7 future birthday'
DO $$ BEGIN
  BEGIN
    UPDATE babies SET birthday = '2099-01-01' WHERE id='cccccccc-cccc-cccc-cccc-cccccccccccc';
    RAISE EXCEPTION 'FAILED: future birthday accepted';
  EXCEPTION WHEN check_violation THEN RAISE NOTICE 'PASS rejected future birthday';
  END;
END $$;

\echo 'T8 family email case duplicate'
DO $$ BEGIN
  BEGIN
    INSERT INTO families (family_code, name, super_admin_email) VALUES ('100003','Family C','A@EXAMPLE.COM');
    RAISE EXCEPTION 'FAILED: case-variant family email accepted';
  EXCEPTION WHEN unique_violation THEN RAISE NOTICE 'PASS rejected case-variant family email';
  END;
END $$;

\echo 'T9 admin email case duplicate'
DO $$ BEGIN
  BEGIN
    INSERT INTO admin_users (name, email, role, password_hash) VALUES ('Admin2','ADMIN@EXAMPLE.COM','ops','x');
    RAISE EXCEPTION 'FAILED: case-variant admin email accepted';
  EXCEPTION WHEN unique_violation THEN RAISE NOTICE 'PASS rejected case-variant admin email';
  END;
END $$;

\echo 'T10 duplicate vaccine dose'
DO $$
DECLARE cat UUID;
BEGIN
  SELECT id INTO cat FROM vaccine_catalog WHERE code='hepb';
  INSERT INTO vaccine_records (family_id,baby_id,catalog_id,vaccine_name,dose_number,total_doses,scheduled_date)
  VALUES ('11111111-1111-1111-1111-111111111111','cccccccc-cccc-cccc-cccc-cccccccccccc',cat,'乙肝疫苗',1,3,'2025-01-01');
  BEGIN
    INSERT INTO vaccine_records (family_id,baby_id,catalog_id,vaccine_name,dose_number,total_doses,scheduled_date)
    VALUES ('11111111-1111-1111-1111-111111111111','cccccccc-cccc-cccc-cccc-cccccccccccc',cat,'乙肝疫苗',1,3,'2025-01-01');
    RAISE EXCEPTION 'FAILED: duplicate vaccine dose accepted';
  EXCEPTION WHEN unique_violation THEN RAISE NOTICE 'PASS rejected duplicate vaccine dose';
  END;
END $$;

\echo 'T11 custom tag limit 20'
DO $$
DECLARE i INT;
BEGIN
  FOR i IN 1..20 LOOP
    INSERT INTO family_custom_tags (family_id,name,created_by_id)
    VALUES ('22222222-2222-2222-2222-222222222222','标签'||i,'bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb');
  END LOOP;
  BEGIN
    INSERT INTO family_custom_tags (family_id,name,created_by_id)
    VALUES ('22222222-2222-2222-2222-222222222222','标签21','bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb');
    RAISE EXCEPTION 'FAILED: 21st tag accepted';
  EXCEPTION WHEN check_violation THEN RAISE NOTICE 'PASS rejected 21st tag';
  END;
END $$;

\echo 'T12 preset tag name'
DO $$ BEGIN
  BEGIN
    INSERT INTO family_custom_tags (family_id,name) VALUES ('11111111-1111-1111-1111-111111111111','体温');
    RAISE EXCEPTION 'FAILED: preset tag name accepted';
  EXCEPTION WHEN check_violation THEN RAISE NOTICE 'PASS rejected preset tag name';
  END;
END $$;

\echo 'T13 pool_min > pool_max'
DO $$ BEGIN
  BEGIN
    INSERT INTO db_connection_configs (host,db_name,db_user,pool_min,pool_max,secret_ref)
    VALUES ('db','probe','u',200,10,'env:X');
    RAISE EXCEPTION 'FAILED: pool_min>pool_max accepted';
  EXCEPTION WHEN check_violation THEN RAISE NOTICE 'PASS rejected pool bounds';
  END;
END $$;

\echo 'T14 second active storage config'
DO $$
BEGIN
  INSERT INTO storage_configs (bucket,endpoint,region,secret_ref) VALUES ('b1','e1','r1','env:S');
  BEGIN
    INSERT INTO storage_configs (bucket,endpoint,region,secret_ref) VALUES ('b2','e2','r2','env:S');
    RAISE EXCEPTION 'FAILED: second active storage config accepted';
  EXCEPTION WHEN unique_violation THEN RAISE NOTICE 'PASS rejected second active storage config';
  END;
END $$;

\echo 'T15 ops self-approval'
DO $$ BEGIN
  BEGIN
    INSERT INTO ops_requests (request_type,reason,status,requested_by,approved_by,approved_at)
    VALUES ('service_restart','need restart','approved','eeeeeeee-eeee-eeee-eeee-eeeeeeeeeeee','eeeeeeee-eeee-eeee-eeee-eeeeeeeeeeee', now());
    RAISE EXCEPTION 'FAILED: self approval accepted';
  EXCEPTION WHEN check_violation THEN RAISE NOTICE 'PASS rejected self approval';
  END;
END $$;

\echo 'T16 audit log update/delete'
DO $$
BEGIN
  INSERT INTO audit_logs (actor_type,actor_label,module,target_label,action,risk_level)
  VALUES ('admin','Admin','config','target','test','low');
  BEGIN
    UPDATE audit_logs SET action='hacked' WHERE action='test';
    RAISE EXCEPTION 'FAILED: audit UPDATE accepted';
  EXCEPTION WHEN insufficient_privilege THEN RAISE NOTICE 'PASS rejected audit UPDATE';
  END;
  BEGIN
    DELETE FROM audit_logs WHERE action='test';
    RAISE EXCEPTION 'FAILED: audit DELETE accepted';
  EXCEPTION WHEN insufficient_privilege THEN RAISE NOTICE 'PASS rejected audit DELETE';
  END;
END $$;

\echo 'T17 invite revoked consistency'
DO $$ BEGIN
  BEGIN
    INSERT INTO invite_tokens (token_hash,token_preview,family_id,member_id,expires_at,is_revoked,revoked_at)
    VALUES (repeat('a',64),'prev','11111111-1111-1111-1111-111111111111','aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa', now()+interval '1 day', TRUE, NULL);
    RAISE EXCEPTION 'FAILED: revoked without revoked_at accepted';
  EXCEPTION WHEN check_violation THEN RAISE NOTICE 'PASS rejected revoked/revoked_at drift';
  END;
END $$;

\echo 'T18 password reset used/used_at drift'
DO $$ BEGIN
  BEGIN
    INSERT INTO password_reset_links (reset_no,family_id,member_id,temp_password_hash,token_hash,expires_at,reason,status,used_at,created_by)
    VALUES ('R1','11111111-1111-1111-1111-111111111111','aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa','h',repeat('b',64), now()+interval '1 day','forgot_password','used',NULL,'eeeeeeee-eeee-eeee-eeee-eeeeeeeeeeee');
    RAISE EXCEPTION 'FAILED: used without used_at accepted';
  EXCEPTION WHEN check_violation THEN RAISE NOTICE 'PASS rejected used/used_at drift';
  END;
END $$;

\echo 'T19 vaccine catalog NULL code'
DO $$ BEGIN
  BEGIN
    INSERT INTO vaccine_catalog (code,name,total_doses,recommended_age_desc) VALUES (NULL,'X',1,'d');
    RAISE EXCEPTION 'FAILED: NULL catalog code accepted';
  EXCEPTION WHEN not_null_violation THEN RAISE NOTICE 'PASS rejected NULL catalog code';
  END;
END $$;

\echo 'T20 care start_time future'
DO $$ BEGIN
  BEGIN
    INSERT INTO care_records (id,family_id,baby_id,creator_id,category,sub_type,start_time,detail_payload)
    VALUES (gen_random_uuid(),'22222222-2222-2222-2222-222222222222','dddddddd-dddd-dddd-dddd-dddddddddddd','bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb','feeding','bottle', now()+interval '2 hours','{}');
    RAISE EXCEPTION 'FAILED: future start_time accepted';
  EXCEPTION WHEN check_violation THEN RAISE NOTICE 'PASS rejected future start_time';
  END;
END $$;

\echo 'T21 ops approved timeline'
DO $$ BEGIN
  BEGIN
    INSERT INTO ops_requests (request_type,reason,status,requested_by)
    VALUES ('service_restart','x','approved','eeeeeeee-eeee-eeee-eeee-eeeeeeeeeeee');
    RAISE EXCEPTION 'FAILED: approved without approver accepted';
  EXCEPTION WHEN check_violation THEN RAISE NOTICE 'PASS rejected approval timeline';
  END;
END $$;

\echo 'T22 storage object cross-bucket key / scope'
DO $$ BEGIN
  INSERT INTO storage_objects (family_id,object_key,bucket,purpose,content_type,size_bytes)
  VALUES ('22222222-2222-2222-2222-222222222222','dup/key','bucket-a','baby_avatar','image/png',10);
  BEGIN
    INSERT INTO storage_objects (family_id,object_key,bucket,purpose,content_type,size_bytes)
    VALUES ('22222222-2222-2222-2222-222222222222','dup/key','bucket-b','baby_avatar','image/png',10);
    RAISE NOTICE 'PASS same key different bucket allowed';
  EXCEPTION WHEN unique_violation THEN RAISE EXCEPTION 'FAILED: same key different bucket rejected';
  END;
  BEGIN
    INSERT INTO storage_objects (family_id,object_key,bucket,purpose,content_type,size_bytes)
    VALUES ('22222222-2222-2222-2222-222222222222','dup/key','bucket-a','baby_avatar','image/png',10);
    RAISE EXCEPTION 'FAILED: same bucket+key accepted';
  EXCEPTION WHEN unique_violation THEN RAISE NOTICE 'PASS rejected same bucket+key';
  END;
  BEGIN
    INSERT INTO storage_objects (family_id,object_key,bucket,purpose,content_type,size_bytes)
    VALUES (NULL,'sys/key','bucket-a','baby_avatar','image/png',10);
    RAISE EXCEPTION 'FAILED: system-scoped baby_avatar accepted';
  EXCEPTION WHEN check_violation THEN RAISE NOTICE 'PASS rejected system-scoped avatar';
  END;
END $$;

\echo 'T23 avatar cross-family rejected'
DO $$
DECLARE obj UUID;
BEGIN
  SELECT id INTO obj FROM storage_objects WHERE object_key='dup/key' AND bucket='bucket-a';
  BEGIN
    UPDATE babies SET avatar_object_id = obj WHERE id='cccccccc-cccc-cccc-cccc-cccccccccccc';
    RAISE EXCEPTION 'FAILED: cross-family avatar accepted';
  EXCEPTION WHEN foreign_key_violation THEN RAISE NOTICE 'PASS rejected cross-family avatar';
  END;
END $$;

\echo 'T24 feedback screenshots max 4'
DO $$
DECLARE t UUID; i INT; o UUID;
BEGIN
  INSERT INTO feedback_tickets (id,family_id,member_id,ticket_no,category,content)
  VALUES ('55555555-5555-5555-5555-555555555555','22222222-2222-2222-2222-222222222222','bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb','T-1','record_bug','x')
  RETURNING id INTO t;
  FOR i IN 1..4 LOOP
    INSERT INTO storage_objects (family_id,object_key,bucket,purpose,content_type,size_bytes)
    VALUES ('22222222-2222-2222-2222-222222222222','shot/'||i,'bucket-a','feedback_screenshot','image/png',10)
    RETURNING id INTO o;
    INSERT INTO feedback_screenshots (ticket_id,storage_object_id,family_id,sort_order) VALUES (t,o,'22222222-2222-2222-2222-222222222222',i-1);
  END LOOP;
  INSERT INTO storage_objects (family_id,object_key,bucket,purpose,content_type,size_bytes)
  VALUES ('22222222-2222-2222-2222-222222222222','shot/5','bucket-a','feedback_screenshot','image/png',10)
  RETURNING id INTO o;
  BEGIN
    INSERT INTO feedback_screenshots (ticket_id,storage_object_id,family_id,sort_order) VALUES (t,o,'22222222-2222-2222-2222-222222222222',4);
    RAISE EXCEPTION 'FAILED: 5th screenshot accepted';
  EXCEPTION WHEN check_violation THEN RAISE NOTICE 'PASS rejected 5th screenshot';
  END;
END $$;

-- ============ expected success / behavior ============
\echo 'T25 version bump + clock_timestamp'
DO $$
DECLARE v INT; u TIMESTAMPTZ;
BEGIN
  PERFORM pg_sleep(1.1);
  UPDATE members SET last_active_at = now() WHERE id='bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb';
  SELECT version, updated_at INTO v, u FROM members WHERE id='bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb';
  IF v <> 2 THEN RAISE EXCEPTION 'FAILED: version=% (expected 2)', v; END IF;
  IF u < clock_timestamp() - interval '0.5 second' THEN RAISE EXCEPTION 'FAILED: updated_at stale'; END IF;
  RAISE NOTICE 'PASS version=% and clock_timestamp updated_at', v;
END $$;

\echo 'T26 sync index includes id'
DO $$
DECLARE def TEXT;
BEGIN
  SELECT indexdef INTO def FROM pg_indexes WHERE indexname='idx_care_records_sync';
  IF def IS NULL OR def NOT LIKE '%(family_id, updated_at, id)%' THEN
    RAISE EXCEPTION 'FAILED: sync index def = %', def;
  END IF;
  RAISE NOTICE 'PASS sync index: %', def;
END $$;

\echo 'T27 hard delete family A cascades'
DO $$
DECLARE n INT; obj UUID;
BEGIN
  INSERT INTO storage_objects (family_id,object_key,bucket,purpose,content_type,size_bytes)
  VALUES ('11111111-1111-1111-1111-111111111111','family-a/avatar','bucket-a','baby_avatar','image/png',10)
  RETURNING id INTO obj;
  UPDATE babies SET avatar_object_id = obj WHERE id='cccccccc-cccc-cccc-cccc-cccccccccccc';

  DELETE FROM families WHERE id='11111111-1111-1111-1111-111111111111';
  SELECT count(*) INTO n FROM members WHERE family_id='11111111-1111-1111-1111-111111111111';
  IF n <> 0 THEN RAISE EXCEPTION 'FAILED: members left after hard delete'; END IF;
  SELECT count(*) INTO n FROM babies WHERE family_id='11111111-1111-1111-1111-111111111111';
  IF n <> 0 THEN RAISE EXCEPTION 'FAILED: babies left after hard delete'; END IF;
  SELECT count(*) INTO n FROM care_records WHERE family_id='11111111-1111-1111-1111-111111111111';
  IF n <> 0 THEN RAISE EXCEPTION 'FAILED: care_records left after hard delete'; END IF;
  SELECT count(*) INTO n FROM vaccine_records WHERE family_id='11111111-1111-1111-1111-111111111111';
  IF n <> 0 THEN RAISE EXCEPTION 'FAILED: vaccine_records left after hard delete'; END IF;
  SELECT count(*) INTO n FROM storage_objects WHERE id=obj;
  IF n <> 0 THEN RAISE EXCEPTION 'FAILED: storage_objects left after hard delete'; END IF;
  RAISE NOTICE 'PASS hard delete cascaded';
END $$;

\echo 'T28 audit purge helper works'
DO $$
DECLARE n BIGINT;
BEGIN
  INSERT INTO audit_logs (actor_type,actor_label,module,target_label,action,risk_level,created_at)
  VALUES ('system','sys','config','t','old','low', clock_timestamp() - interval '200 days');
  n := purge_audit_logs_before(clock_timestamp() - interval '180 days');
  IF n < 1 THEN RAISE EXCEPTION 'FAILED: purge deleted %', n; END IF;
  RAISE NOTICE 'PASS purged % old audit rows', n;
END $$;

\echo 'T29 care tombstone / deleted_at drift'
DO $$ BEGIN
  BEGIN
    INSERT INTO care_records (id,family_id,baby_id,creator_id,category,sub_type,start_time,detail_payload,is_deleted,deleted_at)
    VALUES (gen_random_uuid(),'22222222-2222-2222-2222-222222222222','dddddddd-dddd-dddd-dddd-dddddddddddd','bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb','feeding','bottle',now(),'{}',TRUE,NULL);
    RAISE EXCEPTION 'FAILED: care tombstone drift accepted';
  EXCEPTION WHEN check_violation THEN RAISE NOTICE 'PASS rejected care tombstone drift';
  END;
END $$;

\echo 'T30 member is_active / disabled_at drift'
DO $$ BEGIN
  BEGIN
    UPDATE members SET is_active=FALSE, disabled_at=NULL WHERE id='bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb';
    RAISE EXCEPTION 'FAILED: member disable drift accepted';
  EXCEPTION WHEN check_violation THEN RAISE NOTICE 'PASS rejected member disable drift';
  END;
END $$;

\echo 'T31 storage status=deleted / deleted_at drift'
DO $$ BEGIN
  BEGIN
    UPDATE storage_objects SET status='deleted', deleted_at=NULL WHERE object_key='shot/1';
    RAISE EXCEPTION 'FAILED: storage delete drift accepted';
  EXCEPTION WHEN check_violation THEN RAISE NOTICE 'PASS rejected storage delete drift';
  END;
END $$;

\echo 'T32 feedback screenshot purpose mismatch'
DO $$
DECLARE t UUID; o UUID;
BEGIN
  INSERT INTO feedback_tickets (id,family_id,member_id,ticket_no,category,content)
  VALUES (gen_random_uuid(),'22222222-2222-2222-2222-222222222222','bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb','T-2','record_bug','x')
  RETURNING id INTO t;
  INSERT INTO storage_objects (family_id,object_key,bucket,purpose,content_type,size_bytes)
  VALUES ('22222222-2222-2222-2222-222222222222','wrong/purpose','bucket-a','baby_avatar','image/png',10)
  RETURNING id INTO o;
  BEGIN
    INSERT INTO feedback_screenshots (ticket_id,storage_object_id,family_id,sort_order)
    VALUES (t,o,'22222222-2222-2222-2222-222222222222',0);
    RAISE EXCEPTION 'FAILED: wrong-purpose screenshot accepted';
  EXCEPTION WHEN foreign_key_violation THEN RAISE NOTICE 'PASS rejected wrong-purpose screenshot';
  END;
END $$;

\echo 'T33 runtime sequences exist and increment monotonically'
DO $$
DECLARE
  v_fc1 BIGINT; v_fc2 BIGINT;
  v_fb BIGINT; v_reg BIGINT; v_rst BIGINT;
BEGIN
  SELECT nextval('family_code_seq') INTO v_fc1;
  SELECT nextval('family_code_seq') INTO v_fc2;
  SELECT nextval('feedback_ticket_no_seq') INTO v_fb;
  SELECT nextval('reg_invite_no_seq') INTO v_reg;
  SELECT nextval('pwd_reset_no_seq') INTO v_rst;
  IF v_fc2 <> v_fc1 + 1 OR v_fb < 1 OR v_reg < 1 OR v_rst < 1 THEN
    RAISE EXCEPTION 'FAILED: runtime sequences invalid (% % % % %)', v_fc1, v_fc2, v_fb, v_reg, v_rst;
  END IF;
  RAISE NOTICE 'PASS runtime sequences increment monotonically';
END $$;

\echo 'T34 multi-baby single default constraint'
DO $$ BEGIN
  UPDATE babies SET is_default = TRUE WHERE id = 'dddddddd-dddd-dddd-dddd-dddddddddddd';
  BEGIN
    INSERT INTO babies (family_id,nickname,birthday,privacy_consent_at,is_default)
    VALUES ('22222222-2222-2222-2222-222222222222','二宝','2026-01-01',NOW(),TRUE);
    RAISE EXCEPTION 'FAILED: second default baby accepted';
  EXCEPTION WHEN unique_violation THEN RAISE NOTICE 'PASS rejected second default baby';
  END;
END $$;

\echo 'T35 wechat oauth binding tenant & openid uniqueness'
DO $$ BEGIN
  BEGIN
    INSERT INTO member_oauth_bindings (family_id,member_id,provider,open_id)
    VALUES ('11111111-1111-1111-1111-111111111111','bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb','wechat_miniapp','oid_cross');
    RAISE EXCEPTION 'FAILED: cross-family oauth binding accepted';
  EXCEPTION WHEN foreign_key_violation THEN RAISE NOTICE 'PASS rejected cross-family oauth binding';
  END;
END $$;

\echo 'T36 diaper photos: reject feeding record, wrong purpose, and 4th photo'
DO $$
DECLARE
  f_rec UUID := gen_random_uuid();
  d_rec UUID := gen_random_uuid();
  o_av  UUID; o1 UUID; o2 UUID; o3 UUID; o4 UUID;
BEGIN
  INSERT INTO care_records (id,family_id,baby_id,creator_id,category,sub_type,start_time,status)
  VALUES (f_rec,'22222222-2222-2222-2222-222222222222','dddddddd-dddd-dddd-dddd-dddddddddddd','bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb','feeding','formula',NOW(),'completed');
  INSERT INTO care_records (id,family_id,baby_id,creator_id,category,sub_type,start_time,status)
  VALUES (d_rec,'22222222-2222-2222-2222-222222222222','dddddddd-dddd-dddd-dddd-dddddddddddd','bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb','diaper','poop',NOW(),'completed');

  INSERT INTO storage_objects (family_id,object_key,bucket,purpose,content_type,size_bytes)
  VALUES ('22222222-2222-2222-2222-222222222222','diaper/wrong','bucket-a','baby_avatar','image/png',10) RETURNING id INTO o_av;
  INSERT INTO storage_objects (family_id,object_key,bucket,purpose,content_type,size_bytes)
  VALUES ('22222222-2222-2222-2222-222222222222','diaper/1','bucket-a','diaper_photo','image/png',10) RETURNING id INTO o1;
  INSERT INTO storage_objects (family_id,object_key,bucket,purpose,content_type,size_bytes)
  VALUES ('22222222-2222-2222-2222-222222222222','diaper/2','bucket-a','diaper_photo','image/png',10) RETURNING id INTO o2;
  INSERT INTO storage_objects (family_id,object_key,bucket,purpose,content_type,size_bytes)
  VALUES ('22222222-2222-2222-2222-222222222222','diaper/3','bucket-a','diaper_photo','image/png',10) RETURNING id INTO o3;
  INSERT INTO storage_objects (family_id,object_key,bucket,purpose,content_type,size_bytes)
  VALUES ('22222222-2222-2222-2222-222222222222','diaper/4','bucket-a','diaper_photo','image/png',10) RETURNING id INTO o4;

  BEGIN
    INSERT INTO care_record_photos (record_id,storage_object_id,family_id,sort_order)
    VALUES (f_rec,o1,'22222222-2222-2222-2222-222222222222',0);
    RAISE EXCEPTION 'FAILED: feeding care photo accepted';
  EXCEPTION WHEN foreign_key_violation OR check_violation THEN RAISE NOTICE 'PASS rejected non-diaper care photo';
  END;

  BEGIN
    INSERT INTO care_record_photos (record_id,storage_object_id,family_id,sort_order)
    VALUES (d_rec,o_av,'22222222-2222-2222-2222-222222222222',0);
    RAISE EXCEPTION 'FAILED: wrong purpose care photo accepted';
  EXCEPTION WHEN foreign_key_violation THEN RAISE NOTICE 'PASS rejected wrong-purpose care photo';
  END;

  INSERT INTO care_record_photos (record_id,storage_object_id,family_id,sort_order)
  VALUES (d_rec,o1,'22222222-2222-2222-2222-222222222222',0),
         (d_rec,o2,'22222222-2222-2222-2222-222222222222',1),
         (d_rec,o3,'22222222-2222-2222-2222-222222222222',2);
  BEGIN
    INSERT INTO care_record_photos (record_id,storage_object_id,family_id,sort_order)
    VALUES (d_rec,o4,'22222222-2222-2222-2222-222222222222',0);
    RAISE EXCEPTION 'FAILED: 4th diaper photo accepted';
  EXCEPTION WHEN check_violation THEN RAISE NOTICE 'PASS rejected 4th diaper photo';
  END;
END $$;

\echo 'T37 growth measurements bounds and empty check'
DO $$ BEGIN
  BEGIN
    INSERT INTO growth_measurements (id,family_id,baby_id,creator_id,measured_at)
    VALUES (gen_random_uuid(),'22222222-2222-2222-2222-222222222222','dddddddd-dddd-dddd-dddd-dddddddddddd','bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb',NOW());
    RAISE EXCEPTION 'FAILED: empty measurement accepted';
  EXCEPTION WHEN check_violation THEN RAISE NOTICE 'PASS rejected empty measurement';
  END;
  BEGIN
    INSERT INTO growth_measurements (id,family_id,baby_id,creator_id,measured_at,weight_kg)
    VALUES (gen_random_uuid(),'22222222-2222-2222-2222-222222222222','dddddddd-dddd-dddd-dddd-dddddddddddd','bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb',NOW(),99.9);
    RAISE EXCEPTION 'FAILED: out-of-range weight accepted';
  EXCEPTION WHEN check_violation THEN RAISE NOTICE 'PASS rejected out-of-range weight';
  END;
END $$;

\echo 'T38 growth diary milestone constraints & seed verification'
DO $$
DECLARE
  m_cnt INT;
  e1 UUID := gen_random_uuid();
BEGIN
  SELECT count(*) INTO m_cnt FROM milestone_catalog;
  IF m_cnt < 16 THEN
    RAISE EXCEPTION 'FAILED: milestone_catalog seed missing (%)', m_cnt;
  END IF;
  BEGIN
    INSERT INTO growth_diary_entries (id,family_id,baby_id,creator_id,entry_type,catalog_code,entry_date,title)
    VALUES (gen_random_uuid(),'22222222-2222-2222-2222-222222222222','dddddddd-dddd-dddd-dddd-dddddddddddd','bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb','wish','first_smile',CURRENT_DATE,'寄语');
    RAISE EXCEPTION 'FAILED: wish with catalog_code accepted';
  EXCEPTION WHEN check_violation THEN RAISE NOTICE 'PASS rejected wish with catalog_code';
  END;

  INSERT INTO growth_diary_entries (id,family_id,baby_id,creator_id,entry_type,catalog_code,entry_date,title)
  VALUES (e1,'22222222-2222-2222-2222-222222222222','dddddddd-dddd-dddd-dddd-dddddddddddd','bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb','milestone','first_smile',CURRENT_DATE,'第一次微笑');
  BEGIN
    INSERT INTO growth_diary_entries (id,family_id,baby_id,creator_id,entry_type,catalog_code,entry_date,title)
    VALUES (gen_random_uuid(),'22222222-2222-2222-2222-222222222222','dddddddd-dddd-dddd-dddd-dddddddddddd','bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb','milestone','first_smile',CURRENT_DATE,'重复微笑');
    RAISE EXCEPTION 'FAILED: duplicate milestone catalog accepted';
  EXCEPTION WHEN unique_violation THEN RAISE NOTICE 'PASS rejected duplicate milestone catalog';
  END;
END $$;

\echo 'T39 baby album purpose validation'
DO $$
DECLARE o_wrong UUID;
BEGIN
  INSERT INTO storage_objects (family_id,object_key,bucket,purpose,content_type,size_bytes)
  VALUES ('22222222-2222-2222-2222-222222222222','album/wrong','bucket-a','diaper_photo','image/png',10) RETURNING id INTO o_wrong;
  BEGIN
    INSERT INTO baby_album_items (id,family_id,baby_id,uploader_id,storage_object_id,media_type,taken_at,taken_month)
    VALUES (gen_random_uuid(),'22222222-2222-2222-2222-222222222222','dddddddd-dddd-dddd-dddd-dddddddddddd','bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb',o_wrong,'image',NOW(),'2026-01');
    RAISE EXCEPTION 'FAILED: wrong purpose album item accepted';
  EXCEPTION WHEN foreign_key_violation THEN RAISE NOTICE 'PASS rejected wrong-purpose album item';
  END;
END $$;

\echo 'T40 admin console enhancements (000007): custom invite uses, ssl_mode, rate_limit seed'
DO $$
DECLARE rl_cnt INT;
BEGIN
  SELECT count(*) INTO rl_cnt FROM platform_settings WHERE key = 'registration.rate_limit';
  IF rl_cnt <> 1 THEN
    RAISE EXCEPTION 'FAILED: registration.rate_limit seed missing';
  END IF;
  INSERT INTO registration_invites (invite_no,code,note,max_uses,expires_at,created_by)
  VALUES ('REG-T40','T40CODE1','custom-uses',250,NOW()+interval '7 days','eeeeeeee-eeee-eeee-eeee-eeeeeeeeeeee');
  RAISE NOTICE 'PASS accepted custom registration invite max_uses=250';
  BEGIN
    INSERT INTO registration_invites (invite_no,code,note,max_uses,expires_at,created_by)
    VALUES ('REG-T40B','T40CODE2','over-limit',10001,NOW()+interval '7 days','eeeeeeee-eeee-eeee-eeee-eeeeeeeeeeee');
    RAISE EXCEPTION 'FAILED: max_uses > 10000 accepted';
  EXCEPTION WHEN check_violation THEN RAISE NOTICE 'PASS rejected max_uses > 10000';
  END;
  BEGIN
    INSERT INTO db_connection_configs (host,db_name,db_user,ssl_mode,secret_ref)
    VALUES ('db','probe2','u','invalid_ssl','env:X');
    RAISE EXCEPTION 'FAILED: invalid ssl_mode accepted';
  EXCEPTION WHEN check_violation THEN RAISE NOTICE 'PASS rejected invalid db ssl_mode';
  END;
END $$;

\echo 'T41 custom family_code (000008): 6~20 alphanumeric/underscore, case-insensitive uniqueness, site settings'
DO $$
DECLARE site_cnt INT;
BEGIN
  SELECT count(*) INTO site_cnt FROM platform_settings WHERE key LIKE 'site.%';
  IF site_cnt < 11 THEN
    RAISE EXCEPTION 'FAILED: site.* platform_settings seeds missing (%)', site_cnt;
  END IF;

  INSERT INTO families (family_code, name, super_admin_email)
  VALUES ('lin_family_2026', '林家小屋', 'lin_t41@example.com');
  RAISE NOTICE 'PASS accepted custom alphanumeric_underscore family_code';

  BEGIN
    INSERT INTO families (family_code, name, super_admin_email)
    VALUES ('LIN_FAMILY_2026', '林家分号', 'lin2_t41@example.com');
    RAISE EXCEPTION 'FAILED: case-variant family_code accepted';
  EXCEPTION WHEN check_violation OR unique_violation THEN
    RAISE NOTICE 'PASS rejected case-variant/uppercase family_code';
  END;

  BEGIN
    INSERT INTO families (family_code, name, super_admin_email)
    VALUES ('______', '全下划线', 'under_t41@example.com');
    RAISE EXCEPTION 'FAILED: all-underscore family_code accepted';
  EXCEPTION WHEN check_violation THEN RAISE NOTICE 'PASS rejected all-underscore family_code';
  END;

  BEGIN
    INSERT INTO families (family_code, name, super_admin_email)
    VALUES ('abc12', '太短', 'short_t41@example.com');
    RAISE EXCEPTION 'FAILED: <6 char family_code accepted';
  EXCEPTION WHEN check_violation THEN RAISE NOTICE 'PASS rejected <6 char family_code';
  END;

  BEGIN
    INSERT INTO families (family_code, name, super_admin_email)
    VALUES ('a12345678901234567890', '太长', 'long_t41@example.com');
    RAISE EXCEPTION 'FAILED: >20 char family_code accepted';
  EXCEPTION WHEN string_data_right_truncation OR check_violation THEN
    RAISE NOTICE 'PASS rejected >20 char family_code';
  END;

  BEGIN
    INSERT INTO families (family_code, name, super_admin_email)
    VALUES ('lin-home!', '非法字符', 'bad_t41@example.com');
    RAISE EXCEPTION 'FAILED: invalid char family_code accepted';
  EXCEPTION WHEN check_violation THEN RAISE NOTICE 'PASS rejected invalid char family_code';
  END;
END $$;

\echo 'T42 admin account lifecycle (000009): columns and single active super'
DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM information_schema.columns
                 WHERE table_name='admin_users' AND column_name='must_change_password') THEN
    RAISE EXCEPTION 'FAILED: must_change_password column missing';
  END IF;
  IF NOT EXISTS (SELECT 1 FROM information_schema.columns
                 WHERE table_name='admin_users' AND column_name='password_updated_at') THEN
    RAISE EXCEPTION 'FAILED: password_updated_at column missing';
  END IF;
  IF NOT EXISTS (SELECT 1 FROM information_schema.columns
                 WHERE table_name='admin_users' AND column_name='disabled_reason') THEN
    RAISE EXCEPTION 'FAILED: disabled_reason column missing';
  END IF;

  BEGIN
    INSERT INTO admin_users (name,email,role,password_hash)
    VALUES ('Second Super','second_super_t42@example.com','platform_super','x');
    RAISE EXCEPTION 'FAILED: second active platform_super accepted';
  EXCEPTION WHEN unique_violation THEN
    RAISE NOTICE 'PASS rejected second active platform_super';
  END;

  UPDATE admin_users SET status='disabled' WHERE email='admin@example.com';

  INSERT INTO admin_users (name,email,role,password_hash)
  VALUES ('Replacement Super','replacement_t42@example.com','platform_super','x');
  RAISE NOTICE 'PASS allowed new active super after old disabled';

  BEGIN
    UPDATE admin_users SET status='active' WHERE email='admin@example.com';
    RAISE EXCEPTION 'FAILED: re-enabled second active super accepted';
  EXCEPTION WHEN unique_violation THEN
    RAISE NOTICE 'PASS rejected re-enabling second active super';
  END;
END $$;

\echo 'T43 feeding terminology (000010): seeded copy updated'
DO $$
BEGIN
  IF NOT EXISTS (
    SELECT 1 FROM platform_settings
    WHERE key='site.hero_subtitle'
      AND value = to_jsonb('为家人设计的极简私密育儿记录：喂养、尿布、睡眠、生长曲线与就医一页纸，全家实时同步。'::text)
  ) THEN
    RAISE EXCEPTION 'FAILED: hero subtitle not updated';
  END IF;
  IF NOT EXISTS (
    SELECT 1 FROM vaccine_catalog
    WHERE code='rotavirus' AND note = '口服疫苗，注意与喂养间隔'
  ) THEN
    RAISE EXCEPTION 'FAILED: rotavirus vaccine note not updated';
  END IF;
  RAISE NOTICE 'PASS feeding terminology seed copy updated';
END $$;

\echo 'T44 status_note record accepts health_photo object'
DO $$ BEGIN
  BEGIN
    INSERT INTO storage_objects (id, family_id, object_key, bucket, purpose, content_type, size_bytes, uploaded_by_member_id)
    VALUES ('f0000000-0000-0000-0000-000000000001','22222222-2222-2222-2222-222222222222',
            'test/health-photo-1','test-bucket','health_photo','image/jpeg',10,
            'bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb');

    INSERT INTO care_records (id, family_id, baby_id, creator_id, category, sub_type, start_time, status, detail_payload)
    VALUES ('f0000000-0000-0000-0000-000000000002','22222222-2222-2222-2222-222222222222',
            'dddddddd-dddd-dddd-dddd-dddddddddddd','bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb',
            'status_note','skin', now(), 'completed', '{"skin_status":"红疹","is_custom":false}');

    INSERT INTO care_record_photos (record_id, storage_object_id, family_id, sort_order)
    VALUES ('f0000000-0000-0000-0000-000000000002','f0000000-0000-0000-0000-000000000001',
            '22222222-2222-2222-2222-222222222222', 0);

    RAISE NOTICE 'PASS status_note accepted health_photo';
  EXCEPTION WHEN OTHERS THEN
    RAISE EXCEPTION 'FAILED: status_note photo rejected: %', SQLERRM;
  END;
END $$;

\echo 'T45 diaper record rejects health_photo object'
DO $$ BEGIN
  BEGIN
    INSERT INTO care_records (id, family_id, baby_id, creator_id, category, sub_type, start_time, status, detail_payload)
    VALUES ('f0000000-0000-0000-0000-000000000003','22222222-2222-2222-2222-222222222222',
            'dddddddd-dddd-dddd-dddd-dddddddddddd','bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb',
            'diaper','pee', now(), 'completed', '{"pee_amount":"medium"}');

    INSERT INTO care_record_photos (record_id, storage_object_id, family_id, sort_order)
    VALUES ('f0000000-0000-0000-0000-000000000003','f0000000-0000-0000-0000-000000000001',
            '22222222-2222-2222-2222-222222222222', 0);

    RAISE EXCEPTION 'FAILED: diaper accepted health_photo';
  EXCEPTION WHEN foreign_key_violation THEN
    RAISE NOTICE 'PASS rejected diaper with health_photo';
  END;
END $$;

\echo 'T46 album title/description/message length limits (000012)'
DO $$ BEGIN
  INSERT INTO storage_objects (id, family_id, object_key, bucket, purpose, content_type, size_bytes, uploaded_by_member_id)
  VALUES ('f0000000-0000-0000-0000-000000000010','22222222-2222-2222-2222-222222222222',
          'test/album-title','test-bucket','baby_album','image/jpeg',10,
          'bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb');

  INSERT INTO baby_album_items (id, family_id, baby_id, uploader_id, storage_object_id, media_type, taken_at, taken_month, title, description, message)
  VALUES ('f0000000-0000-0000-0000-000000000011','22222222-2222-2222-2222-222222222222',
          'dddddddd-dddd-dddd-dddd-dddddddddddd','bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb',
          'f0000000-0000-0000-0000-000000000010','image', now(), '2026-01',
          '第一次去公园', '趴在窗边看雨', '愿你永远好奇');

  BEGIN
    INSERT INTO baby_album_items (id, family_id, baby_id, uploader_id, storage_object_id, media_type, taken_at, taken_month, title)
    VALUES ('f0000000-0000-0000-0000-000000000012','22222222-2222-2222-2222-222222222222',
            'dddddddd-dddd-dddd-dddd-dddddddddddd','bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb',
            'f0000000-0000-0000-0000-000000000010','image', now(), '2026-01', repeat('长', 41));
    RAISE EXCEPTION 'FAILED: 41-char album title accepted';
  EXCEPTION WHEN check_violation OR string_data_right_truncation THEN
    RAISE NOTICE 'PASS rejected 41-char album title';
  END;
END $$;

\echo 'T47 diary album_refs cardinality limit (000012)'
DO $$ BEGIN
  INSERT INTO growth_diary_entries (id, family_id, baby_id, creator_id, entry_type, entry_date, title, album_refs)
  VALUES ('f0000000-0000-0000-0000-000000000020','22222222-2222-2222-2222-222222222222',
          'dddddddd-dddd-dddd-dddd-dddddddddddd','bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb',
          'wish', current_date, '家人寄语',
          ARRAY['f0000000-0000-0000-0000-000000000011']::uuid[]);

  IF (SELECT cardinality(album_refs) FROM growth_diary_entries WHERE id='f0000000-0000-0000-0000-000000000020') <> 1 THEN
    RAISE EXCEPTION 'FAILED: album_refs not persisted';
  END IF;

  BEGIN
    INSERT INTO growth_diary_entries (id, family_id, baby_id, creator_id, entry_type, entry_date, title, album_refs)
    VALUES ('f0000000-0000-0000-0000-000000000021','22222222-2222-2222-2222-222222222222',
            'dddddddd-dddd-dddd-dddd-dddddddddddd','bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb',
            'wish', current_date, '超量引用',
            ARRAY[gen_random_uuid(),gen_random_uuid(),gen_random_uuid(),gen_random_uuid()]::uuid[]);
    RAISE EXCEPTION 'FAILED: 4 album refs accepted';
  EXCEPTION WHEN check_violation THEN
    RAISE NOTICE 'PASS rejected 4 diary album refs';
  END;
END $$;

\echo 'T48 illness status-note sub-type accepted (000012)'
DO $$ BEGIN
  INSERT INTO care_records (id, family_id, baby_id, creator_id, category, sub_type, start_time, status, detail_payload)
  VALUES ('f0000000-0000-0000-0000-000000000030','22222222-2222-2222-2222-222222222222',
          'dddddddd-dddd-dddd-dddd-dddddddddddd','bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb',
          'status_note','illness', now(), 'completed', '{"symptoms":["流鼻涕"]}');
  RAISE NOTICE 'PASS accepted illness care record';
END $$;

\echo 'T49 diary accepts 3 images + 1 video (000014)'
DO $$
DECLARE
  e  UUID := 'f0000000-0000-0000-0000-000000000040';
  i1 UUID := 'f0000000-0000-0000-0000-000000000041';
  i2 UUID := 'f0000000-0000-0000-0000-000000000042';
  i3 UUID := 'f0000000-0000-0000-0000-000000000043';
  v1 UUID := 'f0000000-0000-0000-0000-000000000044';
BEGIN
  INSERT INTO growth_diary_entries (id, family_id, baby_id, creator_id, entry_type, entry_date, title)
  VALUES (e,'22222222-2222-2222-2222-222222222222','dddddddd-dddd-dddd-dddd-dddddddddddd',
          'bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb','wish', current_date, '三图一视频');

  INSERT INTO storage_objects (id, family_id, object_key, bucket, purpose, content_type, size_bytes)
  VALUES (i1,'22222222-2222-2222-2222-222222222222','test/diary-media/img1','test-bucket','diary_photo','image/png',10),
         (i2,'22222222-2222-2222-2222-222222222222','test/diary-media/img2','test-bucket','diary_photo','image/png',10),
         (i3,'22222222-2222-2222-2222-222222222222','test/diary-media/img3','test-bucket','diary_photo','image/png',10),
         (v1,'22222222-2222-2222-2222-222222222222','test/diary-media/vid1','test-bucket','diary_photo','video/mp4',10);

  INSERT INTO diary_entry_photos (entry_id, storage_object_id, family_id, sort_order)
  VALUES (e,i1,'22222222-2222-2222-2222-222222222222',0),
         (e,i2,'22222222-2222-2222-2222-222222222222',1),
         (e,i3,'22222222-2222-2222-2222-222222222222',2),
         (e,v1,'22222222-2222-2222-2222-222222222222',3);

  IF (SELECT count(*) FROM diary_entry_photos WHERE entry_id = e) <> 4 THEN
    RAISE EXCEPTION 'FAILED: expected 4 diary media rows';
  END IF;
  RAISE NOTICE 'PASS diary accepted 3 images + 1 video';
END $$;

\echo 'T50 diary rejects a 4th image (000014)'
DO $$
DECLARE
  e  UUID := 'f0000000-0000-0000-0000-000000000050';
  i1 UUID := 'f0000000-0000-0000-0000-000000000051';
  i2 UUID := 'f0000000-0000-0000-0000-000000000052';
  i3 UUID := 'f0000000-0000-0000-0000-000000000053';
  i4 UUID := 'f0000000-0000-0000-0000-000000000054';
BEGIN
  INSERT INTO growth_diary_entries (id, family_id, baby_id, creator_id, entry_type, entry_date, title)
  VALUES (e,'22222222-2222-2222-2222-222222222222','dddddddd-dddd-dddd-dddd-dddddddddddd',
          'bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb','wish', current_date, '四张图片');

  INSERT INTO storage_objects (id, family_id, object_key, bucket, purpose, content_type, size_bytes)
  VALUES (i1,'22222222-2222-2222-2222-222222222222','test/diary-media/img4-1','test-bucket','diary_photo','image/png',10),
         (i2,'22222222-2222-2222-2222-222222222222','test/diary-media/img4-2','test-bucket','diary_photo','image/png',10),
         (i3,'22222222-2222-2222-2222-222222222222','test/diary-media/img4-3','test-bucket','diary_photo','image/png',10),
         (i4,'22222222-2222-2222-2222-222222222222','test/diary-media/img4-4','test-bucket','diary_photo','image/png',10);

  INSERT INTO diary_entry_photos (entry_id, storage_object_id, family_id, sort_order)
  VALUES (e,i1,'22222222-2222-2222-2222-222222222222',0),
         (e,i2,'22222222-2222-2222-2222-222222222222',1),
         (e,i3,'22222222-2222-2222-2222-222222222222',2);

  BEGIN
    INSERT INTO diary_entry_photos (entry_id, storage_object_id, family_id, sort_order)
    VALUES (e,i4,'22222222-2222-2222-2222-222222222222',3);
    RAISE EXCEPTION 'FAILED: 4th diary image accepted';
  EXCEPTION WHEN check_violation THEN
    RAISE NOTICE 'PASS rejected 4th diary image';
  END;
END $$;

\echo 'T51 diary rejects a 2nd video (000014)'
DO $$
DECLARE
  e  UUID := 'f0000000-0000-0000-0000-000000000060';
  v1 UUID := 'f0000000-0000-0000-0000-000000000061';
  v2 UUID := 'f0000000-0000-0000-0000-000000000062';
BEGIN
  INSERT INTO growth_diary_entries (id, family_id, baby_id, creator_id, entry_type, entry_date, title)
  VALUES (e,'22222222-2222-2222-2222-222222222222','dddddddd-dddd-dddd-dddd-dddddddddddd',
          'bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb','wish', current_date, '两段视频');

  INSERT INTO storage_objects (id, family_id, object_key, bucket, purpose, content_type, size_bytes)
  VALUES (v1,'22222222-2222-2222-2222-222222222222','test/diary-media/vid2-1','test-bucket','diary_photo','video/mp4',10),
         (v2,'22222222-2222-2222-2222-222222222222','test/diary-media/vid2-2','test-bucket','diary_photo','video/mp4',10);

  INSERT INTO diary_entry_photos (entry_id, storage_object_id, family_id, sort_order)
  VALUES (e,v1,'22222222-2222-2222-2222-222222222222',0);

  BEGIN
    INSERT INTO diary_entry_photos (entry_id, storage_object_id, family_id, sort_order)
    VALUES (e,v2,'22222222-2222-2222-2222-222222222222',1);
    RAISE EXCEPTION 'FAILED: 2nd diary video accepted';
  EXCEPTION WHEN check_violation THEN
    RAISE NOTICE 'PASS rejected 2nd diary video';
  END;
END $$;


\echo 'T52 upload_sessions enforces baby_id per purpose (000015)'
DO $$
BEGIN
  BEGIN
    INSERT INTO upload_sessions
      (id, family_id, baby_id, member_id, purpose, filename, content_type, size_bytes,
       upload_token_hash, staging_path, expires_at)
    VALUES (gen_random_uuid(),'22222222-2222-2222-2222-222222222222',NULL,
            'bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb','baby_album','a.jpg','image/jpeg',10,
            repeat('a',64),'/tmp/staging/clip-a',now()+interval '1 day');
    RAISE EXCEPTION 'FAILED: album upload accepted without baby_id';
  EXCEPTION WHEN check_violation THEN
    RAISE NOTICE 'PASS rejected album upload without baby_id';
  END;

  INSERT INTO upload_sessions
    (id, family_id, baby_id, member_id, purpose, filename, content_type, size_bytes,
     upload_token_hash, staging_path, expires_at, status)
  VALUES (gen_random_uuid(),'22222222-2222-2222-2222-222222222222',NULL,
          'bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb','feedback_screenshot','f.png','image/png',10,
          repeat('b',64),'/tmp/staging/clip-b',now()+interval '1 day','cancelled');
  RAISE NOTICE 'PASS accepted member-scoped feedback upload';
END $$;

\echo 'T53 album content_hash dedup is partial-unique (000015)'
DO $$
DECLARE o UUID;
BEGIN
  INSERT INTO storage_objects (id, family_id, object_key, bucket, purpose, content_type, size_bytes)
  VALUES (gen_random_uuid(),'22222222-2222-2222-2222-222222222222','album/dedup','bucket-b','baby_album','image/jpeg',10)
  RETURNING id INTO o;
  INSERT INTO baby_album_items (id,family_id,baby_id,uploader_id,storage_object_id,media_type,taken_at,taken_month,content_hash)
  VALUES (gen_random_uuid(),'22222222-2222-2222-2222-222222222222','dddddddd-dddd-dddd-dddd-dddddddddddd','bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb',o,'image',now(),'2026-01',repeat('c',64));
  BEGIN
    INSERT INTO baby_album_items (id,family_id,baby_id,uploader_id,storage_object_id,media_type,taken_at,taken_month,content_hash)
    VALUES (gen_random_uuid(),'22222222-2222-2222-2222-222222222222','dddddddd-dddd-dddd-dddd-dddddddddddd','bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb',o,'image',now(),'2026-01',repeat('c',64));
    RAISE EXCEPTION 'FAILED: duplicate active content_hash accepted';
  EXCEPTION WHEN unique_violation THEN
    RAISE NOTICE 'PASS rejected duplicate active content_hash';
  END;
END $$;

\echo 'T54 storage_objects uniqueness includes storage_backend (000015)'
DO $$
BEGIN
  INSERT INTO storage_objects (family_id, object_key, bucket, purpose, content_type, size_bytes, storage_backend)
  VALUES ('22222222-2222-2222-2222-222222222222','same/key','bucket-b','baby_album','image/jpeg',10,'s3');
  INSERT INTO storage_objects (family_id, object_key, bucket, purpose, content_type, size_bytes, storage_backend)
  VALUES ('22222222-2222-2222-2222-222222222222','same/key','bucket-b','baby_album','image/jpeg',10,'local');
  RAISE NOTICE 'PASS same object_key allowed across storage backends';
END $$;

\echo 'T55 V1.3 runtime tables seeded (000015)'
DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM app_flags WHERE key='audit_retention_purge' AND value='off') THEN
    RAISE EXCEPTION 'FAILED: app_flags seed missing';
  END IF;
  INSERT INTO ephemeral_kv (key, value, expires_at) VALUES ('probe:kv','1',now()+interval '1 minute');
  DELETE FROM ephemeral_kv WHERE key='probe:kv';
  RAISE NOTICE 'PASS V1.3 runtime tables usable';
END $$;

\echo 'T56 album taken_month recomputes on capture offset update (000016)'
DO $$
DECLARE m CHAR(7);
BEGIN
  INSERT INTO storage_objects (id, family_id, object_key, bucket, purpose, content_type, size_bytes)
  VALUES ('f0000000-0000-0000-0000-000000000030','22222222-2222-2222-2222-222222222222',
          'album/month-refresh','bucket-b','baby_album','image/jpeg',10);
  INSERT INTO baby_album_items (id, family_id, baby_id, uploader_id, storage_object_id, media_type, taken_at, taken_month)
  VALUES ('f0000000-0000-0000-0000-000000000031','22222222-2222-2222-2222-222222222222',
          'dddddddd-dddd-dddd-dddd-dddddddddddd','bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb',
          'f0000000-0000-0000-0000-000000000030','image','2026-09-30T17:00:00Z','2026-09');
  UPDATE baby_album_items SET taken_offset_minutes = 480
  WHERE id = 'f0000000-0000-0000-0000-000000000031';
  SELECT taken_month INTO m FROM baby_album_items
  WHERE id = 'f0000000-0000-0000-0000-000000000031';
  IF m <> '2026-10' THEN
    RAISE EXCEPTION 'FAILED: taken_month not recomputed after offset update (got %)', m;
  END IF;
  RAISE NOTICE 'PASS taken_month recomputed after offset update';
END $$;

\echo 'T57 app_releases payload/version/current constraints (000017)'
DO $$
DECLARE v_android UUID; v_current UUID;
BEGIN
  INSERT INTO app_releases (id, platform, version, build_number, file_name, size_bytes, sha256, storage_object_id)
  VALUES (gen_random_uuid(), 'android', '1.3.1', 4, 'a.apk', 10, repeat('a', 64), 'k1')
  RETURNING id INTO v_android;

  BEGIN
    INSERT INTO app_releases (id, platform, version, build_number, file_name, size_bytes, sha256, storage_object_id)
    VALUES (gen_random_uuid(), 'android', '1.3.1', 4, 'b.apk', 10, repeat('b', 64), 'k2');
    RAISE EXCEPTION 'FAILED: duplicate version accepted';
  EXCEPTION WHEN unique_violation THEN
    RAISE NOTICE 'PASS rejected duplicate (platform, channel, version, build_number)';
  END;

  INSERT INTO app_releases (id, platform, version, build_number, file_name, size_bytes, sha256, storage_object_id, is_current)
  VALUES (gen_random_uuid(), 'android', '1.3.2', 5, 'c.apk', 10, repeat('c', 64), 'k3', TRUE)
  RETURNING id INTO v_current;

  BEGIN
    INSERT INTO app_releases (id, platform, version, build_number, file_name, size_bytes, sha256, storage_object_id, is_current)
    VALUES (gen_random_uuid(), 'android', '1.3.3', 6, 'd.apk', 10, repeat('d', 64), 'k4', TRUE);
    RAISE EXCEPTION 'FAILED: second current release accepted';
  EXCEPTION WHEN unique_violation THEN
    RAISE NOTICE 'PASS rejected second current release';
  END;

  BEGIN
    INSERT INTO app_releases (id, platform, version, build_number, sha256)
    VALUES (gen_random_uuid(), 'android', '1.3.4', 7, repeat('e', 64));
    RAISE EXCEPTION 'FAILED: android release without payload accepted';
  EXCEPTION WHEN check_violation THEN
    RAISE NOTICE 'PASS rejected android release without payload';
  END;

  BEGIN
    INSERT INTO app_releases (id, platform, version, build_number, file_name, sha256, storage_object_id)
    VALUES (gen_random_uuid(), 'android', '1.3.5', 8, 'f.apk', repeat('f', 64), 'k6');
    RAISE EXCEPTION 'FAILED: android release with NULL size_bytes accepted';
  EXCEPTION WHEN check_violation THEN
    RAISE NOTICE 'PASS rejected android release with NULL size_bytes';
  END;

  BEGIN
    INSERT INTO app_releases (id, platform, version, build_number, file_name, size_bytes, storage_object_id)
    VALUES (gen_random_uuid(), 'android', '1.3.6', 9, 'g.apk', 10, 'k7');
    RAISE EXCEPTION 'FAILED: android release with NULL sha256 accepted';
  EXCEPTION WHEN check_violation THEN
    RAISE NOTICE 'PASS rejected android release with NULL sha256';
  END;

  BEGIN
    INSERT INTO app_releases (id, platform, version, build_number, file_name, size_bytes, sha256, storage_object_id)
    VALUES (gen_random_uuid(), 'android', '1.3.7', 10, 'h.apk', 10, repeat('G', 64), 'k8');
    RAISE EXCEPTION 'FAILED: android release with non-hex sha256 accepted';
  EXCEPTION WHEN check_violation THEN
    RAISE NOTICE 'PASS rejected android release with non-hex sha256';
  END;

  BEGIN
    INSERT INTO app_releases (id, platform, version, build_number, file_name, size_bytes, sha256, storage_object_id)
    VALUES (gen_random_uuid(), 'android', '1.3.8', 11, 'i.apk', 0, repeat('a', 64), 'k9');
    RAISE EXCEPTION 'FAILED: android release with zero size_bytes accepted';
  EXCEPTION WHEN check_violation THEN
    RAISE NOTICE 'PASS rejected android release with zero size_bytes';
  END;

  BEGIN
    INSERT INTO app_releases (id, platform, version, build_number, file_name, size_bytes, sha256, storage_object_id, external_url)
    VALUES (gen_random_uuid(), 'android', '1.3.9', 12, 'j.apk', 10, repeat('a', 64), 'k10', 'https://example.com/app.apk');
    RAISE EXCEPTION 'FAILED: android release with external_url accepted';
  EXCEPTION WHEN check_violation THEN
    RAISE NOTICE 'PASS rejected android release with external_url';
  END;

  BEGIN
    INSERT INTO app_releases (id, platform, version, build_number, size_bytes, sha256, storage_object_id)
    VALUES (gen_random_uuid(), 'android', '1.3.10', 13, 10, repeat('a', 64), 'k11');
    RAISE EXCEPTION 'FAILED: android release with NULL file_name accepted';
  EXCEPTION WHEN check_violation THEN
    RAISE NOTICE 'PASS rejected android release with NULL file_name';
  END;

  BEGIN
    INSERT INTO app_releases (id, platform, version, build_number, external_url, storage_object_id)
    VALUES (gen_random_uuid(), 'ios', '1.0.0', 1, 'https://apps.apple.com/app/id1', 'ios-key');
    RAISE EXCEPTION 'FAILED: ios release with external_url and storage_object_id accepted';
  EXCEPTION WHEN check_violation THEN
    RAISE NOTICE 'PASS rejected ios release with external_url and storage_object_id';
  END;

  UPDATE app_releases SET deleted_at = clock_timestamp() WHERE id = v_current;
  INSERT INTO app_releases (id, platform, version, build_number, file_name, size_bytes, sha256, storage_object_id, is_current)
  VALUES (gen_random_uuid(), 'android', '1.3.11', 14, 'k.apk', 10, repeat('a', 64), 'k12', TRUE);
  RAISE NOTICE 'PASS current slot freed by soft delete';

  UPDATE app_releases SET deleted_at = clock_timestamp() WHERE id = v_android;
  INSERT INTO app_releases (id, platform, version, build_number, file_name, size_bytes, sha256, storage_object_id)
  VALUES (gen_random_uuid(), 'android', '1.3.1', 4, 'a2.apk', 10, repeat('a', 64), 'k5');
  RAISE NOTICE 'PASS app_releases constraints and soft-delete uniqueness';
END $$;

\echo 'T58 storage_objects thumbnail metadata (000018)'
DO $$
DECLARE fam UUID; obj UUID;
BEGIN
  INSERT INTO families (id, family_code, name, super_admin_email)
  VALUES ('11111111-1111-1111-1111-111111111111', 'thumbtest', '缩略图测试家庭', 'thumb@example.com')
  ON CONFLICT (id) DO NOTHING
  RETURNING id INTO fam;
  IF fam IS NULL THEN SELECT id INTO fam FROM families WHERE id = '11111111-1111-1111-1111-111111111111'; END IF;

  INSERT INTO storage_objects (family_id, object_key, bucket, purpose, content_type, size_bytes)
  VALUES (fam, 'test/thumb-default.jpg', 'test-bucket', 'baby_album', 'image/jpeg', 10)
  RETURNING id INTO obj;
  IF (SELECT thumb_status FROM storage_objects WHERE id = obj) <> 'none' THEN
    RAISE EXCEPTION 'FAILED: new storage object thumb_status is not none';
  END IF;
  RAISE NOTICE 'PASS thumb_status defaults to none';

  BEGIN
    UPDATE storage_objects SET thumb_status = 'bogus' WHERE id = obj;
    RAISE EXCEPTION 'FAILED: invalid thumb_status accepted';
  EXCEPTION WHEN check_violation THEN
    RAISE NOTICE 'PASS rejected invalid thumb_status';
  END;

  BEGIN
    UPDATE storage_objects SET thumb_size_bytes = -1 WHERE id = obj;
    RAISE EXCEPTION 'FAILED: negative thumb_size_bytes accepted';
  EXCEPTION WHEN check_violation THEN
    RAISE NOTICE 'PASS rejected negative thumb_size_bytes';
  END;

  BEGIN
    UPDATE storage_objects SET thumb_width = 0 WHERE id = obj;
    RAISE EXCEPTION 'FAILED: zero thumb_width accepted';
  EXCEPTION WHEN check_violation THEN
    RAISE NOTICE 'PASS rejected zero thumb_width';
  END;

  BEGIN
    UPDATE storage_objects SET thumb_height = -1 WHERE id = obj;
    RAISE EXCEPTION 'FAILED: negative thumb_height accepted';
  EXCEPTION WHEN check_violation THEN
    RAISE NOTICE 'PASS rejected negative thumb_height';
  END;

  UPDATE storage_objects
  SET thumb_status = 'ready', thumb_object_key = object_key || '.thumb.jpg',
      thumb_content_type = 'image/jpeg', thumb_size_bytes = 5, thumb_width = 960, thumb_height = 720,
      thumb_updated_at = clock_timestamp()
  WHERE id = obj;
  RAISE NOTICE 'PASS thumb metadata update to ready';
END $$;
