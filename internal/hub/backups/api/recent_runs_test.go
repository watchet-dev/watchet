package api_test

import (
	"strings"
	"testing"
)

func TestS5_API_11_RecentRunsOfManyJobs(t *testing.T) {
	f := newBackupFixture(t)
	f.h.Exec(t, "INSERT INTO backup_sources(id,server_id,name,type,created,updated) VALUES ('source2',?,'db2','sqlite',1,1)", f.server)
	f.h.Exec(t, "INSERT INTO backup_jobs(id,source_id,schedule_from_ms,created,updated) VALUES ('job2','source2',1,1,1)")
	for i, id := range []string{"r1", "r2", "r3"} {
		f.h.Exec(t, `INSERT INTO backup_runs(id,job_id,trigger,command_id,created_ms) VALUES (?,'job','manual',?,?)`, id, id, i+1)
	}
	var runs map[string][]struct{ ID string }
	assertStatus(t, f.seed.Obs.Do("GET", f.base+"/runs?job_ids=job,job2&limit=2", nil), 200, "").Decode(&runs)
	if len(runs) != 2 || len(runs["job"]) != 2 || runs["job"][0].ID != "r3" || runs["job"][1].ID != "r2" ||
		runs["job2"] == nil || len(runs["job2"]) != 0 {
		t.Fatalf("runs = %+v", runs)
	}
	r := assertStatus(t, f.seed.Obs.Do("GET", f.base+"/runs?job_ids=job2", nil), 200, "")
	if string(r.Body()) != `{"job2":[]}`+"\n" && string(r.Body()) != `{"job2":[]}` {
		t.Fatalf("empty job = %s", r.Body())
	}
	tooMany := strings.TrimSuffix(strings.Repeat("job,", 51), ",")
	for _, query := range []string{"job_ids=" + tooMany, "job_ids=job,", "job_ids=", "", "job_ids=job&limit=0", "job_ids=job&limit=51", "job_ids=job&cursor=x"} {
		assertStatus(t, f.seed.Obs.Do("GET", f.base+"/runs?"+query, nil), 400, "bad_request")
	}
	assertStatus(t, f.seed.Obs.Do("GET", f.base+"/runs?job_ids=job,missing", nil), 404, "not_found")
}
