INSERT INTO error_projects(id,workspace_id,int_id,name,public_key,user_hash_key,created,updated)
VALUES ('p','workspace',1,'Project',printf('%032d', 0),'fixture',1,1);
INSERT INTO error_issues(id,project_id,fingerprint,title,level,platform,first_seen_ms,last_seen_ms,last_received_ms,created,updated)
VALUES ('i','p',printf('%064d', 0),'Issue','error','php',1,1,1,1,1);
INSERT INTO error_events(project_id,id,issue_id,ts_ms,received_ms,level,size,data)
VALUES ('p',printf('%032d', 0),'i',1,1,'error',1,zeroblob(1));
INSERT INTO error_event_ids VALUES ('p',printf('%032d', 0),1);
INSERT INTO error_counts_1h VALUES ('i',0,1);
INSERT INTO error_user_hashes VALUES ('i',zeroblob(16));
