package mcp

import "github.com/fclairamb/solidping/server/internal/db/models"

// The mutation gate (spec 2026-10-12-06). Scope, role and demo all ask one
// question before a tools/call runs: does this call write? The answer comes
// from toolAccessTable, an explicit per-tool entry, and no longer from the
// tool's name prefix. A tool that merges several actions under one name
// (manage_status_page_section and friends) cannot be classified by its name,
// so it is classified by its `action` argument instead.
//
// The table fails closed on every axis: a tool with no entry, a by-action tool
// called without an action, with a non-string action or with an action that is
// not one of its declared READ actions, all count as writes.

// toolAccessKind is how a tool's write-ness is decided.
type toolAccessKind int

const (
	// accessRead: the tool never writes.
	accessRead toolAccessKind = iota + 1
	// accessWrite: every call writes.
	accessWrite
	// accessByAction: an argument (`action`, or `kind` for probe) decides;
	// only the values listed in readActions are reads, anything else
	// (missing, malformed, unknown, differently cased) is a write.
	accessByAction
)

// propAction is the argument a by-action tool is dispatched on.
const propAction = "action"

type toolAccess struct {
	kind toolAccessKind
	// adminOnly raises the role gate from `user` to `admin` for a write
	// (GHSA-jccr-gw48-wq9m: notification channels are admin-owned).
	adminOnly bool
	// arg is the argument an accessByAction tool is classified on.
	arg         string
	readActions map[string]struct{}
}

func readTool() toolAccess  { return toolAccess{kind: accessRead} }
func writeTool() toolAccess { return toolAccess{kind: accessWrite} }

// adminWriteTool declares a tool whose every call writes and needs the org
// admin role, like the REST route it mirrors.
func adminWriteTool() toolAccess { return toolAccess{kind: accessWrite, adminOnly: true} }

// byActionTool declares a by-action tool. With no read actions, every call is
// a write, which is what every manage_* tool is today: the scope gate refuses
// all of them to a read-only token.
func byActionTool(readActions ...string) toolAccess {
	return byArgTool(propAction, readActions...)
}

// byArgTool declares a tool classified on argument arg: only readValues are
// reads.
func byArgTool(arg string, readValues ...string) toolAccess {
	set := make(map[string]struct{}, len(readValues))
	for _, value := range readValues {
		set[value] = struct{}{}
	}

	return toolAccess{kind: accessByAction, arg: arg, readActions: set}
}

// toolAccessTable classifies every callable tool name, listed or alias.
// TestEveryToolHasAnAccessEntry fails when a registered tool is missing here.
//
//nolint:gochecknoglobals // Effectively a constant table; Go has no const maps.
var toolAccessTable = map[string]toolAccess{
	// Checks
	toolListChecks:    readTool(),
	toolGetCheck:      readTool(),
	toolCreateCheck:   writeTool(),
	toolUpdateCheck:   writeTool(),
	toolDeleteCheck:   writeTool(),
	toolValidateCheck: readTool(),
	// run_check queues a run: it changes what the scheduler does next.
	toolRunCheck:      writeTool(),
	toolDiagnoseCheck: readTool(),

	// Results, regions, groups, check types
	toolListResults:         readTool(),
	toolListRegions:         readTool(),
	toolListCheckGroups:     readTool(),
	toolListCheckTypes:      readTool(),
	toolGetCheckTypeSamples: readTool(),

	// Incidents
	toolListIncidents:             readTool(),
	toolGetIncident:               readTool(),
	toolIncidentNotificationsList: readTool(),

	// Knowledge (spec 2026-12-11-11)
	toolGetOpsContext:  readTool(),
	toolListKnowledge:  readTool(),
	toolWriteKnowledge: writeTool(),
	toolGetKnowledge:   readTool(),

	// Probes: they reach the outside world but write nothing in SolidPing.
	// run_js_script and browser_snapshot execute arbitrary code or hold a
	// server browser, so they take the write gates (scope, demo, user role),
	// like POST …/checks/test-run (spec 2026-11-19-03). The merged probe is
	// classified on its kind: only kind=fetch is a read.
	toolProbe:           byArgTool(propKind, probeKindFetch),
	toolRunJSScript:     writeTool(),
	toolFetchPage:       readTool(),
	toolBrowserSnapshot: writeTool(),

	// Integrations
	toolListIntegrations: readTool(),
	// Channel writes are admin-only, like POST /orgs/:org/integrations.
	toolCreateIntegration: adminWriteTool(),

	// Maintenance windows
	toolListMaintenanceWindows:    readTool(),
	toolGetMaintenanceWindow:      readTool(),
	toolCreateMaintenanceWindow:   writeTool(),
	toolUpdateMaintenanceWindow:   writeTool(),
	toolDeleteMaintenanceWindow:   writeTool(),
	toolSetMaintenanceWindowCheck: writeTool(),

	// Status pages
	toolListStatusPages:  readTool(),
	toolGetStatusPage:    readTool(),
	toolCreateStatusPage: writeTool(),
	toolUpdateStatusPage: writeTool(),
	toolDeleteStatusPage: writeTool(),

	// Status page sub-resources: merged write tools...
	toolManageStatusPageSection:  byActionTool(),
	toolManageStatusPageResource: byActionTool(),
	toolManageStatusPageIncident: byActionTool(),

	// ...and the legacy names they replace.
	toolListStatusPageSections:         readTool(),
	toolCreateStatusPageSection:        writeTool(),
	toolUpdateStatusPageSection:        writeTool(),
	toolDeleteStatusPageSection:        writeTool(),
	toolListStatusPageResources:        readTool(),
	toolCreateStatusPageResource:       writeTool(),
	toolUpdateStatusPageResource:       writeTool(),
	toolDeleteStatusPageResource:       writeTool(),
	toolListStatusPageIncidents:        readTool(),
	toolCreateStatusPageIncident:       writeTool(),
	toolUpdateStatusPageIncident:       writeTool(),
	toolCreateStatusPageIncidentUpdate: writeTool(),
	toolCreateIncidentPublication:      writeTool(),
	toolDeleteIncidentPublication:      writeTool(),
}

// toolMutates reports whether calling tool `name` with `args` writes, and so
// must pass the scope, demo and role gates. Unknown tools are writes.
func toolMutates(name string, args map[string]any) bool {
	access, known := toolAccessTable[name]
	if !known {
		return true
	}

	return accessMutates(access, args)
}

// accessMutates applies one table entry to one call's arguments.
func accessMutates(access toolAccess, args map[string]any) bool {
	switch access.kind {
	case accessRead:
		return false
	case accessByAction:
		action, isString := args[access.arg].(string)
		if !isString {
			return true
		}

		_, isRead := access.readActions[action]

		return !isRead
	case accessWrite:
		return true
	default:
		return true
	}
}

// toolRequiredWriteRole is the lowest org role allowed to call a writing tool:
// `admin` for an admin-only tool, `user` otherwise (unknown tools included).
func toolRequiredWriteRole(name string) models.MemberRole {
	if access, known := toolAccessTable[name]; known && access.adminOnly {
		return models.MemberRoleAdmin
	}

	return models.MemberRoleUser
}

// toolIsReadOnly reports whether no call of the tool can ever write: the only
// tools that may advertise readOnlyHint.
func toolIsReadOnly(name string) bool {
	access, known := toolAccessTable[name]

	return known && access.kind == accessRead
}
