import type {
  CreateResourceRequest,
  StatusPageResource,
} from "@/api/hooks";

/**
 * Where an aggregated component gets its checks from (issue #1273): a check
 * group (the group IS the component), labels (every check carrying all of
 * them, now or later) or checks picked by hand. The last two build ONE
 * component that a check can feed while staying in its single group.
 */
export type AggregateSource = "group" | "labels" | "checks";

export interface AggregateDraft {
  source: AggregateSource;
  groupUid?: string;
  groupLabel?: string;
  labels: Record<string, string>;
  checkUids: string[];
  publicName: string;
}

export function emptyAggregateDraft(): AggregateDraft {
  return { source: "group", labels: {}, checkUids: [], publicName: "" };
}

/** Labels and Checks need a public name: there is no group name to fall back on. */
export function aggregateNeedsPublicName(draft: AggregateDraft): boolean {
  return draft.source !== "group";
}

export function aggregateDraftComplete(draft: AggregateDraft): boolean {
  switch (draft.source) {
    case "group":
      return !!draft.groupUid;
    case "labels":
      return (
        Object.keys(draft.labels).length > 0 && draft.publicName.trim() !== ""
      );
    case "checks":
      return draft.checkUids.length > 0 && draft.publicName.trim() !== "";
  }
}

/** The create (or target switch) request for a complete draft. */
export function aggregateRequest(
  draft: AggregateDraft,
): Pick<CreateResourceRequest, "checkGroupUid" | "selector" | "publicName"> {
  switch (draft.source) {
    case "group":
      return { checkGroupUid: draft.groupUid };
    case "labels":
      return {
        selector: { labels: draft.labels },
        publicName: draft.publicName.trim(),
      };
    case "checks":
      return {
        selector: { checkUids: draft.checkUids },
        publicName: draft.publicName.trim(),
      };
  }
}

/**
 * The draft an existing resource edits from. A hand-picked check that was
 * deleted is left out, so saving drops it (the dialog lists it as deleted).
 */
export function aggregateDraftFromResource(
  resource: StatusPageResource,
): AggregateDraft {
  const draft = emptyAggregateDraft();
  draft.publicName = resource.publicName ?? "";

  if (resource.checkGroupUid) {
    draft.groupUid = resource.checkGroupUid;
    draft.groupLabel = resource.check?.name;
  } else if (resource.selector?.labels) {
    draft.source = "labels";
    draft.labels = { ...resource.selector.labels };
  } else if (resource.selector?.checkUids) {
    const missing = new Set(resource.selectorMissingCheckUids ?? []);
    draft.source = "checks";
    draft.checkUids = resource.selector.checkUids.filter(
      (uid) => !missing.has(uid),
    );
  }

  return draft;
}
