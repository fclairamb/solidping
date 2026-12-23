import { useState } from "react";
import { createFileRoute, Link, useNavigate } from "@tanstack/react-router";
import { useTranslation } from "react-i18next";
import { StatusPageTvCard } from "@/components/shared/status-page-tv-card";
import { StalePublicationsBanner } from "@/components/shared/stale-publications-banner";
import { DemoReadOnlyNote } from "@/components/shared/demo-read-only-note";
import { useIsDemoSession } from "@/hooks/use-is-demo-session";
import { isDemoReadOnlyError } from "@/lib/demo";
import {
  AlertTriangle,
  ArrowLeft,
  Eye,
  ExternalLink,
  Palette,
  Pencil,
  Plus,
  Trash2,
  Star,
  GripVertical,
  ChevronUp,
  ChevronDown,
  Megaphone,
} from "lucide-react";
import { toast } from "sonner";
import {
  DndContext,
  PointerSensor,
  KeyboardSensor,
  closestCenter,
  useSensor,
  useSensors,
  type DragEndEvent,
} from "@dnd-kit/core";
import {
  SortableContext,
  arrayMove,
  sortableKeyboardCoordinates,
  useSortable,
  verticalListSortingStrategy,
} from "@dnd-kit/sortable";
import { CSS } from "@dnd-kit/utilities";
import {
  useStatusPage,
  useStalePublications,
  useCreateSection,
  useDeleteSection,
  useUpdateSection,
  useCreateResource,
  useBulkCreateResources,
  useChecksMatching,
  useDeleteResource,
  useDeleteStatusPage,
  useReorderResources,
  useReorderSections,
  useUpdateResource,
  type StatusPageSection,
  type StatusPageResource,
} from "@/api/hooks";
import { Badge } from "@/components/ui/badge";
import { StatusBadge } from "@/components/shared/status-badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Switch } from "@/components/ui/switch";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Label } from "@/components/ui/label";
import { Skeleton } from "@/components/ui/skeleton";
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@/components/ui/tooltip";
import { cn, slugify } from "@/lib/utils";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { CheckPicker } from "@/components/shared/check-picker";
import { CheckMultiPicker } from "@/components/shared/check-multi-picker";
import {
  AggregateMembershipAlert,
  AggregateTargetEditor,
} from "@/components/shared/aggregate-target";
import {
  aggregateDraftComplete,
  aggregateDraftFromResource,
  aggregateRequest,
  emptyAggregateDraft,
  type AggregateDraft,
} from "@/components/shared/aggregate-draft";
import { QueryErrorView } from "@/components/shared/error-views";
import { Alert, AlertDescription } from "@/components/ui/alert";
import {
  SectionMembership,
  membershipFromSelector,
  membershipIsComplete,
  selectorFromMembership,
  type SectionMembershipValue,
} from "@/components/shared/section-membership";
import { SelectorClaimedElsewhereAlert } from "@/components/shared/selector-claimed-elsewhere-alert";
import { ApiError } from "@/api/client";
import { STATUS_BASE } from "@/lib/base-path";

export const Route = createFileRoute("/orgs/$org/status-pages/$statusPageUid/")(
  {
    component: StatusPageDetailPage,
  },
);

function StatusDot({ status }: { status?: string }) {
  const color =
    status === "up"
      ? "bg-green-500"
      : status === "down"
        ? "bg-red-500"
        : status === "degraded"
          ? "bg-yellow-500"
          : "bg-muted-foreground";

  return <div className={`h-2.5 w-2.5 rounded-full ${color}`} />;
}

function EnabledDot({
  enabled,
  enabledLabel,
  disabledLabel,
}: {
  enabled: boolean;
  enabledLabel: string;
  disabledLabel: string;
}) {
  const label = enabled ? enabledLabel : disabledLabel;
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <span
          aria-label={label}
          className={cn(
            "inline-block h-2 w-2 rounded-full shrink-0",
            enabled ? "bg-green-500" : "bg-muted-foreground/40",
          )}
        />
      </TooltipTrigger>
      <TooltipContent>{label}</TooltipContent>
    </Tooltip>
  );
}

function VisibilityDot({
  isPublic,
  publicLabel,
  restrictedLabel,
}: {
  isPublic: boolean;
  publicLabel: string;
  restrictedLabel: string;
}) {
  const label = isPublic ? publicLabel : restrictedLabel;
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <span
          aria-label={label}
          className={cn(
            "inline-block h-2 w-2 rounded-full shrink-0",
            isPublic ? "bg-primary" : "bg-amber-500",
          )}
        />
      </TooltipTrigger>
      <TooltipContent>{label}</TooltipContent>
    </Tooltip>
  );
}

function AddSectionDialog({
  org,
  statusPageUid,
  visibility,
}: {
  org: string;
  statusPageUid: string;
  visibility?: string;
}) {
  const { t } = useTranslation(["statusPages", "common"]);
  const [open, setOpen] = useState(false);
  const [name, setName] = useState("");
  const [slug, setSlug] = useState("");
  const [slugManuallyEdited, setSlugManuallyEdited] = useState(false);
  // Manual is the only default a section may be created with: auto-inclusion
  // has to be an explicit act, never something a form arrives at by itself.
  const [membership, setMembership] = useState<SectionMembershipValue>({
    mode: "manual",
    labels: {},
  });
  const [collapsedByDefault, setCollapsedByDefault] = useState(false);
  const [columns, setColumns] = useState(1);
  const createSection = useCreateSection(org, statusPageUid);
  const isDemoSession = useIsDemoSession();

  const handleSubmit = async () => {
    try {
      const selector = selectorFromMembership(membership);
      await createSection.mutateAsync({
        name,
        slug: slug || slugify(name),
        // Omitted rather than null: on CREATE there is nothing to clear.
        ...(selector ? { selector } : {}),
        settings: { columns, collapsedByDefault },
      });
      toast.success(t("statusPages:sections.created"));
      setName("");
      setSlug("");
      setSlugManuallyEdited(false);
      setMembership({ mode: "manual", labels: {} });
      setCollapsedByDefault(false);
      setColumns(1);
      setOpen(false);
    } catch (err) {
      // One surface, one variant (spec 2026-09-07-02 §B.2): a refused demo
      // write already gets the deduplicated toast from api/client.ts. This
      // trigger is hidden entirely for a demo session (see the early return
      // below), but guard the catch too — belt and braces against a stale
      // render reaching submit.
      if (isDemoReadOnlyError(err)) return;
      toast.error(
        err instanceof ApiError
          ? err.message
          : t("statusPages:sections.createFailed"),
      );
    }
  };

  // POST .../sections is not on the demo write allowlist (spec
  // 2026-09-06-02), so the dialog behind this trigger could only ever end in
  // a refusal toast — hide what cannot be done, like status-pages.index.tsx
  // does for the New status page button (spec 2026-09-07-02 §B.5).
  if (isDemoSession) {
    return <DemoReadOnlyNote testId="status-page-add-section-demo-note" />;
  }

  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <Tooltip>
        <TooltipTrigger asChild>
          <DialogTrigger asChild>
            <Button
              variant="outline"
              size="icon"
              aria-label={t("statusPages:sections.add")}
              data-testid="status-page-add-section-button"
            >
              <Plus className="h-4 w-4" />
            </Button>
          </DialogTrigger>
        </TooltipTrigger>
        <TooltipContent>{t("statusPages:sections.add")}</TooltipContent>
      </Tooltip>
      <DialogContent className="max-h-[90dvh] grid-rows-[auto_minmax(0,1fr)_auto]">
        <DialogHeader>
          <DialogTitle>{t("statusPages:sections.add")}</DialogTitle>
          <DialogDescription>
            {t("statusPages:sections.addDescription")}
          </DialogDescription>
        </DialogHeader>
        <div className="space-y-4 overflow-y-auto py-4">
          {/* Name and slug come FIRST: a section dialog should read as "create
              a section", not as a settings page. Discoverability of the
              dynamic modes is carried by the always-visible legend inside the
              picker below, not by burying the identity fields. */}
          <div className="space-y-2">
            <Label>{t("statusPages:sections.name")}</Label>
            <Input
              value={name}
              onChange={(e) => {
                setName(e.target.value);
                if (!slugManuallyEdited) setSlug(slugify(e.target.value));
              }}
              placeholder={t("statusPages:sections.namePlaceholder")}
            />
          </div>
          <div className="space-y-2">
            <Label>{t("statusPages:sections.slug")}</Label>
            <Input
              value={slug}
              onChange={(e) => {
                setSlug(e.target.value);
                setSlugManuallyEdited(true);
              }}
              placeholder={t("statusPages:sections.slugPlaceholder")}
            />
          </div>
          <SectionMembership
            org={org}
            value={membership}
            onChange={setMembership}
            visibility={visibility}
          />
          <CollapsedByDefaultField
            checked={collapsedByDefault}
            onCheckedChange={setCollapsedByDefault}
          />
          <ColumnsField value={columns} onChange={setColumns} />
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={() => setOpen(false)}>
            {t("common:cancel")}
          </Button>
          <Button
            onClick={handleSubmit}
            disabled={
              !name ||
              !membershipIsComplete(membership) ||
              createSection.isPending
            }
            data-testid="section-create-submit"
          >
            {t("statusPages:sections.create")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

// The "Collapsed by default" switch both section dialogs share. The help text
// says why it is safe: a section that is not fully operational always opens on
// the public page, so a collapsed section can never hide an outage.
function CollapsedByDefaultField({
  checked,
  onCheckedChange,
}: {
  checked: boolean;
  onCheckedChange: (next: boolean) => void;
}) {
  const { t } = useTranslation("statusPages");

  return (
    <div className="flex items-start gap-3">
      <Switch
        id="section-collapsed-by-default"
        data-testid="section-collapsed-by-default-switch"
        checked={checked}
        onCheckedChange={onCheckedChange}
      />
      <div className="space-y-1">
        <Label htmlFor="section-collapsed-by-default">
          {t("sections.collapsedByDefault")}
        </Label>
        <p className="text-xs text-muted-foreground">
          {t("sections.collapsedByDefaultHelp")}
        </p>
      </div>
    </div>
  );
}

// The "Columns" select both section dialogs share (spec 2026-12-03-04).
function ColumnsField({
  value,
  onChange,
}: {
  value: number;
  onChange: (next: number) => void;
}) {
  const { t } = useTranslation("statusPages");

  return (
    <div className="space-y-2">
      <Label htmlFor="section-columns">{t("sections.columns")}</Label>
      <Select value={String(value)} onValueChange={(v) => onChange(Number(v))}>
        <SelectTrigger id="section-columns" data-testid="section-columns-select">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          {[1, 2, 3].map((n) => (
            <SelectItem key={n} value={String(n)}>
              {n}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      <p className="text-xs text-muted-foreground">
        {t("sections.columnsHelp")}
      </p>
    </div>
  );
}

// EditSectionDialog renders inside SectionCard so the useUpdateSection hook
// is bound to a specific section UID; mounting/unmounting per-card keeps the
// hook signature `(org, statusPageUid, sectionUid)` working.
function EditSectionDialog({
  org,
  statusPageUid,
  section,
  visibility,
  open,
  onOpenChange,
}: {
  org: string;
  statusPageUid: string;
  section: StatusPageSection;
  visibility?: string;
  open: boolean;
  onOpenChange: (next: boolean) => void;
}) {
  const { t } = useTranslation(["statusPages", "common"]);
  const [name, setName] = useState(section.name);
  const [slug, setSlug] = useState(section.slug);
  const [membership, setMembership] = useState<SectionMembershipValue>(() =>
    membershipFromSelector(section.selector),
  );
  const [collapsedByDefault, setCollapsedByDefault] = useState(
    section.settings?.collapsedByDefault ?? false,
  );
  const [columns, setColumns] = useState(section.settings?.columns ?? 1);
  const updateSection = useUpdateSection(org, statusPageUid, section.uid);

  const handleSubmit = async () => {
    try {
      // `selector: null` is load-bearing on update — it is what turns a
      // dynamic section back into a hand-curated one (and removes the
      // components the rule owned). Omitting the key would leave it in place.
      await updateSection.mutateAsync({
        name,
        slug: slug || slugify(name),
        selector: selectorFromMembership(membership),
        settings: { columns, collapsedByDefault },
      });
      toast.success(t("statusPages:sections.updated"));
      onOpenChange(false);
    } catch (err) {
      toast.error(
        err instanceof ApiError
          ? err.message
          : t("statusPages:sections.updateFailed"),
      );
    }
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[90dvh] grid-rows-[auto_minmax(0,1fr)_auto]">
        <DialogHeader>
          <DialogTitle>{t("statusPages:sections.editTitle")}</DialogTitle>
          <DialogDescription>
            {t("statusPages:sections.editDescription")}
          </DialogDescription>
        </DialogHeader>
        <div className="space-y-4 overflow-y-auto py-4">
          <div className="space-y-2">
            <Label>{t("statusPages:sections.name")}</Label>
            <Input
              value={name}
              onChange={(e) => setName(e.target.value)}
              placeholder={t("statusPages:sections.namePlaceholder")}
            />
          </div>
          <div className="space-y-2">
            <Label>{t("statusPages:sections.slug")}</Label>
            <Input
              value={slug}
              onChange={(e) => setSlug(e.target.value)}
              placeholder={t("statusPages:sections.slugPlaceholder")}
            />
          </div>
          {/* Keep the section identity first; the legend in this picker carries
              dynamic-membership discoverability for every mode. The missing-
              group warning mirrors the section card's, so the editor explains
              an empty section the same way the page does. */}
          <SectionMembership
            org={org}
            value={membership}
            onChange={setMembership}
            visibility={visibility}
            groupMissing={section.selectorGroupMissing}
          />
          <CollapsedByDefaultField
            checked={collapsedByDefault}
            onCheckedChange={setCollapsedByDefault}
          />
          <ColumnsField value={columns} onChange={setColumns} />
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>
            {t("common:cancel")}
          </Button>
          <Button
            onClick={handleSubmit}
            disabled={
              !name ||
              !membershipIsComplete(membership) ||
              updateSection.isPending
            }
            data-testid="section-edit-submit"
          >
            {t("statusPages:sections.save")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

/**
 * A status page resource targets ONE check, or an aggregated component: a
 * check group, or checks picked by labels or by hand (issue #1273). The three
 * targets are mutually exclusive end to end (API validation and a database
 * check constraint). The dialog therefore picks a KIND first and only ever
 * submits the fields for that kind.
 */
type ResourceTargetKind = "check" | "aggregate";

/**
 * Kind tabs + the matching picker. Shared by the add and the "change target"
 * dialogs so both speak the same exactly-one rule the API enforces.
 */
function ResourceTargetPicker({
  org,
  kind,
  onKindChange,
  selectedUid,
  selectedLabel,
  onSelect,
  aggregate,
  onAggregateChange,
  missingCheckUids,
  excludeCheckUids,
  excludeGroupUids,
  multiCheckUids,
  onMultiCheckChange,
  onAddAllChecks,
  addAllPending,
}: {
  org: string;
  kind: ResourceTargetKind;
  onKindChange: (kind: ResourceTargetKind) => void;
  selectedUid?: string;
  selectedLabel?: string;
  onSelect: (uid: string | undefined, label?: string) => void;
  aggregate: AggregateDraft;
  onAggregateChange: (next: AggregateDraft) => void;
  missingCheckUids?: string[];
  excludeCheckUids?: Set<string>;
  excludeGroupUids?: Set<string>;
  // When onMultiCheckChange is set, the check tab is a multi-select with an
  // "Add all checks" shortcut (one component per check).
  multiCheckUids?: string[];
  onMultiCheckChange?: (uids: string[]) => void;
  onAddAllChecks?: () => void;
  addAllPending?: boolean;
}) {
  const { t } = useTranslation(["statusPages", "common"]);

  return (
    <Tabs
      value={kind}
      onValueChange={(next) =>
        onKindChange(next === "aggregate" ? "aggregate" : "check")
      }
      className="py-2"
    >
      <TabsList className="w-full">
        <TabsTrigger
          value="check"
          className="flex-1"
          data-testid="resource-kind-check"
        >
          {t("statusPages:resources.kindCheck")}
        </TabsTrigger>
        <TabsTrigger
          value="aggregate"
          className="flex-1"
          data-testid="resource-kind-aggregate"
        >
          {t("statusPages:resources.kindAggregate")}
        </TabsTrigger>
      </TabsList>
      <TabsContent value="check" className="pt-4 space-y-2">
        {onMultiCheckChange ? (
          <>
            <CheckMultiPicker
              org={org}
              kind="checks"
              value={multiCheckUids ?? []}
              excludeUids={excludeCheckUids}
              onChange={onMultiCheckChange}
              placeholder={t("statusPages:resources.selectChecks")}
              data-testid="resource-check-multi"
            />
            {onAddAllChecks && (
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={onAddAllChecks}
                disabled={addAllPending}
                data-testid="resource-add-all-checks"
              >
                {t("statusPages:resources.addAllChecks")}
              </Button>
            )}
          </>
        ) : (
          <CheckPicker
            org={org}
            value={kind === "check" ? selectedUid : undefined}
            selectedLabel={kind === "check" ? selectedLabel : undefined}
            excludeUids={excludeCheckUids}
            placeholder={t("statusPages:resources.selectCheck")}
            triggerTestId="resource-check-select"
            onChange={(uid, c) =>
              onSelect(uid, c ? c.name || c.slug || undefined : undefined)
            }
          />
        )}
      </TabsContent>
      <TabsContent value="aggregate" className="pt-4 space-y-2">
        <AggregateTargetEditor
          org={org}
          value={aggregate}
          onChange={onAggregateChange}
          excludeGroupUids={excludeGroupUids}
          missingCheckUids={missingCheckUids}
        />
      </TabsContent>
    </Tabs>
  );
}

/**
 * "Change target" for an existing resource. This is a single-field change (the
 * resource's target), which the dash0 route convention explicitly leaves inline,
 * and it matches how this page already edits its other sub-entities
 * (EditSectionDialog) — a dedicated route for one picker would diverge from the
 * page's own pattern.
 */
function EditResourceTargetDialog({
  org,
  statusPageUid,
  sectionUid,
  resource,
  existingCheckUids,
  existingGroupUids,
}: {
  org: string;
  statusPageUid: string;
  sectionUid: string;
  resource: StatusPageResource;
  existingCheckUids: Set<string>;
  existingGroupUids: Set<string>;
}) {
  const { t } = useTranslation(["statusPages", "common"]);
  const [open, setOpen] = useState(false);
  const initialKind: ResourceTargetKind = resource.checkUid
    ? "check"
    : "aggregate";
  const [kind, setKind] = useState<ResourceTargetKind>(initialKind);
  const [selectedUid, setSelectedUid] = useState<string | undefined>(
    resource.checkUid,
  );
  const [selectedLabel, setSelectedLabel] = useState<string | undefined>(
    resource.checkUid ? resource.check?.name : undefined,
  );
  const [aggregate, setAggregate] = useState<AggregateDraft>(() =>
    aggregateDraftFromResource(resource),
  );
  const updateResource = useUpdateResource(org, statusPageUid, sectionUid);

  const reset = () => {
    setKind(initialKind);
    setSelectedUid(resource.checkUid);
    setSelectedLabel(resource.checkUid ? resource.check?.name : undefined);
    setAggregate(aggregateDraftFromResource(resource));
  };

  const complete =
    kind === "check" ? !!selectedUid : aggregateDraftComplete(aggregate);

  const handleSubmit = async () => {
    if (!complete) return;
    try {
      await updateResource.mutateAsync({
        resourceUid: resource.uid,
        request:
          kind === "check"
            ? { checkUid: selectedUid }
            : aggregateRequest(aggregate),
      });
      toast.success(t("statusPages:resources.targetUpdated"));
      setOpen(false);
    } catch (err) {
      toast.error(
        err instanceof ApiError
          ? err.message
          : t("statusPages:resources.targetUpdateFailed"),
      );
    }
  };

  // The resource's own current target must stay selectable, so it is removed
  // from the exclusion sets it would otherwise be caught by.
  const excludeCheckUids = new Set(existingCheckUids);
  if (resource.checkUid) excludeCheckUids.delete(resource.checkUid);
  const excludeGroupUids = new Set(existingGroupUids);
  if (resource.checkGroupUid) excludeGroupUids.delete(resource.checkGroupUid);

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        setOpen(next);
        if (!next) reset();
      }}
    >
      <DialogTrigger asChild>
        <Button
          variant="ghost"
          size="icon"
          className="h-7 w-7"
          aria-label={t("statusPages:resources.changeTarget")}
          data-testid="resource-edit-target"
        >
          <Pencil className="h-3 w-3" />
        </Button>
      </DialogTrigger>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t("statusPages:resources.changeTarget")}</DialogTitle>
          <DialogDescription>
            {t("statusPages:resources.changeTargetDescription")}
          </DialogDescription>
        </DialogHeader>
        <ResourceTargetPicker
          org={org}
          kind={kind}
          onKindChange={setKind}
          selectedUid={selectedUid}
          selectedLabel={selectedLabel}
          onSelect={(uid, label) => {
            setSelectedUid(uid);
            setSelectedLabel(label);
          }}
          aggregate={aggregate}
          onAggregateChange={setAggregate}
          missingCheckUids={resource.selectorMissingCheckUids}
          excludeCheckUids={excludeCheckUids}
          excludeGroupUids={excludeGroupUids}
        />
        <DialogFooter>
          <Button variant="outline" onClick={() => setOpen(false)}>
            {t("common:cancel")}
          </Button>
          <Button
            onClick={handleSubmit}
            disabled={!complete || updateResource.isPending}
            data-testid="resource-edit-submit"
          >
            {t("statusPages:resources.save")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

const BULK_CHUNK = 200;

function AddResourceDialog({
  org,
  statusPageUid,
  sectionUid,
  existingCheckUids,
  existingGroupUids,
  hideDemoNote = false,
}: {
  org: string;
  statusPageUid: string;
  sectionUid: string;
  existingCheckUids: Set<string>;
  existingGroupUids: Set<string>;
  hideDemoNote?: boolean;
}) {
  const { t } = useTranslation(["statusPages", "common"]);
  const [open, setOpen] = useState(false);
  const [kind, setKind] = useState<ResourceTargetKind>("check");
  const [aggregate, setAggregate] = useState<AggregateDraft>(
    emptyAggregateDraft,
  );
  const [selectedCheckUids, setSelectedCheckUids] = useState<string[]>([]);
  const [wantAll, setWantAll] = useState(false);
  const createResource = useCreateResource(org, statusPageUid, sectionUid);
  const bulkCreate = useBulkCreateResources(org, statusPageUid, sectionUid);
  // Every check of the org, only fetched once "Add all checks" was clicked.
  const allChecks = useChecksMatching(org, {}, open && wantAll);
  const isDemoSession = useIsDemoSession();

  const reset = () => {
    setKind("check");
    setAggregate(emptyAggregateDraft());
    setSelectedCheckUids([]);
    setWantAll(false);
  };

  // "Add all checks" selects every check of the org not yet in the section; the
  // user still reviews the selection and submits.
  const [allConsumed, setAllConsumed] = useState<unknown>(null);
  if (wantAll && allChecks.data && allConsumed !== allChecks.data) {
    setAllConsumed(allChecks.data);
    setSelectedCheckUids(
      allChecks.data
        .map((c) => c.uid)
        .filter((uid): uid is string => !!uid && !existingCheckUids.has(uid)),
    );
    setWantAll(false);
  }

  const handleSubmit = async () => {
    try {
      if (kind === "aggregate") {
        if (!aggregateDraftComplete(aggregate)) return;
        await createResource.mutateAsync(aggregateRequest(aggregate));
        toast.success(t("statusPages:resources.added"));
      } else {
        if (selectedCheckUids.length === 0) return;
        // The server caps one request; chunk beyond it (each chunk is atomic).
        let added = 0;
        let skipped = 0;
        for (let i = 0; i < selectedCheckUids.length; i += BULK_CHUNK) {
          const result = await bulkCreate.mutateAsync(
            selectedCheckUids.slice(i, i + BULK_CHUNK),
          );
          added += result.created.length;
          skipped += result.skipped.length;
        }
        toast.success(
          t("statusPages:resources.addedMany", { count: added }) +
            (skipped > 0
              ? " " + t("statusPages:resources.skippedMany", { count: skipped })
              : ""),
        );
      }
      reset();
      setOpen(false);
    } catch (err) {
      toast.error(
        err instanceof ApiError
          ? err.message
          : t("statusPages:resources.addFailed"),
      );
    }
  };

  // Same story as AddSectionDialog above: POST .../resources is outside the
  // demo write allowlist, so offering the picker would only end in a refusal
  // toast (spec 2026-09-07-02 §B.5).
  // A section card repeats this note once per section, in a header row with no
  // room for it, so it opts out (hideDemoNote): the page-level note says it.
  if (isDemoSession) {
    return hideDemoNote ? null : (
      <DemoReadOnlyNote testId="status-page-add-resource-demo-note" />
    );
  }

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        setOpen(next);
        if (!next) reset();
      }}
    >
      <Tooltip>
        <TooltipTrigger asChild>
          <DialogTrigger asChild>
            <Button
              variant="ghost"
              size="icon"
              aria-label={t("statusPages:resources.add")}
            >
              <Plus className="h-4 w-4" />
            </Button>
          </DialogTrigger>
        </TooltipTrigger>
        <TooltipContent>{t("statusPages:resources.add")}</TooltipContent>
      </Tooltip>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t("statusPages:resources.addToSection")}</DialogTitle>
          <DialogDescription>
            {t("statusPages:resources.addDescription")}
          </DialogDescription>
        </DialogHeader>
        <ResourceTargetPicker
          org={org}
          kind={kind}
          onKindChange={setKind}
          onSelect={() => undefined}
          aggregate={aggregate}
          onAggregateChange={setAggregate}
          excludeCheckUids={existingCheckUids}
          excludeGroupUids={existingGroupUids}
          multiCheckUids={selectedCheckUids}
          onMultiCheckChange={setSelectedCheckUids}
          onAddAllChecks={() => {
            setAllConsumed(null);
            setWantAll(true);
          }}
          addAllPending={wantAll && allChecks.isFetching}
        />
        <DialogFooter>
          <Button variant="outline" onClick={() => setOpen(false)}>
            {t("common:cancel")}
          </Button>
          <Button
            onClick={handleSubmit}
            disabled={
              (kind === "aggregate"
                ? !aggregateDraftComplete(aggregate)
                : selectedCheckUids.length === 0) ||
              createResource.isPending ||
              bulkCreate.isPending
            }
            data-testid="resource-add-submit"
          >
            {kind === "check" && selectedCheckUids.length > 0
              ? t("statusPages:resources.addN", { count: selectedCheckUids.length })
              : t("statusPages:resources.add")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function ResourceRow({
  resource,
  index,
  total,
  neighbors,
  org,
  statusPageUid,
  sectionUid,
  existingCheckUids,
  existingGroupUids,
}: {
  resource: StatusPageResource;
  index: number;
  total: number;
  neighbors: StatusPageResource[];
  org: string;
  statusPageUid: string;
  sectionUid: string;
  existingCheckUids: Set<string>;
  existingGroupUids: Set<string>;
}) {
  const { t } = useTranslation(["statusPages", "common"]);
  const [deleteOpen, setDeleteOpen] = useState(false);
  const deleteResource = useDeleteResource(org, statusPageUid, sectionUid);
  const updateResource = useUpdateResource(org, statusPageUid, sectionUid);
  const managed = resource.managedBySelector === true;
  const resourceName =
    resource.publicName ||
    resource.check?.name ||
    (resource.checkUid ?? resource.checkGroupUid ?? "").slice(0, 8);

  const handleDelete = async () => {
    try {
      await deleteResource.mutateAsync(resource.uid);
      toast.success(t("statusPages:resources.removed"));
    } catch (err) {
      toast.error(
        err instanceof ApiError
          ? err.message
          : t("statusPages:resources.removeFailed"),
      );
    }
  };

  // Swap positions with the adjacent neighbor. Two PATCHes keep the
  // backend's existing semantics intact (no renumbering helper needed).
  const move = async (delta: -1 | 1) => {
    const target = index + delta;
    if (target < 0 || target >= total) return;
    const neighbor = neighbors[target];
    if (!neighbor) return;
    try {
      await Promise.all([
        updateResource.mutateAsync({
          resourceUid: resource.uid,
          request: { position: neighbor.position },
        }),
        updateResource.mutateAsync({
          resourceUid: neighbor.uid,
          request: { position: resource.position },
        }),
      ]);
    } catch (err) {
      toast.error(err instanceof ApiError ? err.message : t("statusPages:resources.reorderFailed"));
    }
  };

  const {
    attributes,
    listeners,
    setNodeRef,
    transform,
    transition,
    isDragging,
  } = useSortable({ id: resource.uid });
  const dragStyle = {
    transform: CSS.Transform.toString(transform),
    transition,
  };

  return (
    <div
      ref={setNodeRef}
      style={dragStyle}
      data-testid="resource-row"
      data-resource-uid={resource.uid}
      className={cn(
        "flex flex-wrap items-center gap-x-3 gap-y-1 py-2 px-3 rounded-md hover:bg-muted/50",
        isDragging && "opacity-60 shadow-md bg-background relative z-10",
      )}
    >
      {/*
        A selector-owned row has no reorder or delete affordance: the section's
        membership rule decides both, and any change made here would be undone
        by the next reconcile. Offering a control that silently reverts is
        worse than not offering it. The spacer keeps the rows aligned.
      */}
      {managed ? (
        <div className="w-4" aria-hidden="true" />
      ) : (
        <button
          type="button"
          className="touch-none cursor-grab active:cursor-grabbing text-muted-foreground/50 hover:text-muted-foreground focus:outline-none focus-visible:ring-2 focus-visible:ring-ring rounded"
          aria-label={t("statusPages:resources.dragHandle")}
          {...attributes}
          {...listeners}
        >
          <GripVertical className="h-4 w-4" />
        </button>
      )}
      {!managed && (
        <div className="flex flex-col -space-y-1">
          <Button
            variant="ghost"
            size="icon"
            className="h-4 w-4 p-0"
            disabled={index === 0 || updateResource.isPending}
            onClick={() => move(-1)}
            aria-label={t("statusPages:resources.moveUp")}
          >
            <ChevronUp className="h-3 w-3" />
          </Button>
          <Button
            variant="ghost"
            size="icon"
            className="h-4 w-4 p-0"
            disabled={index === total - 1 || updateResource.isPending}
            onClick={() => move(1)}
            aria-label={t("statusPages:resources.moveDown")}
          >
            <ChevronDown className="h-3 w-3" />
          </Button>
        </div>
      )}
      <StatusDot status={resource.check?.status} />
      <span
        className="min-w-0 flex-1 basis-32 text-sm"
        data-testid="resource-row-name"
        data-resource-name={resourceName}
      >
        {resourceName}
      </span>
      {/*
        A group resource carries no check type — the public payload deliberately
        omits it — so the row labels the KIND instead. That is dashboard-only
        context; the public page never says a component is aggregated.
      */}
      {resource.selector ? (
        <>
          <Badge
            variant="outline"
            className="text-xs"
            data-testid="resource-row-aggregate-badge"
          >
            {t("statusPages:resources.kindAggregate")}
          </Badge>
          <Badge
            variant="secondary"
            className="text-xs"
            data-testid="resource-member-count"
            data-member-count={resource.memberCount ?? 0}
          >
            {t("statusPages:resources.groupMemberCount", {
              count: resource.memberCount ?? 0,
            })}
          </Badge>
        </>
      ) : resource.checkGroupUid ? (
        <Badge
          variant="outline"
          className="text-xs"
          data-testid="resource-row-group-badge"
        >
          {t("statusPages:resources.kindGroup")}
        </Badge>
      ) : (
        resource.check?.type && (
          <Badge variant="outline" className="text-xs">
            {resource.check.type}
          </Badge>
        )
      )}
      {managed && (
        <Tooltip>
          <TooltipTrigger asChild>
            <Badge
              variant="outline"
              className="text-xs"
              data-testid="resource-row-auto-badge"
            >
              {t("statusPages:sections.membership.autoBadge")}
            </Badge>
          </TooltipTrigger>
          <TooltipContent>
            {t("statusPages:sections.membership.autoTooltip")}
          </TooltipContent>
        </Tooltip>
      )}
      {resource.check?.status && <StatusBadge status={resource.check.status} />}
      {resource.checkUid ? (
        <Link
          to="/orgs/$org/checks/$checkUid"
          params={{ org, checkUid: resource.checkUid }}
          search={{
            graphPeriod: undefined,
            graphFull: undefined,
            region: undefined,
          }}
        >
          <Button
            variant="ghost"
            size="icon"
            className="h-7 w-7"
            aria-label={t("statusPages:detail.view")}
          >
            <Eye className="h-3 w-3" />
          </Button>
        </Link>
      ) : (
        resource.checkGroupUid && (
          <Link
            to="/orgs/$org/check-groups/$uid/edit"
            params={{ org, uid: resource.checkGroupUid }}
          >
            <Button
              variant="ghost"
              size="icon"
              className="h-7 w-7"
              aria-label={t("statusPages:detail.view")}
            >
              <Eye className="h-3 w-3" />
            </Button>
          </Link>
        )
      )}
      {!managed && (
        <EditResourceTargetDialog
          org={org}
          statusPageUid={statusPageUid}
          sectionUid={sectionUid}
          resource={resource}
          existingCheckUids={existingCheckUids}
          existingGroupUids={existingGroupUids}
        />
      )}
      <AlertDialog open={deleteOpen} onOpenChange={setDeleteOpen}>
        {!managed && (
          <Button
            variant="ghost"
            size="icon"
            className="h-7 w-7 text-destructive"
            aria-label={t("statusPages:resources.remove")}
            onClick={() => setDeleteOpen(true)}
          >
            <Trash2 className="h-3 w-3" />
          </Button>
        )}
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>
              {t("statusPages:resources.remove")}
            </AlertDialogTitle>
            <AlertDialogDescription>
              {t("statusPages:resources.removeDescription")}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t("common:cancel")}</AlertDialogCancel>
            <AlertDialogAction onClick={handleDelete}>
              {t("statusPages:resources.removeButton")}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
      {resource.selector && (
        <div className="basis-full">
          <AggregateMembershipAlert resource={resource} />
        </div>
      )}
    </div>
  );
}

function SectionCard({
  section,
  org,
  statusPageUid,
  visibility,
}: {
  section: StatusPageSection;
  org: string;
  statusPageUid: string;
  visibility?: string;
}) {
  const { t } = useTranslation(["statusPages", "common"]);
  const [deleteOpen, setDeleteOpen] = useState(false);
  const [editOpen, setEditOpen] = useState(false);
  const deleteSection = useDeleteSection(org, statusPageUid);
  const reorderResources = useReorderResources(org, statusPageUid, section.uid);

  const {
    attributes,
    listeners,
    setNodeRef,
    transform,
    transition,
    isDragging,
  } = useSortable({ id: section.uid });
  const sortableStyle = {
    transform: CSS.Transform.toString(transform),
    transition,
    opacity: isDragging ? 0.5 : 1,
  };

  // Each kind gets its own exclusion set: a section may hold at most one
  // resource per check and at most one per group (two partial unique indexes).
  const existingCheckUids = new Set(
    (section.resources || [])
      .map((r) => r.checkUid)
      .filter((uid): uid is string => Boolean(uid)),
  );
  const existingGroupUids = new Set(
    (section.resources || [])
      .map((r) => r.checkGroupUid)
      .filter((uid): uid is string => Boolean(uid)),
  );

  // Manual rows always sort first, so the up/down bounds are over that prefix
  // only — the last manual row must not offer "move down" into managed rows it
  // cannot displace.
  const manualResourceCount = (section.resources || []).filter(
    (r) => !r.managedBySelector,
  ).length;

  // Pointer sensor with a small activation distance so click-and-release on
  // the drag handle doesn't get hijacked as a drag (matters for keyboard /
  // accessibility tooling).
  const sensors = useSensors(
    useSensor(PointerSensor, { activationConstraint: { distance: 4 } }),
    useSensor(KeyboardSensor, {
      coordinateGetter: sortableKeyboardCoordinates,
    }),
  );

  const handleDeleteSection = async () => {
    try {
      await deleteSection.mutateAsync(section.uid);
      toast.success(t("statusPages:sections.deleted"));
    } catch (err) {
      toast.error(
        err instanceof ApiError
          ? err.message
          : t("statusPages:sections.deleteFailed"),
      );
    }
  };

  const handleDragEnd = (event: DragEndEvent) => {
    const { active, over } = event;
    if (!over || active.id === over.id) return;
    const items = section.resources ?? [];
    const oldIndex = items.findIndex((r) => r.uid === active.id);
    const newIndex = items.findIndex((r) => r.uid === over.id);
    if (oldIndex === -1 || newIndex === -1) return;
    const reordered = arrayMove(items, oldIndex, newIndex).map((r) => r.uid);
    reorderResources.mutate(reordered, {
      onError: (err) => {
        toast.error(
          err instanceof ApiError ? err.message : t("resources.reorderFailed"),
        );
      },
    });
  };

  return (
    <Card ref={setNodeRef} style={sortableStyle}>
      <CardHeader className="pb-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex min-w-0 items-center gap-2">
            <button
              type="button"
              className="touch-none cursor-grab text-muted-foreground/60 hover:text-muted-foreground focus:outline-none focus-visible:ring-2 focus-visible:ring-ring rounded p-1"
              aria-label={t(
                "statusPages:sections.dragHandle",
                "Drag to reorder section",
              )}
              {...attributes}
              {...listeners}
            >
              <GripVertical className="h-4 w-4" />
            </button>
            <div>
              <CardTitle className="text-lg" data-testid="section-name">{section.name}</CardTitle>
              <CardDescription>{section.slug}</CardDescription>
              {section.settings?.collapsedByDefault && (
                <Badge
                  variant="secondary"
                  className="mt-1"
                  data-testid="section-collapsed-badge"
                >
                  {t("statusPages:sections.collapsedBadge")}
                </Badge>
              )}
              {(section.settings?.columns ?? 1) > 1 && (
                <Badge
                  variant="secondary"
                  className="mt-1"
                  data-testid="section-columns-badge"
                >
                  {t("statusPages:sections.columnsBadge", {
                    count: section.settings?.columns,
                  })}
                </Badge>
              )}
            </div>
          </div>
          <div className="flex gap-1">
            <AddResourceDialog
              org={org}
              statusPageUid={statusPageUid}
              sectionUid={section.uid}
              existingCheckUids={existingCheckUids}
              existingGroupUids={existingGroupUids}
              hideDemoNote
            />
            <Button
              variant="ghost"
              size="icon"
              className="h-8 w-8 text-muted-foreground"
              onClick={() => setEditOpen(true)}
              data-testid="section-edit-button"
              aria-label={t("statusPages:sections.edit")}
              title={t("statusPages:sections.edit")}
            >
              <Pencil className="h-4 w-4" />
            </Button>
            <AlertDialog open={deleteOpen} onOpenChange={setDeleteOpen}>
              <Button
                variant="ghost"
                size="icon"
                className="h-8 w-8 text-destructive hover:text-destructive"
                onClick={() => setDeleteOpen(true)}
                aria-label={t("statusPages:sections.delete")}
                title={t("statusPages:sections.delete")}
              >
                <Trash2 className="h-4 w-4" />
              </Button>
              <AlertDialogContent>
                <AlertDialogHeader>
                  <AlertDialogTitle>
                    {t("statusPages:sections.delete")}
                  </AlertDialogTitle>
                  <AlertDialogDescription>
                    {t("statusPages:sections.deleteDescription")}
                  </AlertDialogDescription>
                </AlertDialogHeader>
                <AlertDialogFooter>
                  <AlertDialogCancel>{t("common:cancel")}</AlertDialogCancel>
                  <AlertDialogAction
                    onClick={handleDeleteSection}
                    variant="destructive"
                  >
                    {t("common:delete")}
                  </AlertDialogAction>
                </AlertDialogFooter>
              </AlertDialogContent>
            </AlertDialog>
          </div>
        </div>
      </CardHeader>
      <EditSectionDialog
        org={org}
        statusPageUid={statusPageUid}
        section={section}
        visibility={visibility}
        open={editOpen}
        onOpenChange={setEditOpen}
      />
      <CardContent className="space-y-3">
        {section.selectorGroupMissing && (
          <Alert variant="warning" data-testid="section-selector-group-missing">
            <AlertTriangle />
            <AlertDescription>
              {t("statusPages:sections.membership.groupMissing")}
            </AlertDescription>
          </Alert>
        )}
        {section.selectorTruncated && (
          <Alert variant="warning" data-testid="section-selector-truncated">
            <AlertTriangle />
            <AlertDescription>
              {t("statusPages:sections.membership.truncated", {
                shown: section.resources?.length ?? 0,
                total: section.selectorMatchTotal ?? 0,
              })}
            </AlertDescription>
          </Alert>
        )}
        <SelectorClaimedElsewhereAlert
          ownResourceCount={section.resources?.length ?? 0}
          claimedElsewhere={section.selectorClaimedElsewhere}
          claimantName={section.selectorClaimedSectionName}
        />
        {section.resources && section.resources.length > 0 ? (
          <DndContext
            sensors={sensors}
            collisionDetection={closestCenter}
            onDragEnd={handleDragEnd}
          >
            {/*
              Only MANUAL rows are sortable. A managed row's position is
              rewritten by the reconciler, so letting it into the sortable set
              would produce a drag that visibly springs back.
            */}
            <SortableContext
              items={section.resources
                .filter((r) => !r.managedBySelector)
                .map((r) => r.uid)}
              strategy={verticalListSortingStrategy}
            >
              <div className="space-y-1">
                {section.resources.map((resource, idx) => (
                  <ResourceRow
                    key={resource.uid}
                    resource={resource}
                    index={idx}
                    total={manualResourceCount}
                    neighbors={section.resources ?? []}
                    org={org}
                    statusPageUid={statusPageUid}
                    sectionUid={section.uid}
                    existingCheckUids={existingCheckUids}
                    existingGroupUids={existingGroupUids}
                  />
                ))}
              </div>
            </SortableContext>
          </DndContext>
        ) : (
          <p className="text-sm text-muted-foreground py-4 text-center">
            {t("statusPages:sections.empty")}
          </p>
        )}
      </CardContent>
    </Card>
  );
}

function StatusPageDetailPage() {
  const { t } = useTranslation(["statusPages", "common"]);
  const { org, statusPageUid } = Route.useParams();
  const navigate = useNavigate();

  const {
    data: page,
    isLoading,
    error,
    refetch,
  } = useStatusPage(org, statusPageUid, { with: "sections" });

  // Scoped to this page: the org-wide feed is filtered down so the banner here
  // never reports an entry sitting on a different status page.
  const stalePublications = useStalePublications(org).filter(
    (entry) => entry.page.uid === statusPageUid || entry.page.slug === statusPageUid,
  );

  const reorderSections = useReorderSections(org, statusPageUid);
  const deleteStatusPage = useDeleteStatusPage(org);
  const [pageDeleteOpen, setPageDeleteOpen] = useState(false);

  const sectionDndSensors = useSensors(
    useSensor(PointerSensor, { activationConstraint: { distance: 4 } }),
    useSensor(KeyboardSensor, {
      coordinateGetter: sortableKeyboardCoordinates,
    }),
  );

  const handleSectionDragEnd = (event: DragEndEvent) => {
    const { active, over } = event;
    if (!over || !page?.sections || active.id === over.id) return;
    const items = page.sections;
    const oldIndex = items.findIndex((s) => s.uid === active.id);
    const newIndex = items.findIndex((s) => s.uid === over.id);
    if (oldIndex === -1 || newIndex === -1) return;
    const reordered = arrayMove(items, oldIndex, newIndex).map((s) => s.uid);
    reorderSections.mutate(reordered, {
      onError: (err) => {
        toast.error(
          err instanceof ApiError ? err.message : t("resources.reorderFailed"),
        );
      },
    });
  };

  const handleDeletePage = async () => {
    if (!page) return;
    try {
      await deleteStatusPage.mutateAsync(page.uid);
      toast.success(t("statusPages:toast.deleted"));
      navigate({ to: "/orgs/$org/status-pages", params: { org } });
    } catch (err) {
      toast.error(
        err instanceof ApiError
          ? err.message
          : t("statusPages:toast.deleteFailed"),
      );
    }
  };

  if (isLoading) {
    return (
      <div className="space-y-6">
        <Skeleton className="h-8 w-64" />
        <Skeleton className="h-48 rounded-lg" />
        <Skeleton className="h-48 rounded-lg" />
      </div>
    );
  }

  if (error) {
    return (
      <QueryErrorView
        error={error}
        org={org}
        resource={t("statusPages:title")}
        backTo="/orgs/$org/status-pages"
        backLabel={t("statusPages:title")}
        onRetry={() => refetch()}
      />
    );
  }

  if (!page) return null;

  return (
    <div className="space-y-6">
      {/*
        Same wrapping as PageHeader: on a phone the title takes the whole row
        and the actions drop below it, instead of squeezing it to nothing.
        From sm up they share the row when both fit.
      */}
      <div className="flex flex-wrap items-start gap-3">
        <div className="min-w-0 flex-1 basis-full sm:basis-40">
          <div className="flex items-center gap-2 flex-wrap">
            <h1
              className="text-xl font-semibold tracking-tight sm:text-2xl truncate"
              data-testid="status-page-detail-title"
            >
              {page.name}
            </h1>
            {page.isDefault && (
              <Star className="h-4 w-4 text-yellow-500 fill-yellow-500 shrink-0" />
            )}
            <EnabledDot
              enabled={page.enabled}
              enabledLabel={t("statusPages:enabled")}
              disabledLabel={t("statusPages:disabled")}
            />
            <VisibilityDot
              isPublic={page.visibility === "public"}
              publicLabel={t("statusPages:visibility.public")}
              restrictedLabel={t("statusPages:visibility.restricted")}
            />
          </div>
          <p
            className="text-muted-foreground mt-1"
            data-testid="status-page-detail-description"
          >
            /{page.slug}
            {page.description && ` - ${page.description}`}
          </p>
        </div>
        <div
          className="flex max-w-full shrink-0 flex-wrap gap-2 sm:ml-auto"
          data-testid="status-page-detail-actions"
        >
          <Link to="/orgs/$org/status-pages" params={{ org }}>
            <Button
              variant="ghost"
              size="icon"
              aria-label={t("statusPages:backToList")}
            >
              <ArrowLeft className="h-4 w-4" />
            </Button>
          </Link>
          <Tooltip>
            <TooltipTrigger asChild>
              <a
                href={`${STATUS_BASE}/${org}/${page.slug}`}
                target="_blank"
                rel="noopener noreferrer"
                data-testid="status-page-view-link"
              >
                <Button
                  variant="outline"
                  aria-label={t("statusPages:detail.view")}
                >
                  <ExternalLink className="sm:mr-2 h-4 w-4" />
                  <span className="hidden sm:inline">
                    {t("statusPages:detail.view")}
                  </span>
                </Button>
              </a>
            </TooltipTrigger>
            <TooltipContent className="sm:hidden">
              {t("statusPages:detail.view")}
            </TooltipContent>
          </Tooltip>
          <Tooltip>
            <TooltipTrigger asChild>
              <Link
                to="/orgs/$org/status-pages/$statusPageUid/incidents/new"
                params={{ org, statusPageUid }}
              >
                <Button
                  variant="outline"
                  aria-label={t("incidents:publications.declareIncident")}
                  data-testid="status-page-declare-incident"
                >
                  <Megaphone className="sm:mr-2 h-4 w-4" />
                  <span className="hidden sm:inline">
                    {t("incidents:publications.declareIncident")}
                  </span>
                </Button>
              </Link>
            </TooltipTrigger>
            <TooltipContent className="sm:hidden">
              {t("incidents:publications.declareIncident")}
            </TooltipContent>
          </Tooltip>
          <Tooltip>
            <TooltipTrigger asChild>
              <Link
                to="/orgs/$org/status-pages/$statusPageUid/appearance"
                params={{ org, statusPageUid }}
              >
                <Button
                  variant="outline"
                  aria-label={t("statusPages:appearance.title")}
                  data-testid="status-page-appearance-nav"
                >
                  <Palette className="sm:mr-2 h-4 w-4" />
                  <span className="hidden sm:inline">
                    {t("statusPages:appearance.title")}
                  </span>
                </Button>
              </Link>
            </TooltipTrigger>
            <TooltipContent className="sm:hidden">
              {t("statusPages:appearance.title")}
            </TooltipContent>
          </Tooltip>
          <Tooltip>
            <TooltipTrigger asChild>
              <Link
                to="/orgs/$org/status-pages/$statusPageUid/edit"
                params={{ org, statusPageUid }}
              >
                <Button variant="outline" aria-label={t("statusPages:edit")}>
                  <Pencil className="sm:mr-2 h-4 w-4" />
                  <span className="hidden sm:inline">
                    {t("statusPages:edit")}
                  </span>
                </Button>
              </Link>
            </TooltipTrigger>
            <TooltipContent className="sm:hidden">
              {t("statusPages:edit")}
            </TooltipContent>
          </Tooltip>
          <AlertDialog open={pageDeleteOpen} onOpenChange={setPageDeleteOpen}>
            <Tooltip>
              <TooltipTrigger asChild>
                <Button
                  variant="outline"
                  className="text-destructive hover:text-destructive"
                  onClick={() => setPageDeleteOpen(true)}
                  aria-label={t("statusPages:delete")}
                >
                  <Trash2 className="sm:mr-2 h-4 w-4" />
                  <span className="hidden sm:inline">
                    {t("statusPages:delete")}
                  </span>
                </Button>
              </TooltipTrigger>
              <TooltipContent className="sm:hidden">
                {t("statusPages:delete")}
              </TooltipContent>
            </Tooltip>
            <AlertDialogContent>
              <AlertDialogHeader>
                <AlertDialogTitle>
                  {t("statusPages:deleteDialog.title")}
                </AlertDialogTitle>
                <AlertDialogDescription>
                  {t("statusPages:deleteDialog.description")}
                </AlertDialogDescription>
              </AlertDialogHeader>
              <AlertDialogFooter>
                <AlertDialogCancel>{t("common:cancel")}</AlertDialogCancel>
                <AlertDialogAction
                  onClick={handleDeletePage}
                  variant="destructive"
                >
                  {t("statusPages:delete")}
                </AlertDialogAction>
              </AlertDialogFooter>
            </AlertDialogContent>
          </AlertDialog>
        </div>
      </div>

      {/*
        Above everything the page is made of: an entry still claiming trouble
        after its incident recovered is the first thing to fix here
        (spec 2026-09-02-05).
      */}
      <StalePublicationsBanner org={org} stale={stalePublications} />

      <StatusPageTvCard org={org} page={page} />

      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 className="text-xl font-semibold">
          {t("statusPages:detail.sections")}
        </h2>
        <AddSectionDialog
          org={org}
          statusPageUid={statusPageUid}
          visibility={page.visibility}
        />
      </div>

      {page.sections && page.sections.length > 0 ? (
        <DndContext
          sensors={sectionDndSensors}
          collisionDetection={closestCenter}
          onDragEnd={handleSectionDragEnd}
        >
          <SortableContext
            items={page.sections.map((s) => s.uid)}
            strategy={verticalListSortingStrategy}
          >
            <div className="space-y-4">
              {page.sections.map((section) => (
                <SectionCard
                  key={section.uid}
                  section={section}
                  org={org}
                  statusPageUid={statusPageUid}
                  visibility={page.visibility}
                />
              ))}
            </div>
          </SortableContext>
        </DndContext>
      ) : (
        <Card>
          <CardContent className="py-8 text-center text-muted-foreground">
            <p className="mb-2">{t("statusPages:detail.noSections")}</p>
            <AddSectionDialog
              org={org}
              statusPageUid={statusPageUid}
              visibility={page.visibility}
            />
          </CardContent>
        </Card>
      )}
    </div>
  );
}
