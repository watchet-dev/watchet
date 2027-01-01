package workspaces

import (
	"encoding/json"
	"slices"
)

// Workspace roles. The hub administrator is never a workspace role: it lives in users.is_admin.
const (
	RoleOwner     = "owner"
	RoleDeveloper = "developer"
	RoleObserver  = "observer"
)

// Permission keys a developer's membership can hold (S6-PERM-1). The owner holds every key; an observer none.
const (
	PermMembersRemove     = "members.remove"
	PermMembersManage     = "members.manage"
	PermInvitesManage     = "invites.manage"
	PermServersManage     = "servers.manage"
	PermServersCommands   = "servers.commands"
	PermSitesManage       = "sites.manage"
	PermHeartbeatsManage  = "heartbeats.manage"
	PermGroupsManage      = "groups.manage"
	PermMaintenanceManage = "maintenance.manage"
	PermStatusManage      = "status.manage"
	PermErrorsProjects    = "errors.projects"
	PermErrorsTriage      = "errors.triage"
	PermAlertsManage      = "alerts.manage"
	PermBackupsManage     = "backups.manage"
	PermBackupsRestore    = "backups.restore"
)

// AllPermissions lists every key in display order. A later feature that adds a key grants it to existing
// members only through its own migration.
var AllPermissions = []string{
	PermMembersRemove, PermMembersManage, PermInvitesManage, PermServersManage, PermServersCommands,
	PermSitesManage, PermHeartbeatsManage, PermGroupsManage, PermMaintenanceManage, PermStatusManage, PermErrorsProjects,
	PermErrorsTriage, PermAlertsManage, PermBackupsManage, PermBackupsRestore,
}

// TokenPermissions lists the keys an API token may carry (S26-TOK-2). The others guard routes that no token opens:
// members, invites, commands to servers and the restore of dumps.
var TokenPermissions = []string{
	PermServersManage, PermSitesManage, PermHeartbeatsManage, PermGroupsManage, PermMaintenanceManage, PermStatusManage,
	PermErrorsProjects, PermErrorsTriage, PermAlertsManage, PermBackupsManage,
}

// NormalizePermissions validates keys and returns them deduplicated in registry order.
func NormalizePermissions(keys []string) ([]string, bool) {
	out := make([]string, 0, len(keys))
	for _, key := range AllPermissions {
		if slices.Contains(keys, key) {
			out = append(out, key)
		}
	}
	for _, key := range keys {
		if !slices.Contains(AllPermissions, key) {
			return nil, false
		}
	}
	return out, true
}

// EffectivePermissions returns what a role with the stored grants may do.
func EffectivePermissions(role string, granted []string) []string {
	switch role {
	case RoleOwner:
		return slices.Clone(AllPermissions)
	case RoleDeveloper:
		out, _ := NormalizePermissions(granted)
		return out
	}
	return []string{}
}

// DefaultInvitePermissions are the keys a new invite carries when the inviter picks none: every key the inviter
// holds except backup restore (D-4).
func DefaultInvitePermissions(inviter []string) []string {
	return slices.DeleteFunc(slices.Clone(inviter), func(k string) bool { return k == PermBackupsRestore })
}

func encodePermissions(role string, keys []string) string {
	if role != RoleDeveloper {
		return "[]"
	}
	out, _ := NormalizePermissions(keys)
	data, _ := json.Marshal(out)
	return string(data)
}

func decodePermissions(raw string) []string {
	var keys []string
	if json.Unmarshal([]byte(raw), &keys) != nil || keys == nil {
		return []string{}
	}
	return keys
}
