package api_test

import (
	"testing"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/s3/s3test"
)

// TestS14_CFG_1_S14_API_6_S14_API_7_S14_SHR_1_HubStorageAndJobs runs the production hub with a hub bucket from
// WATCHET_BACKUP_S3_* on an in-memory S3 server.
func TestS14_CFG_1_S14_API_6_S14_API_7_S14_SHR_1_HubStorageAndJobs(t *testing.T) {
	srv := s3test.New(clock.Real().Now)
	t.Cleanup(srv.Close)
	srv.AddBucket("hub", "Enabled", nil)
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithAgents(), apptest.WithEnv(map[string]string{
		"WATCHET_BACKUP_MIN_FREE_GB": "1", "WATCHET_BACKUP_S3_ENDPOINT": srv.URL, "WATCHET_BACKUP_S3_BUCKET": "hub",
		"WATCHET_BACKUP_S3_PREFIX": "dumps", "WATCHET_BACKUP_S3_ACCESS_KEY_ID": s3test.AccessKey,
		"WATCHET_BACKUP_S3_SECRET_ACCESS_KEY": s3test.SecretKey,
	}))
	s := h.Seed()
	var created struct{ Server struct{ ID string } }
	assertStatus(t, s.Dev.Do("POST", "/api/watchet/w/"+s.W.Slug+"/servers", map[string]string{"name": "Backup server"}), 201, "").Decode(&created)
	server := created.Server.ID
	var storage struct {
		HubBucket *struct {
			Bucket     string `json:"bucket"`
			Prefix     string `json:"prefix"`
			Region     string `json:"region"`
			OK         bool   `json:"ok"`
			Versioning string `json:"versioning"`
			LockMode   string `json:"lock_mode"`
		} `json:"hub_bucket"`
		Move *struct{} `json:"move"`
	}
	assertStatus(t, s.Dev.Do("GET", "/api/watchet/hub/backups/storage", nil), 403, "")
	assertStatus(t, s.Adm.Do("GET", "/api/watchet/hub/backups/storage", nil), 200, "").Decode(&storage)
	if b := storage.HubBucket; b == nil || b.Bucket != "hub" || b.Prefix != "dumps/" || b.Region != "us-east-1" || !b.OK ||
		b.Versioning != "Enabled" || b.LockMode != "" || storage.Move != nil {
		t.Fatalf("hub storage = %+v", storage)
	}
	h.Exec(t, "INSERT INTO backup_sources(id,server_id,name,type,created,updated) VALUES ('source',?,'db','sqlite',1,1)", server)
	h.Exec(t, "INSERT INTO backup_jobs(id,source_id,schedule_from_ms,created,updated) VALUES ('job','source',1,1,1)")
	base := "/api/watchet/w/" + s.W.Slug + "/backups/jobs/job"
	var job struct {
		ShrinkAlert bool `json:"shrink_alert"`
	}
	assertStatus(t, s.Obs.Do("GET", base, nil), 200, "").Decode(&job)
	if !job.ShrinkAlert {
		t.Fatal("a new job has the shrink alert off")
	}
	assertStatus(t, s.Dev.Do("PATCH", base, map[string]any{"shrink_alert": "no"}), 400, "")
	assertStatus(t, s.Dev.Do("PATCH", base, map[string]any{"shrink_alert": false}), 200, "").Decode(&job)
	if job.ShrinkAlert || h.Read(t, "SELECT shrink_alert FROM backup_jobs")[0]["shrink_alert"] != int64(0) {
		t.Fatal("PATCH did not turn the shrink alert off")
	}
}
