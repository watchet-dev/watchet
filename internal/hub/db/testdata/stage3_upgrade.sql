UPDATE servers SET last_sample_ms=3600000 WHERE id='fixture-server';
UPDATE metrics_state SET minute_done=3600 WHERE id=1;
INSERT INTO metrics_raw (server_id,ts,cpu) VALUES ('fixture-server',3600,1);
INSERT INTO metrics_1m (server_id,ts,cpu,n) VALUES ('fixture-server',3600,1,1);
INSERT INTO metrics_1h (server_id,ts,cpu,n) VALUES ('fixture-server',3600,1,1);
INSERT INTO disk_metrics_1m VALUES ('fixture-server','/',3600,1,1,2,50,NULL,1);
INSERT INTO disk_metrics_1h VALUES ('fixture-server','/',3600,1,1,2,50,NULL,1);
INSERT INTO rollup_dirty VALUES ('fixture-server',3600);
INSERT INTO server_containers (server_id,name,state,updated_ms) VALUES ('fixture-server','web','running',3600000);
