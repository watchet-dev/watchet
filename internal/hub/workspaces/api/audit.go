package api

import (
	"net/http"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
)

func (a *Routes) listAudit(w http.ResponseWriter, r *http.Request) error {
	page, err := httpx.ParsePage(r)
	if err != nil {
		return err
	}
	query := r.URL.Query()
	filter := access.AuditFilter{Limit: page.Limit + 1, Action: query.Get("action"), TargetID: query.Get("target")}
	if page.HasCursor() {
		var before int64
		if err := page.DecodeCursor(&before); err != nil {
			return err
		}
		filter.Before = &before
	}

	ctx := r.Context()
	if ws, role, ok := access.WorkspaceFrom(ctx); ok {
		filter.WorkspaceID = &ws.ID
		filter.MetadataOnly = role == ""
		filter.HideIP = role == "observer"
	} else {
		filter.WorkspaceSlug = query.Get("workspace")
		filter.MetadataOnly = true
	}
	rows, err := access.ListAudit(ctx, a.DB.Reader(), filter)
	if err != nil {
		return err
	}
	return httpx.WritePage(w, page, rows, func(row access.AuditView) []any { return []any{row.ID} })
}
