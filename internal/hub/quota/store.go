package quota

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

// AllowPrivateTargets reads a workspace's egress policy.
func AllowPrivateTargets(ctx context.Context, q db.Querier, workspaceID string) (bool, error) {
	var allow bool
	err := q.QueryRowContext(ctx, "SELECT allow_private_targets FROM workspaces WHERE id = ?", workspaceID).Scan(&allow)
	return allow, workspaceError(err)
}

// Read returns the stored values of the registered limits.
func (s *Service) Read(ctx context.Context, q db.Querier, workspaceID string) (Limits, error) {
	out := Limits{WorkspaceID: workspaceID, Limits: make(map[string]int, len(s.columns))}
	columns := []string{"allow_private_targets", "allow_hub_storage"}
	values := make([]int, len(s.columns))
	dest := []any{&out.AllowPrivateTargets, &out.AllowHubStorage}
	for i, column := range s.columns {
		columns = append(columns, sqlColumn(column))
		dest = append(dest, &values[i])
	}
	if err := q.QueryRowContext(ctx, selectWorkspace(columns), workspaceID).Scan(dest...); err != nil {
		return Limits{}, workspaceError(err)
	}
	for i, column := range s.columns {
		out.Limits[column] = values[i]
	}
	return out, nil
}

func readLimit(ctx context.Context, q db.Querier, workspaceID, column string) (int, error) {
	var limit int
	err := q.QueryRowContext(ctx, selectWorkspace([]string{sqlColumn(column)}), workspaceID).Scan(&limit)
	return limit, workspaceError(err)
}

func (s *Service) update(ctx context.Context, tx *db.Tx, limits Limits) error {
	sets := []string{"allow_private_targets = ?", "allow_hub_storage = ?"}
	values := []any{limits.AllowPrivateTargets, limits.AllowHubStorage}
	for _, column := range s.columns {
		sets = append(sets, sqlColumn(column)+" = ?")
		values = append(values, limits.Limits[column])
	}
	values = append(values, limits.WorkspaceID)
	statement := strings.Join([]string{"UPDATE workspaces SET", strings.Join(sets, ", "), "WHERE id = ?"}, " ")
	_, err := tx.ExecContext(ctx, statement, values...)
	return err
}

// Column names come from the startup registry, which only accepts identifiers.
// All values and workspace IDs are passed as parameters.
func sqlColumn(name string) string { return "limit_" + name }

func selectWorkspace(columns []string) string {
	return strings.Join([]string{"SELECT", strings.Join(columns, ", "), "FROM workspaces WHERE id = ?"}, " ")
}

func workspaceError(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return db.ErrNotFound
	}
	return err
}
