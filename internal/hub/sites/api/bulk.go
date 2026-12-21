package api

import (
	"context"
	"net/http"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/groups"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
)

var bulkActions = []string{groups.Move, groups.Pause, groups.Resume, groups.Mute, groups.Unmute, groups.Delete}

// bulkSites applies one action to several sites, each as its single-item route would (S17-BLK-1).
func (a Routes) bulkSites(w http.ResponseWriter, r *http.Request) error {
	return a.bulk(w, r, siteWrite, manageSite, a.Sites.BulkSite)
}

// bulkTargets applies one action to several SSL targets (S17-BLK-1).
func (a Routes) bulkTargets(w http.ResponseWriter, r *http.Request) error {
	return a.bulk(w, r, sslWrite, manageSSL, a.Sites.BulkTarget)
}

// bulk counts one event against the type's write limit for the whole request (S17-BLK-4).
func (a Routes) bulk(w http.ResponseWriter, r *http.Request, limit, action string,
	apply func(context.Context, *db.Tx, string, string, string, groups.Bulk) error,
) error {
	req, err := httpx.Decode[groups.Request](r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	ws, _, _ := access.WorkspaceFrom(ctx)
	user, _ := access.UserFrom(ctx)
	b, err := groups.Check(ctx, a.DB.Reader(), ws.ID, req, a.clock.Now(), bulkActions...)
	if err != nil {
		return err
	}
	if err := a.writeLimit(r, limit); err != nil {
		return err
	}
	results, err := groups.Run(ctx, a.DB, b.IDs, func(ctx context.Context, tx *db.Tx, id string) error {
		if err := a.Access.Require(ctx, tx, action, ws.ID); err != nil {
			return err
		}
		return apply(ctx, tx, ws.ID, user.ID, id, b)
	})
	if err != nil {
		return err
	}
	return groups.Respond(w, results)
}
