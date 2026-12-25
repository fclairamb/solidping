// Dev-facing component reference. All in-page labels are intentionally
// hardcoded English — do not add i18n keys for the showcase content.
// Only the sidebar entry (nav:designReference) is translated.

import type { ContextPropertyValues } from "@/lib/knowledge";
import { copyText } from "@/lib/clipboard";
import { type ThemeChoice, useThemeChoice } from "@/lib/theme";
import { ShortcutsList } from "@/components/shortcuts-help";
import { asTranslateFn } from "@/lib/i18n-types";
import { useMemo, useState } from "react";
import { Chip } from "@/components/ui/chip";
import { WebhookHeadersEditor } from "@/components/integrations/webhook-headers-editor";
import { AuditStreamPanel } from "@/components/integrations/audit-stream-panel";
import type { WebhookHeaderRow } from "@/lib/webhook-headers";
import type { AuditStreamFormValue } from "@/lib/audit-stream";
import { Kbd } from "@/components/ui/kbd";
import { HttpTimingCard } from "@/components/checks/http-timing-card";
import { SecretEncryptionPanel } from "@/components/checks/secret-encryption";
import {
  DependencyTreeCanvas,
} from "@/components/dependencies/dependency-tree-canvas";
import {
  DependencyTreePanel,
} from "@/components/dependencies/dependency-tree-panel";
import { useDependencyTreeLayout } from "@/hooks/use-dependency-tree-layout";
import type { CheckGroup, GraphNode } from "@/api/hooks";
import { PortInput, PortChips } from "@/components/checks/form/port-input";
import { Crosshair } from "lucide-react";
import { createFileRoute, Link } from "@tanstack/react-router";
import type { AIGenerationFailed } from "@/api/hooks";
import { AIGenerationFailure, AIGenerationProgress } from "@/components/checks/ai-generation-progress";
import type { AIGenerationState } from "@/components/checks/use-ai-generation-progress";
import {
  Activity,
  AlertCircle,
  AlertTriangle,
  ArrowLeft,
  ArrowRight,
  ArrowUpRight,
  BadgeCheck,
  Bell,
  BookOpen,
  Bot,
  Building,
  Check,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  Copy,
  Ellipsis,
  Folder,
  Server,
  Power,
  Eye,
  FolderPlus,
  Info,
  Building2,
  KeyRound,
  Link2,
  LayoutDashboard,
  Layers,
  ListChecks,
  Loader2,
  LogOut,
  Moon,
  Monitor,
  Globe,
  Inbox,
  MoreVertical,
  Palette,
  Pencil,
  Plus,
  RefreshCw,
  RotateCw,
  Save,
  Search,
  Trash2,
  TrendingUp,
  Upload,
  User2,
  Wand2,
  Webhook,
} from "lucide-react";
import { toast } from "sonner";

import {
  EventTypeBadge,
  EventTypeLabel,
  getEventTone,
} from "@/components/dashboard/event-display";
import { EventLogTable } from "@/components/dashboard/event-log-table";
import {
  CheckTypeBadge,
  CheckTypeIcon,
  CheckTypeTile,
} from "@/components/shared/check-type-identity";
import { CheckMultiPicker } from "@/components/shared/check-multi-picker";
import { CheckGroupPicker } from "@/components/shared/check-group-picker";
import { NewCheckGroupDialog } from "@/components/shared/new-check-group-dialog";
import { ParentGroupField } from "@/components/shared/parent-group-field";
import { CheckGroupSelectItems } from "@/components/shared/check-group-select-items";
import { RecipientsInput } from "@/components/shared/recipients-input";
import { CommentBody } from "@/components/shared/comment-body";
import { TokenChipsInput } from "@/components/shared/token-chips-input";
import { TranslationsEditor } from "@/components/shared/translations-editor";
import type { Translations } from "@/lib/localized-text";
import {
  isValidStatusPattern,
  normalizeStatusPattern,
} from "@/lib/http-status";
import {
  JsonAssertionEditor,
  BodyAssertionEditor,
  HeaderAssertionEditor,
  type AssertionNode,
} from "@/components/checks/json-assertion-editor";
import {
  CollapsibleCode,
  CopyableCode,
  CopyableInline,
} from "@/components/shared/copyable-code";
import { DnsRecordRow } from "@/components/shared/dns-record-row";
import { DocsLink } from "@/components/shared/docs-link";
import { LiveDurationAgo } from "@/components/shared/relative-time";
import { TimeAgo, TimeAgoOrDash } from "@/components/ui/time-ago";
import { ErrorFallbackCard } from "@/components/shared/error-boundary";
import { MaintenanceScheduleSummary } from "@/components/shared/maintenance-schedule-summary";
import { JsonViewer } from "@/components/shared/json-viewer";
import { LabelFilter } from "@/components/shared/label-filter";
import {
  SectionMembership,
  type SectionMembershipValue,
} from "@/components/shared/section-membership";
import { FacetedFilter } from "@/components/shared/faceted-filter";
import { ChecksFilterBar } from "@/components/checks/checks-filter-bar";
import { useChecksFilters, type ChecksFiltersSearch } from "@/components/checks/use-checks-filters";
import { OnboardingChecklistCard } from "@/components/dashboard/onboarding-checklist";
import { AppSettingsLinkItem } from "@/components/layout/app-settings-link";
import { SetupGuideLinkItem } from "@/components/layout/setup-guide-link";
import { GitHubStarPromptCard } from "@/components/dashboard/github-star-prompt";
import { AcquisitionPromptCard } from "@/components/dashboard/acquisition-prompt";
import { PageHeader } from "@/components/shared/page-header";
import { KpiTile } from "@/components/shared/kpi-tile";
import { AVAILABILITY_TIER_STYLE, type AvailabilityTier } from "@/lib/availability-tier";
import { incidentRowClass } from "@/lib/incident-kind";
import {
  SidebarGroup,
  SidebarGroupContent,
  SidebarGroupLabel,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
} from "@/components/ui/sidebar";
import { CouldNotRunBadge, SampleBadge, SamplesNotice } from "@/components/checks/sample";
import { CheckRateLimitBanner } from "@/components/shared/check-rate-limit-banner";
import { StalePublicationsBanner } from "@/components/shared/stale-publications-banner";
import {
  CheckRegionOutageBanner,
  ChecksRegionOutageBanner,
} from "@/components/shared/region-outage-banner";
import { DependencyWarningHint } from "@/components/checks/dependency-warnings";
import {
  DependencyEmptyRow,
  DependencyKindBadge,
  DependencyRow,
  DependencyRowList,
  DependencyRowText,
} from "@/components/checks/dependency-row";
import {
  DiscoveryStateTabs,
  GroupCard,
  groupChecks,
} from "@/components/discovery/discovered-groups";
import type { DiscoveredCheck, DiscoveredCheckState, DiscoveryRelation } from "@/api/hooks";
import { CheckRateMeter } from "@/components/shared/check-rate-meter";
import { StatTile } from "@/components/shared/stat-tile";
import { StatusBadge } from "@/components/shared/status-badge";
import {
  Breadcrumb,
  BreadcrumbItem,
  BreadcrumbPage,
  BreadcrumbSeparator,
  breadcrumbLinkClassName,
} from "@/components/ui/breadcrumb";
import { EvaluationCard } from "@/components/checks/evaluation-card";
import { ScreenshotImageLink } from "@/components/shared/screenshot-image";
import { StatusDot } from "@/components/shared/status-dot";
import { RegionFreshnessList, StaleSince } from "@/components/checks/check-freshness";
import { CheckPlacementDetail } from "@/components/checks/check-placement";
import { CheckRegionalIssueBanner } from "@/components/checks/regional-issue-banner";
import { AutoPlacementSummary } from "@/components/shared/check-form";
import { SupportMessageBubble } from "@/components/support/message-bubble";
import { Ipv6CapabilityBadge } from "@/components/shared/ipv6-capability";
import { BrowserCapabilityIcon } from "@/components/shared/browser-capability";
import { FlappingBadge } from "@/components/shared/flapping-badge";
import { IncidentKindChip } from "@/components/shared/incident-kind-chip";
import {
  formatBudgetSeconds,
  sloBudgetBarClass,
  sloStateBadgeClass,
} from "@/lib/slo-format";
import { BudgetBurndownChart } from "@/components/slos/budget-burndown-chart";
import type {
  Check as CheckModel,
  Event,
  RegionDefinition,
  SloBurndown,
} from "@/api/hooks";
import { AgentVersionCell } from "@/components/shared/agent-version";
import { LiveStatusDot } from "@/components/layout/live-status-dot";
import { ServerVersionIndicator } from "@/components/layout/server-version-indicator";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import {
  ConfirmByTypingButton,
  DangerZone,
} from "@/components/shared/danger-zone";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
  AlertDialogTrigger,
} from "@/components/ui/alert-dialog";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { SegmentedControl } from "@/components/ui/segmented-control";
import { Card, CardContent } from "@/components/ui/card";
import { Logo } from "@/components/ui/logo";
import { AuroraPanel } from "@/components/ui/aurora-panel";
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
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@/components/ui/popover";
import {
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
} from "@/components/ui/tooltip";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { ColorField } from "@/components/ui/color-field";
import { Label } from "@/components/ui/label";
import { PasswordInput } from "@/components/ui/password-input";
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectLabel,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Progress } from "@/components/ui/progress";
import { Skeleton } from "@/components/ui/skeleton";
import { Stepper } from "@/components/ui/stepper";
import {
  PagingCoverageCell,
  EmailOnlyBadge,
} from "@/components/notifications/member-coverage";
import { Switch } from "@/components/ui/switch";
import { CollapsibleSection } from "@/components/ui/collapsible-section";
import { SecondaryDisclosureCard } from "@/components/ui/secondary-disclosure-card";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { Textarea } from "@/components/ui/textarea";
import { CodeTextarea } from "@/components/ui/code-textarea";
import { ContextProperties } from "@/components/knowledge/context-properties";
import { KeyValueRows, type KeyValueRow } from "@/components/ui/key-value-rows";
import { SecretKeyValueRows } from "@/components/ui/secret-key-value-rows";
import { SecretText } from "@/components/ui/secret-text";
import { AnalyticsConsentBanner } from "@/components/shared/analytics-consent-banner";
import { UptimeStrip } from "@/components/ui/uptime-strip";
import { AvailabilityStrip } from "@/components/ui/availability-strip";
import { useIsDarkTheme } from "@/hooks/use-is-dark-theme";
import { TwoFactorChallenge } from "@/components/shared/two-factor-challenge";
import { OAuthProviderButtons } from "@/components/auth/oauth-provider-buttons";
import { ResendConfirmation } from "@/components/auth/resend-confirmation";
import { useDebounce } from "@/lib/use-debounce";
import { cn, slugify } from "@/lib/utils";

export const Route = createFileRoute("/orgs/$org/design-reference")({
  component: DesignReferencePage,
});

// Frozen at module load: calling Date.now() inside the render would be an
// impure read, and these are decorative sample timestamps either way.
const SUPPORT_BUBBLE_INBOUND_AT = new Date(Date.now() - 300_000).toISOString();
const SUPPORT_BUBBLE_OUTBOUND_AT = new Date(Date.now() - 120_000).toISOString();

// Computed once at module scope (not inside a component render) so the
// "N ago" showcase below stays a pure render — see the LiveDurationAgo
// example.
const RELATIVE_TIME_DEMO_SINCE = new Date(
  Date.now() - 5 * 60_000,
).toISOString();
const TIME_AGO_DEMO_DATE = new Date(Date.now() - 46 * 60_000).toISOString();
const LAST_SEEN_SESSION_DEMO_DATE = new Date(
  Date.now() - 21 * 24 * 60 * 60_000,
).toISOString();
const LAST_SEEN_TOKEN_DEMO_DATE = new Date(
  Date.now() - 2 * 60 * 60_000,
).toISOString();

const SECTIONS: { id: string; label: string }[] = [
  { id: "overview", label: "Overview" },
  { id: "conventions", label: "Conventions" },
  { id: "app-chrome", label: "App chrome" },
  { id: "page-header", label: "Page header" },
  { id: "button-placement", label: "Button placement" },
  { id: "docs-link", label: "Docs link" },
  { id: "breadcrumbs", label: "Breadcrumbs" },
  { id: "color-tokens", label: "Color tokens" },
  { id: "brand", label: "Brand" },
  { id: "elevation", label: "Elevation & aurora" },
  { id: "buttons-badges", label: "Buttons & badges" },
  { id: "check-type-badge", label: "Check type identity" },
  { id: "event-tone", label: "Event tone badge" },
  { id: "event-log-table", label: "Event log table" },
  { id: "live-dot", label: "Live & pulse dots" },
  { id: "forms", label: "Forms" },
  { id: "oauth-provider-buttons", label: "OAuth provider buttons" },
  { id: "two-factor-challenge", label: "Two-factor challenge" },
  { id: "resend-confirmation", label: "Resend confirmation" },
  { id: "data-display", label: "Data display" },
  { id: "responsive-table", label: "Responsive table" },
  { id: "list-surface", label: "List surface" },
  { id: "dependency-row", label: "Dependency row" },
  { id: "discovery-suggestions", label: "Discovery suggestions" },
  { id: "comment-bubble", label: "Comment bubble" },
  { id: "copyable-code", label: "Copyable code" },
  { id: "copyable-inline", label: "Copyable inline" },
  { id: "secret-text", label: "Secret text" },
  { id: "dns-record-row", label: "DNS record row" },
  { id: "collapsible-code", label: "Collapsible code" },
  { id: "collapsible-section", label: "Collapsible section" },
  { id: "secondary-disclosure-card", label: "Secondary disclosure card" },
  { id: "sandboxed-preview", label: "Sandboxed preview (iframe)" },
  { id: "stepper", label: "Stepper" },
  { id: "feedback", label: "Feedback" },
  { id: "label-filter", label: "Label filter" },
  { id: "section-membership", label: "Section membership" },
  { id: "faceted-filter", label: "Faceted filter" },
  { id: "checks-filter-bar", label: "Checks filter bar" },
  { id: "check-multi-picker", label: "Check multi-picker" },
  { id: "check-group-picker", label: "Check group picker" },
  { id: "new-check-group-dialog", label: "New check group dialog" },
  { id: "parent-group-field", label: "Parent group field" },
  { id: "check-group-select-items", label: "Group select (tree)" },
  { id: "token-chips-input", label: "Token chips input" },
  { id: "kpi-tiles", label: "KPI tiles" },
  { id: "clickable-status-banner", label: "Clickable status banner" },
  { id: "uptime-strip", label: "Uptime strip" },
  { id: "availability-strip", label: "Availability strip" },
  { id: "jobs-primitives", label: "Jobs primitives" },
  { id: "maintenance-schedule", label: "Maintenance schedule" },
  { id: "stats-strip", label: "Stats strip" },
  { id: "swatch-legend-chips", label: "Swatch-legend chips" },
  { id: "paging-coverage", label: "Paging coverage" },
  { id: "onboarding-checklist", label: "Onboarding checklist" },
  { id: "github-star-prompt", label: "GitHub star prompt" },
  { id: "acquisition-prompt", label: "Acquisition prompt" },
  { id: "magic-wand", label: "Magic wand" },
  { id: "ai-generation-progress", label: "AI generation progress" },
  { id: "http-timing-card", label: "HTTP timing card" },
  { id: "secret-encryption", label: "Secret encryption" },
  { id: "dependency-tree-canvas", label: "Dependency tree canvas" },
  { id: "dependency-tree-panel", label: "Dependency tree detail panel" },
];

function DesignReferencePage() {
  return (
    <div className="space-y-8 pb-24">
      <PageHeader
        icon={Palette}
        title="Design Reference"
        description="A live, scrollable index of every dash0 UI primitive and shared pattern. Copy the import line next to each example. Toggle the theme to verify dark-mode parity. Source: web/dash0/src/routes/orgs/$org/design-reference.tsx."
      />
      <SubNav />
      <OverviewSection />
      <ConventionsSection />
      <AppChromeSection />
      <PageHeaderSection />
      <ButtonPlacementSection />
      <DocsLinkSection />
      <BreadcrumbsSection />
      <ColorTokensSection />
      <BrandSection />
      <ElevationSection />
      <ButtonsBadgesSection />
      <CheckTypeIdentitySection />
      <EventToneSection />
      <EventLogTableSection />
      <LiveDotSection />
      <FormsSection />
      <OAuthProviderButtonsSection />
      <TwoFactorChallengeSection />
      <ResendConfirmationSection />
      <DataDisplaySection />
<KeyboardShortcutsSection />
      <ResponsiveTableSection />
      <ListSurfaceSection />
      <DependencyRowSection />
      <DiscoverySuggestionsSection />
      <CommentBubbleSection />
      <CopyableCodeSection />
      <CopyableInlineSection />
      <SecretTextSection />
      <AnalyticsConsentBannerSection />
      <DnsRecordRowSection />
      <CollapsibleCodeSection />
      <EvidenceImageSection />
      <MutedInlineExternalLinkSection />
      <CollapsibleSectionSection />
      <SecondaryDisclosureCardSection />
      <SandboxedPreviewSection />
      <StepperSection />
      <FeedbackSection />
      <LabelFilterSection />
      <SectionMembershipSection />
      <FacetedFilterSection />
        <ChecksFilterBarSection />
      <CheckMultiPickerSection />
      <CheckGroupPickerSection />
      <NewCheckGroupDialogSection />
      <ParentGroupFieldSection />
      <CheckGroupSelectItemsSection />
      <TokenChipsInputSection />
      <TranslationsEditorSection />
      <JsonAssertionEditorSection />
      <KpiTileSection />
      <ClickableStatusBannerSection />
      <UptimeStripSection />
      <AvailabilityStripSection />
      <JobsPrimitivesSection />
      <MaintenanceScheduleSection />
      <StatsStripSection />
      <SwatchLegendChipsSection />
      <PagingCoverageSection />
      <OnboardingChecklistSection />
      <GitHubStarPromptSection />
      <AcquisitionPromptSection />
      <MagicWandSection />
      <AIGenerationProgressSection />
      <HttpTimingCardSection />
      <SecretEncryptionSection />
      <DependencyTreeCanvasSection />
      <DependencyTreePanelSection />
    </div>
  );
}

function SecretEncryptionSection() {
  const importLine = `import { SecretEncryptionPanel } from "@/components/checks/secret-encryption";

<SecretEncryptionPanel mode="browser" onModeChange={setMode} required={false}
  blocker={null} recipients={recipients} regions={["@dc1"]}
  storedSealed switchedNotice={false}
  replacing={replacing} onReplace={() => setReplacing(true)} />`;
  const recipients = [
    { kind: "agent" as const, region: "@dc1", agentName: "dc1-a", recipient: "age1…", fingerprint: "3f2a9c41aa01bb02" },
    { kind: "agent" as const, region: "@dc1", agentName: "dc1-b", recipient: "age1…", fingerprint: "9c41aa01bb023f2a" },
  ];
  return (
    <Section
      id="secret-encryption"
      title="Secret encryption"
      description="The signature-and-lock toggle on the right of a check's secret inputs (spec 2026-11-08-01), with an info tooltip: off, SolidPing encrypts the secrets; on, they are sealed in the browser for the private agents' keys. The sealed secret input state shows the lock badge with its recipients and the stored-blob notice; the toggle is disabled, with its reason as title, when a shared region is picked."
    >
      <ExampleRow
        preview={
          <div className="w-full max-w-xl space-y-6">
            <SecretEncryptionPanel
              mode="browser"
              onModeChange={() => undefined}
              required={false}
              blocker={null}
              recipients={recipients}
              regions={["@dc1"]}
              storedSealed
              switchedNotice={false}
              replacing={false}
              onReplace={() => undefined}
            />
            <SecretEncryptionPanel
              mode="server"
              onModeChange={() => undefined}
              required={false}
              blocker="sharedRegion"
              recipients={[]}
              regions={["eu-fr"]}
              storedSealed={false}
              switchedNotice
              replacing={false}
              onReplace={() => undefined}
            />
          </div>
        }
        importLine={importLine}
      />
    </Section>
  );
}

function HttpTimingCardSection() {
  const importLine = `import { HttpTimingCard } from "@/components/checks/http-timing-card";

<HttpTimingCard metrics={result.metrics} />`;
  return (
    <Section
      id="http-timing-card"
      title="HTTP timing card"
      description="One horizontal bar per phase of an HTTP probe (redirect, DNS, connect, TLS, server response, download). A phase the probe did not run is not drawn. Used on the result page and, with the bare prop, in the last-result block of the check page."
    >
      <ExampleRow
        preview={
          <div className="w-full max-w-xl">
            <HttpTimingCard
              metrics={{
                dns_time_ms: 12.4,
                connect_time_ms: 31.2,
                tls_time_ms: 58.9,
                ttfb_time_ms: 140.3,
                download_time_ms: 22.1,
              }}
            />
          </div>
        }
        importLine={importLine}
      />
    </Section>
  );
}

function ConventionsSection() {
  return (
    <Section
      id="conventions"
      title="Conventions"
      description="Project-wide rules that shape how routes, forms, and row actions feel across the app. Read once; reach for them whenever you scaffold something new."
    >
      <div className="space-y-4">
        <div className="rounded-md border bg-card p-4 space-y-2">
          <h3 className="text-sm font-semibold">
            Editing always changes the route
          </h3>
          <p className="text-sm text-muted-foreground">
            Editing an entity must navigate to a dedicated route, never open a
            modal dialog. Mirror the create flow:{" "}
            <code className="rounded bg-muted px-1 py-0.5 text-xs">
              /&lt;resource&gt;/new
            </code>{" "}
            for creation,{" "}
            <code className="rounded bg-muted px-1 py-0.5 text-xs">
              /&lt;resource&gt;/$id/edit
            </code>{" "}
            for editing. The edit route renders a full page and reuses the same
            form component as the create route.
          </p>
          <p className="text-sm text-muted-foreground">
            <strong>Why:</strong> routes are bookmarkable, deep-linkable,
            browser-back works as expected, and the URL is the source of truth
            for "what the user is doing." Modal edits hide state, lose on
            accidental backdrop clicks, and don't survive refreshes.
          </p>
          <p className="text-sm text-muted-foreground">
            <strong>Carve-out:</strong> trivial single-field renames may stay
            inline. Anything with a multi-field form goes through a route.
          </p>
        </div>
        <div className="rounded-md border bg-card p-4 space-y-2">
          <h3 className="text-sm font-semibold">
            Row actions: icons, not menus
          </h3>
          <p className="text-sm text-muted-foreground">
            In list/table rows, prefer two ghost icon buttons (
            <code className="rounded bg-muted px-1 py-0.5 text-xs">Pencil</code>{" "}
            for edit,{" "}
            <code className="rounded bg-muted px-1 py-0.5 text-xs">Trash2</code>{" "}
            for delete with{" "}
            <code className="rounded bg-muted px-1 py-0.5 text-xs">
              text-destructive
            </code>
            ) over a{" "}
            <code className="rounded bg-muted px-1 py-0.5 text-xs">
              DropdownMenu
            </code>{" "}
            with a{" "}
            <code className="rounded bg-muted px-1 py-0.5 text-xs">
              MoreVertical
            </code>{" "}
            trigger. The Edit icon links to the edit route; the Delete icon
            opens an{" "}
            <code className="rounded bg-muted px-1 py-0.5 text-xs">
              AlertDialog
            </code>
            . Other per-row actions live on the edit page, not in the row.
          </p>
        </div>
        <div className="rounded-md border bg-card p-4 space-y-3">
          <h3 className="text-sm font-semibold">
            Delete is always red, always a trash bin
          </h3>
          <p className="text-sm text-muted-foreground">
            Every delete (or otherwise irreversible) action is rendered in red
            and paired with the{" "}
            <code className="rounded bg-muted px-1 py-0.5 text-xs">Trash2</code>{" "}
            (trash bin) icon — no exceptions. Use a{" "}
            <code className="rounded bg-muted px-1 py-0.5 text-xs">
              Button variant=&quot;destructive&quot;
            </code>{" "}
            for standalone/prominent buttons, an icon button with{" "}
            <code className="rounded bg-muted px-1 py-0.5 text-xs">
              text-destructive
            </code>{" "}
            in row actions, and{" "}
            <code className="rounded bg-muted px-1 py-0.5 text-xs">
              text-destructive focus:text-destructive
            </code>{" "}
            on the delete item inside a{" "}
            <code className="rounded bg-muted px-1 py-0.5 text-xs">
              DropdownMenu
            </code>
            . Both colors resolve to the{" "}
            <code className="rounded bg-muted px-1 py-0.5 text-xs">
              --destructive
            </code>{" "}
            token so dark mode stays correct. The destructive red is reserved
            for destructive actions — never use it for a neutral or primary
            action, and never delete with a different icon or a muted color.
          </p>
          <div className="flex flex-wrap items-center gap-3">
            <Button variant="destructive" aria-label="Delete">
              <Trash2 />
              <span className="hidden sm:inline">Delete</span>
            </Button>
            <Button
              variant="ghost"
              size="icon"
              className="text-destructive hover:text-destructive"
              aria-label="Delete row"
            >
              <Trash2 />
            </Button>
          </div>
        </div>
      </div>
    </Section>
  );
}

function SubNav() {
  return (
    <nav
      aria-label="Design reference sections"
      className="sticky top-0 z-10 -mx-3 border-b bg-background/80 px-3 py-2 backdrop-blur sm:-mx-4 sm:px-4"
    >
      <ul className="flex flex-wrap gap-2">
        {SECTIONS.map((s) => (
          <li key={s.id}>
            <a
              href={`#${s.id}`}
              className="inline-flex items-center rounded-full border border-border bg-card px-3 py-1 text-xs font-medium text-muted-foreground transition-colors hover:bg-accent hover:text-accent-foreground"
            >
              {s.label}
            </a>
          </li>
        ))}
      </ul>
    </nav>
  );
}

function Section({
  id,
  title,
  description,
  children,
}: {
  id: string;
  title: string;
  description?: string;
  children: React.ReactNode;
}) {
  return (
    <section id={id} className="scroll-mt-20 space-y-4">
      <header>
        <h2 className="text-lg font-semibold tracking-tight">{title}</h2>
        {description ? (
          <p className="mt-1 text-sm text-muted-foreground">{description}</p>
        ) : null}
      </header>
      {children}
    </section>
  );
}

// Static burn-down fixture for the design reference. Fixed timestamps (not
// Date.now()) so the rendered example is identical on every visit.
const designReferenceBurndown: SloBurndown = {
  window: {
    start: "2026-08-01T00:00:00Z",
    end: "2026-09-01T00:00:00Z",
    label: "2026-08",
  },
  targetPct: 99.9,
  budgetTotalSeconds: 2678,
  data: [0, 1, 2, 3, 4, 5, 6].map((day) => ({
    at: new Date(Date.UTC(2026, 7, day + 1)).toISOString(),
    budgetRemainingSeconds: 2678 - day * 380,
    idealRemainingSeconds: Math.round(2678 * (1 - (day + 1) / 31)),
    attainmentPct: 99.94 - day * 0.01,
    hasData: true,
  })),
};

function CodeSnippet({ code }: { code: string }) {
  const [copied, setCopied] = useState(false);

  const onCopy = async () => {
    try {
      await copyText(code);
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1500);
    } catch {
      // Ignore failures silently — the page still shows the code so contributors can copy by hand.
    }
  };

  return (
    <div className="relative">
      <pre className="overflow-x-auto rounded-md border bg-muted/40 px-3 py-2 pr-12 text-xs leading-relaxed">
        <code>{code}</code>
      </pre>
      <button
        type="button"
        onClick={onCopy}
        aria-label={copied ? "Copied" : "Copy to clipboard"}
        className="absolute right-1.5 top-1.5 inline-flex h-7 w-7 items-center justify-center rounded-md text-muted-foreground transition-colors hover:bg-accent hover:text-accent-foreground"
      >
        {copied ? <Check className="h-4 w-4" /> : <Copy className="h-4 w-4" />}
      </button>
    </div>
  );
}

function ExampleRow({
  preview,
  importLine,
}: {
  preview: React.ReactNode;
  importLine: string;
}) {
  // Both tracks are minmax(0,…) and both children carry min-w-0: a grid item
  // defaults to min-width:auto, so without this a preview whose intrinsic
  // min-content is wider than the column (e.g. a max-w-md card at 375px)
  // widens the track and overflows the page instead of wrapping.
  return (
    <div className="grid gap-3 rounded-md border bg-card p-4 md:grid-cols-[minmax(0,1fr)_minmax(0,1fr)] md:items-start">
      <div className="flex min-w-0 flex-wrap items-center gap-2">{preview}</div>
      <div className="min-w-0">
        <CodeSnippet code={importLine} />
      </div>
    </div>
  );
}

function OverviewSection() {
  return (
    <Section
      id="overview"
      title="Overview"
      description="Single-page reference for every shipped UI primitive and shared pattern. Every example renders live; every import line copies clean. Toggle the theme below to verify dark-mode parity without leaving the page."
    >
      <div className="rounded-md border bg-card p-4">
        <PageThemeToggle />
        <p className="mt-3 text-sm text-muted-foreground">
          Tip: open{" "}
          <code className="rounded bg-muted px-1 py-0.5 text-xs">
            web/dash0/src/routes/orgs/$org/design-reference.tsx
          </code>{" "}
          when copying patterns — many examples here lift directly from real
          routes (e.g.{" "}
          <code className="rounded bg-muted px-1 py-0.5 text-xs">
            checks.index.tsx
          </code>
          ) and the source file is the canonical reference.
        </p>
      </div>
    </Section>
  );
}

function PageThemeToggle() {
  const [choice, setChoice] = useThemeChoice();
  const options: { value: ThemeChoice; label: string }[] = [
    { value: "light", label: "Light" },
    { value: "dark", label: "Dark" },
    { value: "dark-gray", label: "Dark gray" },
    { value: "system", label: "System" },
  ];

  return (
    <div className="flex items-center justify-between gap-3">
      <div>
        <p className="text-sm font-medium">Theme</p>
        <p className="text-xs text-muted-foreground">
          Same helper as the sidebar switch: <code>html.dark</code>, plus{" "}
          <code>html.dark-gray</code> for the neutral variant.
        </p>
      </div>
      <div className="flex gap-1" data-testid="design-reference-theme">
        {options.map((option) => (
          <Button
            key={option.value}
            type="button"
            variant={choice === option.value ? "default" : "outline"}
            size="sm"
            onClick={() => setChoice(option.value)}
            aria-pressed={choice === option.value}
            data-testid={`design-reference-theme-${option.value}`}
          >
            {option.label}
          </Button>
        ))}
      </div>
    </div>
  );
}

// Spec 2026-09-24-02: the app chrome. A static replica (inert: nothing in it
// is focusable or clickable) built from the REAL sidebar primitives, so a
// change to the active item, the group label or the tokens shows up here.
const CHROME_REPLICA_ITEMS: {
  group: string;
  items: { label: string; icon: typeof ListChecks; active?: boolean }[];
}[] = [
  {
    group: "Monitoring",
    items: [
      { label: "Dashboard", icon: LayoutDashboard, active: true },
      { label: "Checks", icon: ListChecks },
      { label: "Incidents", icon: AlertTriangle },
    ],
  },
  {
    group: "Alerting",
    items: [
      { label: "Integrations", icon: Webhook },
      { label: "My alerts", icon: Bell },
    ],
  },
];

function SidebarReplica() {
  return (
    <div
      inert
      data-testid="sidebar-replica"
      className="dark flex w-64 max-w-full flex-col overflow-hidden rounded-lg border border-sidebar-border bg-sidebar bg-sidebar-gradient text-sidebar-foreground"
    >
      <div className="flex items-center gap-2 p-4 pb-2">
        <Logo size={28} />
        <div className="flex flex-col gap-0.5 leading-none">
          <span className="text-sm font-bold tracking-[-0.01em]">SolidPing</span>
          <span className="text-xs text-sidebar-muted-foreground">Acme production</span>
        </div>
      </div>
      {CHROME_REPLICA_ITEMS.map(({ group, items }) => (
        <SidebarGroup key={group}>
          <SidebarGroupLabel>{group}</SidebarGroupLabel>
          <SidebarGroupContent>
            <SidebarMenu>
              {items.map(({ label, icon: Icon, active }) => (
                <SidebarMenuItem key={label}>
                  <SidebarMenuButton asChild isActive={active}>
                    <span>
                      <Icon />
                      <span>{label}</span>
                    </span>
                  </SidebarMenuButton>
                </SidebarMenuItem>
              ))}
            </SidebarMenu>
          </SidebarGroupContent>
        </SidebarGroup>
      ))}
      <div className="mt-2 flex items-center justify-around gap-1 border-t border-sidebar-border px-2 py-2">
        <span className="text-xl leading-none">{"\u{1F1FA}\u{1F1F8}"}</span>
        <Moon className="h-4 w-4" />
        <span className="inline-block h-2.5 w-2.5 rounded-full bg-muted-foreground" />
        <span className="text-xs text-muted-foreground">v1.4.0</span>
      </div>
      <div className="flex items-center gap-2 px-4 pb-4 pt-1">
        <div className="flex size-8 items-center justify-center rounded-lg bg-white/10">
          <User2 className="size-4" />
        </div>
        <div className="grid text-sm leading-tight">
          <span className="font-semibold">alice@acme.com</span>
          <span className="text-xs text-sidebar-muted-foreground">Administrator</span>
        </div>
      </div>
    </div>
  );
}

function AppChromeSection() {
  return (
    <Section
      id="app-chrome"
      title="App chrome"
      description="The frame every org page sits in: an always-dark navy sidebar, the page header's icon tile, and a flat content area. Toggle the theme here: the sidebar stays navy in both, dark mode only deepens it."
    >
      <div className="rounded-md border bg-card p-4">
        <PageThemeToggle />
      </div>

      <h3 className="text-sm font-medium">Sidebar: always dark navy</h3>
      <div className="space-y-2 text-sm text-muted-foreground" data-testid="sidebar-rules">
        <p>
          The{" "}
          <code className="rounded bg-muted px-1 py-0.5 text-xs">Sidebar</code>{" "}
          primitive puts{" "}
          <code className="rounded bg-muted px-1 py-0.5 text-xs">class=&quot;dark&quot;</code>{" "}
          on its root (desktop, collapsed icon rail and the mobile sheet alike),
          so everything inside reads the dark tokens in both themes: a{" "}
          <code className="rounded bg-muted px-1 py-0.5 text-xs">text-muted-foreground</code>{" "}
          or{" "}
          <code className="rounded bg-muted px-1 py-0.5 text-xs">hover:bg-accent</code>{" "}
          nested in it just works. Don&apos;t chase light-theme tokens one by
          one. Menus and tooltips opened from it portal to{" "}
          <code className="rounded bg-muted px-1 py-0.5 text-xs">body</code> and
          keep the page&apos;s theme: a light menu opening from the navy is
          expected. The theme toggle reads{" "}
          <code className="rounded bg-muted px-1 py-0.5 text-xs">html.dark</code>,
          never the sidebar&apos;s class.
        </p>
        <p>
          The{" "}
          <code className="rounded bg-muted px-1 py-0.5 text-xs">--sidebar-*</code>{" "}
          tokens are declared on{" "}
          <code className="rounded bg-muted px-1 py-0.5 text-xs">:root</code> and{" "}
          <code className="rounded bg-muted px-1 py-0.5 text-xs">:root.dark</code>{" "}
          only, never in the generic{" "}
          <code className="rounded bg-muted px-1 py-0.5 text-xs">.dark</code>{" "}
          block: the sidebar element carries that class in light mode too, and
          would otherwise pin itself to the dark-mode values. Surface:{" "}
          <code className="rounded bg-muted px-1 py-0.5 text-xs">bg-sidebar bg-sidebar-gradient</code>
          . Active item:{" "}
          <code className="rounded bg-muted px-1 py-0.5 text-xs">--sidebar-active</code>{" "}
          wash, semibold, and a 3px{" "}
          <code className="rounded bg-muted px-1 py-0.5 text-xs">--sidebar-primary</code>{" "}
          cyan bar on the sidebar&apos;s edge. Hover is the flat 5% white{" "}
          <code className="rounded bg-muted px-1 py-0.5 text-xs">--sidebar-accent</code>
          . Group labels and secondary lines use{" "}
          <code className="rounded bg-muted px-1 py-0.5 text-xs">text-sidebar-muted-foreground</code>
          . The crimson logo sits straight on the navy, no tile behind it.
        </p>
      </div>
      <ExampleRow
        preview={<SidebarReplica />}
        importLine={`import { Sidebar, SidebarGroup, SidebarGroupLabel, SidebarMenu, SidebarMenuButton, SidebarMenuItem } from "@/components/ui/sidebar";\n\n// The primitives carry the navy, the dark scope and the active marker.\n// Compose them; don't restyle them per page.\n<SidebarMenuButton asChild isActive={location.pathname === itemPath}>\n  <Link to={item.path} params={{ org }}>\n    <item.icon />\n    <span>{title}</span>\n  </Link>\n</SidebarMenuButton>`}
      />

      <h3 className="text-sm font-medium">Page header tile</h3>
      <p className="text-sm text-muted-foreground">
        Brand tone by default, neutral for third-party logos. Full rules in the{" "}
        <a href="#page-header" className="text-primary hover:underline">
          Page header
        </a>{" "}
        section.
      </p>
      <ExampleRow
        preview={
          <div className="w-full space-y-4">
            <PageHeader icon={LayoutDashboard} title="Dashboard" />
            <PageHeader icon={Webhook} title="Slack" tone="neutral" />
          </div>
        }
        importLine={`<PageHeader icon={LayoutDashboard} title="Dashboard" />\n<PageHeader icon={Webhook} title="Slack" tone="neutral" />`}
      />

      <h3 className="text-sm font-medium">Content area</h3>
      <p className="text-sm text-muted-foreground" data-testid="content-area-rule">
        The org layout owns the gutter: a 16px padding on a phone, 24px from{" "}
        <code className="rounded bg-muted px-1 py-0.5 text-xs">sm</code> up,
        and a{" "}
        <code className="rounded bg-muted px-1 py-0.5 text-xs">max-w-[1400px]</code>{" "}
        centered column so lines and tables stay readable on a wide monitor.
        Pages never add their own outer padding. The background is the plain
        page color, with no glow. The 48px top bar is{" "}
        <code className="rounded bg-muted px-1 py-0.5 text-xs">bg-background/60 backdrop-blur</code>{" "}
        so content scrolling under it stays legible.{" "}
        <code className="rounded bg-muted px-1 py-0.5 text-xs">bg-page-glow</code>{" "}
        survives only behind the auth screens&apos; form column and on /no-org.
      </p>
      <ExampleRow
        preview={
          <div className="w-full overflow-hidden rounded-md border bg-background">
            <div className="flex h-10 items-center border-b bg-background/60 px-3 text-xs text-muted-foreground backdrop-blur">
              Acme production › Dashboard
            </div>
            <div className="px-4 py-4 text-sm sm:px-6 sm:py-6">
              <div className="mx-auto w-full max-w-[1400px] rounded-md border border-dashed p-3 text-muted-foreground">
                Page content, inside the 1400px column.
              </div>
            </div>
          </div>
        }
        importLine={`// Already in routes/orgs/$org.tsx: shown for reference, don't repeat it.\n<div className="relative flex-1 overflow-auto px-4 py-4 sm:px-6 sm:py-6">\n  <div className="mx-auto w-full max-w-[1400px]">\n    <Outlet />\n  </div>\n</div>`}
      />
    </Section>
  );
}

function PageHeaderSection() {
  const pageHeaderSnippet = `// Canonical page header for every list and section page.
// A primary-gradient icon tile (tone="brand", the default), a semibold
// text-xl / sm:text-2xl title, optional subtitle, actions on the right (below
// the title on a phone). tone="neutral" = the flat muted tile, for a
// third-party logo that must keep its own colors.
import { PageHeader } from "@/components/shared/page-header";

<PageHeader
  icon={Globe}
  title="Status pages"
  description="Optional one-line subtitle."
  actions={
    <Button asChild>
      <Link to="/orgs/$org/status-pages/new" params={{ org }}>
        <Plus />
        New page
      </Link>
    </Button>
  }
  docsHref="https://docs.solidping.io/features/status-pages"
  className="flex-wrap"
/>`;
  return (
    <Section
      id="page-header"
      title="Page header"
      description="Every page opens with a page header — the page title plus its right-aligned actions. 'Page title' and 'page header' are the same surface, not two primitives. List and section pages render it with the boxed PageHeader component (@/components/shared/page-header); detail and edit pages compose the header inline: a breadcrumb (never a back arrow) above the title row, with per-record actions on the right. Both patterns are documented here."
    >
      <h3 className="text-sm font-medium">
        List &amp; section pages: the PageHeader component
      </h3>
      <p className="text-sm text-muted-foreground">
        Pass icon, title, an optional description, and right-aligned actions. It
        renders a 36px{" "}
        <code className="rounded bg-muted px-1 py-0.5 text-xs">h-9 w-9 rounded-lg</code>{" "}
        icon tile on the primary gradient with a white icon (
        <code className="rounded bg-muted px-1 py-0.5 text-xs">
          bg-primary-fill bg-primary-gradient text-primary-fill-foreground shadow-xs
        </code>
        , no glow), a{" "}
        <code className="rounded bg-muted px-1 py-0.5 text-xs">
          text-xl font-semibold tracking-tight sm:text-2xl
        </code>{" "}
        title, the muted subtitle below, and the actions on the right. Below{" "}
        <code className="rounded bg-muted px-1 py-0.5 text-xs">sm</code> the
        title block takes the whole row, so the actions wrap below it. Discovery, checks,
        incidents, status-pages, on-call, integrations, badges, me/notifications
        and the rest all ship it — use it for every new page rather than
        hand-rolling an inline header.
      </p>
      <div className="rounded-md border bg-card p-4">
        <PageHeader
          icon={Globe}
          title="Status pages"
          description="Optional one-line subtitle that explains what the page is for."
          actions={
            <Button>
              <Plus />
              New page
            </Button>
          }
          docsHref="https://docs.solidping.io/features/status-pages"
          className="flex-wrap"
        />
      </div>
      <CodeSnippet code={pageHeaderSnippet} />
      <h3 className="text-sm font-medium" id="page-header-tone">
        Tile tone: brand (default) or neutral
      </h3>
      <p className="text-sm text-muted-foreground" data-testid="page-header-tone-rule">
        <code className="rounded bg-muted px-1 py-0.5 text-xs">tone=&quot;brand&quot;</code>{" "}
        is the default and what every product page uses.{" "}
        <code className="rounded bg-muted px-1 py-0.5 text-xs">tone=&quot;neutral&quot;</code>{" "}
        renders the flat{" "}
        <code className="rounded bg-muted px-1 py-0.5 text-xs">bg-muted</code> tile
        for a third-party logo that must keep its own colors (the integration
        detail page shows the provider&apos;s mark on it). Use the prop, not an{" "}
        <code className="rounded bg-muted px-1 py-0.5 text-xs">iconClassName</code>{" "}
        background override.
      </p>
      <ExampleRow
        preview={
          <div className="w-full space-y-4" data-testid="page-header-tones">
            <PageHeader
              icon={ListChecks}
              title="Checks"
              description='tone="brand" (default)'
            />
            <PageHeader
              icon={Webhook}
              title="Slack"
              tone="neutral"
              description='tone="neutral": a provider logo on the flat tile'
            />
          </div>
        }
        importLine={`import { PageHeader } from "@/components/shared/page-header";\n\n<PageHeader icon={ListChecks} title="Checks" />\n\n// Third-party logo: keep its colors on the flat tile.\n<PageHeader icon={integrationIconComponent(integration.type)} title={integration.name} tone="neutral" />`}
      />
      <p className="text-sm text-muted-foreground">
        Notes: pass the same per-page Lucide icon you would have rendered inline
        —{" "}
        <code className="rounded bg-muted px-1 py-0.5 text-xs">PageHeader</code>{" "}
        wraps it in the tinted tile for you. Put the primary action(s) that used
        to sit in the header row (e.g.{" "}
        <code className="rounded bg-muted px-1 py-0.5 text-xs">+ New X</code>,
        export/import, a refresh button) into the{" "}
        <code className="rounded bg-muted px-1 py-0.5 text-xs">actions</code>{" "}
        prop; leave filter/search toolbars on their own row below the header.
        Add{" "}
        <code className="rounded bg-muted px-1 py-0.5 text-xs">
          className="flex-wrap"
        </code>{" "}
        so actions wrap instead of overflowing on mobile. Pass{" "}
        <code className="rounded bg-muted px-1 py-0.5 text-xs">docsHref</code>{" "}
        when a genuinely relevant docs page exists — it renders a small{" "}
        <code className="rounded bg-muted px-1 py-0.5 text-xs">DocsLink</code>{" "}
        next to the actions; omit it rather than pointing at an unrelated page.
        See the{" "}
        <a href="#docs-link" className="text-primary hover:underline">
          Docs link
        </a>{" "}
        section below for the standalone primitive. Detail and edit pages use a
        different header (breadcrumb, title row, one primary and one secondary
        action, the rest in a ⋯ menu), documented just below.
      </p>

      <h3 className="text-sm font-medium">
        Detail pages with many actions: one primary, one secondary, the rest in
        ⋯
      </h3>
      <p className="text-sm text-muted-foreground">
        When a detail page carries more than two actions, do not line them all
        up: nine equal-weight buttons have no hierarchy and the loudest one ends
        up being Delete. The rule: <strong>at most two visible actions</strong>{" "}
        beside the title. The primary one uses{" "}
        <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
          variant=&quot;default&quot;
        </code>
        , the secondary one{" "}
        <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
          outline
        </code>
        , and <strong>everything else goes in a ⋯ overflow menu at every
        width</strong> (
        <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
          Button variant=&quot;outline&quot; size=&quot;icon&quot;
        </code>{" "}
        with an{" "}
        <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
          Ellipsis
        </code>{" "}
        icon and an aria-label). <strong>Delete is always the last menu item</strong>,
        after a separator, in{" "}
        <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
          text-destructive focus:text-destructive
        </code>
        . The layout is a breadcrumb line (back link + current name), then a
        title row (type icon tile, title, status pill, type badge; actions on
        the right), then a muted meta line of facts. The two visible buttons
        show their label from{" "}
        <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">md</code>{" "}
        up and are icon-only below. The check detail page is the reference
        implementation. The breadcrumb is the standalone{" "}
        <a href="#breadcrumbs" className="text-primary hover:underline">
          Breadcrumb
        </a>{" "}
        primitive shown in the example below.
      </p>
      <ExampleRow
        preview={
          <div className="flex w-full flex-col gap-3">
            <Breadcrumb aria-label="Breadcrumb">
              <BreadcrumbItem className="shrink-0">
                <span className={breadcrumbLinkClassName}>
                  <ArrowLeft className="h-3.5 w-3.5" aria-hidden="true" />
                  Checks
                </span>
              </BreadcrumbItem>
              <BreadcrumbSeparator />
              <BreadcrumbItem>
                <BreadcrumbPage>acme.com (http)</BreadcrumbPage>
              </BreadcrumbItem>
            </Breadcrumb>
            <div className="flex flex-wrap items-start gap-3">
              <div className="flex min-w-0 flex-1 basis-76 items-start gap-3">
                <CheckTypeTile type="http" />
                <div className="min-w-0 flex-1">
                  <div className="flex flex-wrap items-center gap-x-3 gap-y-1.5">
                    <h1 className="min-w-0 max-w-full truncate text-2xl font-bold tracking-tight sm:text-3xl">
                      acme.com (http)
                    </h1>
                    <StatusBadge status="up" />
                    <CheckTypeBadge type="http" />
                  </div>
                  <div className="mt-2 flex flex-wrap items-center gap-x-3 gap-y-1 text-sm text-muted-foreground">
                    <span className="inline-flex items-center gap-1">
                      https://acme.com
                      <ArrowUpRight className="h-3.5 w-3.5" aria-hidden="true" />
                    </span>
                    <span className="hidden md:inline">Every 1m</span>
                    <span>3 regions</span>
                    <span>Checked 12s ago</span>
                  </div>
                </div>
              </div>
              <div className="flex shrink-0 items-center gap-2">
                <Button variant="outline" aria-label="Disable">
                  <Power className="h-4 w-4 md:mr-2" />
                  <span className="hidden md:inline">Disable</span>
                </Button>
                <Button aria-label="Edit">
                  <Pencil className="h-4 w-4 md:mr-2" />
                  <span className="hidden md:inline">Edit</span>
                </Button>
                <DropdownMenu>
                  <DropdownMenuTrigger asChild>
                    <Button variant="outline" size="icon" aria-label="More actions">
                      <Ellipsis className="h-4 w-4" />
                    </Button>
                  </DropdownMenuTrigger>
                  <DropdownMenuContent align="end">
                    <DropdownMenuItem>
                      <Copy className="mr-2 h-4 w-4" />
                      Clone
                    </DropdownMenuItem>
                    <DropdownMenuItem>
                      <Link2 className="mr-2 h-4 w-4" />
                      Copy link
                    </DropdownMenuItem>
                    <DropdownMenuItem>
                      <BadgeCheck className="mr-2 h-4 w-4" />
                      Badges
                    </DropdownMenuItem>
                    <DropdownMenuItem>
                      <BookOpen className="mr-2 h-4 w-4" />
                      Documentation
                    </DropdownMenuItem>
                    <DropdownMenuItem>
                      <Globe className="mr-2 h-4 w-4" />
                      Publish on a status page
                    </DropdownMenuItem>
                    <DropdownMenuSeparator />
                    <DropdownMenuItem className="text-destructive focus:text-destructive">
                      <Trash2 className="mr-2 h-4 w-4" />
                      Delete check
                    </DropdownMenuItem>
                  </DropdownMenuContent>
                </DropdownMenu>
              </div>
            </div>
          </div>
        }
        importLine={`import { Breadcrumb, BreadcrumbItem, BreadcrumbPage, BreadcrumbSeparator, breadcrumbLinkClassName } from "@/components/ui/breadcrumb";\n\n<Breadcrumb aria-label={t("breadcrumb")}>\n  <BreadcrumbItem><Link to="/orgs/$org/checks" params={{ org }} className={breadcrumbLinkClassName}><ArrowLeft className="h-3.5 w-3.5" />Checks</Link></BreadcrumbItem>\n  <BreadcrumbSeparator />\n  <BreadcrumbItem><BreadcrumbPage>{name}</BreadcrumbPage></BreadcrumbItem>\n</Breadcrumb>\n<div className="flex flex-wrap items-start gap-3">\n  <div className="min-w-0 flex-1 basis-64">{/* h1 + status pill + type badge, then the muted meta line */}</div>\n  <div className="flex shrink-0 items-center gap-2">\n    <Button variant="outline">…secondary…</Button>\n    <Button>…primary…</Button>\n    <DropdownMenu>{/* Ellipsis trigger; Delete last, after a separator, text-destructive */}</DropdownMenu>\n  </div>\n</div>`}
      />

      <div className="rounded-md border border-dashed bg-muted/30 p-4">
        <p className="text-sm text-muted-foreground">
          <strong className="text-foreground">Legacy (retired):</strong> the
          inline{" "}
          <code className="rounded bg-muted px-1 py-0.5 text-xs">
            &lt;h1 className="text-3xl font-bold …"&gt;
          </code>{" "}
          header with an inline{" "}
          <code className="rounded bg-muted px-1 py-0.5 text-xs">h-7 w-7</code>{" "}
          icon is no longer canonical. Do not reach for it on new pages — and
          migrate any remaining inline headers to{" "}
          <code className="rounded bg-muted px-1 py-0.5 text-xs">
            PageHeader
          </code>{" "}
          so the app stays consistent.
        </p>
      </div>
    </Section>
  );
}

function ButtonPlacementSection() {
  const buttonPlacementSnippet = `// A list page WITH a search/filter toolbar. PageHeader actions holds the
// primary "New X", at most one secondary create action, and a ⋯ menu for the
// org-level tools (import, export, bulk operations, docs). No row of equal
// outline buttons.
<PageHeader
  icon={ListChecks}
  title="Checks"
  actions={
    <>
      <Button variant="outline" aria-label="New group">
        <FolderPlus className="sm:mr-2 h-4 w-4" />
        <span className="hidden sm:inline">New group</span>
      </Button>
      <Button asChild>
        <Link to="/orgs/$org/checks/new" params={{ org }}>
          <Plus className="sm:mr-2 h-4 w-4" />
          <span className="hidden sm:inline">New check</span>
        </Link>
      </Button>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button variant="outline" size="icon" aria-label="More actions">
            <Ellipsis className="h-4 w-4" />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          <DropdownMenuItem onSelect={openImport}><Upload className="mr-2 h-4 w-4" />Import checks…</DropdownMenuItem>
          <DropdownMenuItem onSelect={exportAll}><Download className="mr-2 h-4 w-4" />Export checks</DropdownMenuItem>
          <DropdownMenuSeparator />
          <DropdownMenuItem asChild><a href="https://docs.solidping.io/features/check-types" target="_blank" rel="noreferrer"><BookOpen className="mr-2 h-4 w-4" />Check types docs</a></DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
    </>
  }
/>
// Toolbar: filters on the LEFT (search, faceted triggers, Reset), view controls
// on the RIGHT (result count, grouping toggle, icon-only Refresh). Every
// control is 36px high (h-9).
<div className="flex flex-wrap items-center gap-2">
  <div className="relative w-full min-w-[200px] flex-1 sm:w-auto sm:max-w-sm">
    <Search className="absolute left-3 top-1/2 -translate-y-1/2 h-4 w-4 text-muted-foreground" />
    <Input placeholder="Search…" className="pl-9" />
  </div>
  <FacetedFilter title="Status" options={statusOptions} selected={statusValues} onChange={setStatusValues} />
  <Button variant="ghost" onClick={reset}>Reset <X className="h-4 w-4" /></Button>
  <div className="ml-auto flex items-center gap-2">
    <span className="hidden text-sm text-muted-foreground sm:inline">3 of 42 checks</span>
    <SegmentedControl size="md" value={groupBy} onValueChange={setGroupBy} aria-label="Group by" options={…} />
    <Button variant="outline" size="icon" onClick={() => refetch()} aria-label={t("common:refresh")}>
      <RefreshCw className="h-4 w-4" />
    </Button>
  </div>
</div>

// A page with NO search/filter toolbar (e.g. on-call) keeps Refresh in the
// header, to the left of the primary action:
<PageHeader
  actions={
    <>
      <Button variant="outline" onClick={() => refetch()} aria-label={t("common:refresh")}>
        <RefreshCw className="h-4 w-4 sm:mr-2" />
        <span className="hidden sm:inline" data-testid="refresh-label">{t("common:refresh")}</span>
      </Button>
      <Button asChild>
        <Link to="/orgs/$org/on-call/new" params={{ org }}>Create schedule</Link>
      </Button>
    </>
  }
/>`;

  return (
    <Section
      id="button-placement"
      title="Button placement"
      description="Where a button lives depends on what it does: PageHeader actions change what exists on the page (create, export); the toolbar row below the header changes what you're currently looking at (search, filter, refresh). Row-level Pencil/Trash2 icon buttons are a third, separate surface — documented in Conventions, cross-referenced below."
    >
      <h3 className="text-sm font-medium">
        PageHeader actions: primary, page-level actions only
      </h3>
      <p className="text-sm text-muted-foreground">
        The{" "}
        <code className="rounded bg-muted px-1 py-0.5 text-xs">actions</code>{" "}
        slot on{" "}
        <code className="rounded bg-muted px-1 py-0.5 text-xs">PageHeader</code>{" "}
        is reserved for the page's primary action — typically a single &quot;New
        &lt;resource&gt;&quot; create button, plus at most one secondary create
        action (e.g. &quot;New group&quot;). Org-level tools that run a few
        times a year (import, export, bulk operations, docs) go in a{" "}
        <code className="rounded bg-muted px-1 py-0.5 text-xs">⋯</code> menu
        (<code className="rounded bg-muted px-1 py-0.5 text-xs">Button variant=&quot;outline&quot; size=&quot;icon&quot;</code>{" "}
        with a &quot;More actions&quot; label), never a row of equal outline
        buttons. Same rule as the detail header in Page header above. It is{" "}
        <strong>not</strong> a catch-all toolbar: a page that has a
        search/filter toolbar row below the header does not put Refresh in the
        header — Refresh moves into that row (see below). The one exception is a
        page with <strong>no search toolbar at all</strong> — on-call has no
        search field, so it keeps Refresh in the header, to the left of the
        primary button.
      </p>
      <p className="text-sm text-muted-foreground">
        A third case reads like a toolbar but isn't one:{" "}
        <strong>filters scoped to a single table or card</strong>, rendered
        inside that card's own header next to its title (e.g. a source-type
        select next to a &quot;Scans&quot; card title, or a per-tab status
        filter above one tab's table). That's card-level chrome, not a
        page-level toolbar row — the row this section means sits directly under{" "}
        <code className="rounded bg-muted px-1 py-0.5 text-xs">PageHeader</code>
        , outside and above any card. A page whose only filtering controls are
        card-nested like this has, from the page's point of view, no toolbar at
        all — Refresh stays in the header, per the exception above.
      </p>

      <h3 className="text-sm font-medium">
        Toolbar row: filters left, view controls right
      </h3>
      <p className="text-sm text-muted-foreground">
        Data/view controls live in their own{" "}
        <code className="rounded bg-muted px-1 py-0.5 text-xs">
          flex flex-wrap items-center gap-2
        </code>{" "}
        row below the header, every control 36px high. The{" "}
        <strong>filters go on the left</strong> (search, faceted triggers, a
        Reset button once one is active); the <strong>view controls go on the
        right</strong> (result count, grouping toggle, then an icon-only Refresh
        with a tooltip). Search-only toolbars keep Refresh right of the search
        input — mirror{" "}
        <code className="rounded bg-muted px-1 py-0.5 text-xs">
          integrations.index.tsx
        </code>{" "}
        (search-only toolbar) or{" "}
        <code className="rounded bg-muted px-1 py-0.5 text-xs">
          checks.index.tsx
        </code>{" "}
        (search + faceted filters on the left, count, grouping and Refresh on
        the right).
      </p>

      <div className="space-y-3 rounded-md border bg-card p-4">
        <PageHeader
          icon={Globe}
          title="Status pages"
          actions={
            <Button size="sm">
              <Plus className="mr-2 h-4 w-4" />
              New page
            </Button>
          }
          className="flex-wrap"
        />
        <div className="flex flex-wrap items-center gap-4">
          <div className="relative flex-1 min-w-[200px] max-w-sm">
            <Search className="absolute left-3 top-1/2 -translate-y-1/2 h-4 w-4 text-muted-foreground" />
            <Input placeholder="Search…" className="pl-9" />
          </div>
          <Button variant="outline" size="sm" aria-label="Refresh">
            <RefreshCw className="h-4 w-4 sm:mr-2" />
            <span className="hidden sm:inline" data-testid="refresh-label">Refresh</span>
          </Button>
        </div>
      </div>
      <CodeSnippet code={buttonPlacementSnippet} />

      <p className="text-sm text-muted-foreground">
        Row-level actions — the ghost{" "}
        <code className="rounded bg-muted px-1 py-0.5 text-xs">Pencil</code>/
        <code className="rounded bg-muted px-1 py-0.5 text-xs">Trash2</code>{" "}
        icon-button pair on each table row — are documented separately, see{" "}
        <a href="#conventions" className="text-primary hover:underline">
          Conventions → Row actions
        </a>
        . And the empty state that replaces the table when it has nothing to
        show is documented in{" "}
        <a href="#list-surface" className="text-primary hover:underline">
          List surface → Empty state
        </a>
        .
      </p>
    </Section>
  );
}

function DocsLinkSection() {
  const importLine = `import { DocsLink } from "@/components/shared/docs-link";

<DocsLink href="https://docs.solidping.io/features/check-types" />`;
  return (
    <Section
      id="docs-link"
      title="Docs link"
      description="A small, discreet ghost icon button that opens the docs site (docs.solidping.io) in a new tab. Intended for header-level placement via PageHeader's docsHref prop — see the Page header section above — but usable standalone anywhere a contextual doc link is warranted. Only wire it when a genuinely relevant docs page exists; never point it at a generic landing page like /docs/intro."
    >
      <ExampleRow
        preview={<DocsLink href="https://docs.solidping.io/features/check-types" />}
        importLine={importLine}
      />
      <p className="text-sm text-muted-foreground">
        Renders a{" "}
        <code className="rounded bg-muted px-1 py-0.5 text-xs">BookOpen</code>{" "}
        icon in a ~h-8 w-8 ghost button, with a "Documentation" tooltip and{" "}
        <code className="rounded bg-muted px-1 py-0.5 text-xs">aria-label</code>
        . The <code className="rounded bg-muted px-1 py-0.5 text-xs">href</code>{" "}
        is an absolute URL of the docs site (e.g.{" "}
        <code className="rounded bg-muted px-1 py-0.5 text-xs">
          https://docs.solidping.io/features/...
        </code>
        ), opened with{" "}
        <code className="rounded bg-muted px-1 py-0.5 text-xs">
          target=&quot;_blank&quot; rel=&quot;noopener&quot;
        </code>
        . Header-level links only for now — don't sprinkle field-level docs
        links inside forms in this pass.
      </p>
    </Section>
  );
}

function BreadcrumbsSection() {
  const snippet = `// In web/dash0/src/routes/orgs/$org.tsx, add a section flag and a branch
const isFooBar = matches.some((m) => m.routeId.startsWith("/orgs/$org/foo-bar"));

if (isFooBar) {
  return (
    <span className={activeClass}>
      <FooBarIcon className={iconClass} />
      Foo Bar
    </span>
  );
}`;
  const contextualSnippet = `// Context-driven breadcrumb: reads ?from= to show the correct parent.
// Example: the notification detail route (/orgs/$org/notifications/$notificationUid)
// uses three variants depending on the ?from= search param:

// 1. No ?from= → Integrations > Notification
<Link to="/orgs/$org/integrations" ...><Bell />Integrations</Link>
<BreadcrumbSeparator />
<span className={activeClass}>Notification</span>

// 2. ?from=incident:{uid} → Incidents > {incident title} > Notification
<Link to="/orgs/$org/incidents" ...><AlertTriangle />Incidents</Link>
<BreadcrumbSeparator />
<Link to="/orgs/$org/incidents/$incidentUid" ...>{incidentLabel}</Link>
<BreadcrumbSeparator />
<span className={activeClass}>Notification</span>

// 3. ?from=integration:{uid} → Integrations > {integration name} > Notification
<Link to="/orgs/$org/integrations" ...><Bell />Integrations</Link>
<BreadcrumbSeparator />
<Link to="/orgs/$org/integrations/$integrationUid" ...>{integrationLabel}</Link>
<BreadcrumbSeparator />
<span className={activeClass}>Notification</span>

// The label falls back to uid.slice(0,8) when the page is cold (direct nav,
// no prior fetch). The cached data comes from queryClient.getQueryData(["orgNotification", ...])
// — no waterfall, no extra network request.`;
  return (
    <Section
      id="breadcrumbs"
      title="Breadcrumbs"
      description="Breadcrumbs are route-driven, not a drop-in component. They live in the Breadcrumbs() function inside web/dash0/src/routes/orgs/$org.tsx. Each section adds a flag (isChecks, isIncidents, …) and a branch. The header at the top of this very page is a live example."
    >
      <div className="rounded-md border bg-card p-4">
        <p className="text-sm text-muted-foreground">
          Look at the header bar above the sidebar trigger — the breadcrumb
          shows{" "}
          <code className="rounded bg-muted px-1 py-0.5 text-xs">
            Design Reference
          </code>{" "}
          with the Palette icon. That branch was added alongside the others in{" "}
          <code className="rounded bg-muted px-1 py-0.5 text-xs">$org.tsx</code>
          .
        </p>
      </div>
      <CodeSnippet code={snippet} />
      <div className="rounded-md border bg-card p-4 space-y-2">
        <p className="text-sm font-medium">
          Context-driven breadcrumbs with{" "}
          <code className="rounded bg-muted px-1 py-0.5 text-xs">?from=</code>
        </p>
        <p className="text-sm text-muted-foreground">
          When a detail page can be reached from multiple parent surfaces,
          encode the navigation context in a{" "}
          <code className="rounded bg-muted px-1 py-0.5 text-xs">
            ?from=type:uid
          </code>{" "}
          search param (e.g.{" "}
          <code className="rounded bg-muted px-1 py-0.5 text-xs">
            ?from=incident:abc123
          </code>{" "}
          or{" "}
          <code className="rounded bg-muted px-1 py-0.5 text-xs">
            ?from=integration:xyz
          </code>
          ). The breadcrumb reads the param and renders the matching parent
          chain. Label resolution uses the query cache — no extra fetch. The
          notification detail route (
          <code className="rounded bg-muted px-1 py-0.5 text-xs">
            /orgs/$org/notifications/$notificationUid
          </code>
          ) is the canonical example of this pattern.
        </p>
      </div>
      <CodeSnippet code={contextualSnippet} />
    </Section>
  );
}

const COLOR_TOKENS: { name: string; varName: string; description?: string }[] =
  [
    {
      name: "primary",
      varName: "--primary",
      description:
        "Electric blue, the product color: links, the active tab, focus rings, soft tints (bg-primary/10) and chart-1. Dark mode uses a LIGHT blue (≈8:1 as text on the page). Solid fills use --primary-fill instead.",
    },
    {
      name: "primary-fill",
      varName: "--primary-fill",
      description:
        "The solid blue of the on state of Switch, Checkbox and Stepper, and the fill under --primary-gradient (default Button, page-header tile, Progress). Saturated in both themes, so a white label clears 4.5:1. Dark --primary is too light to carry one.",
    },
    {
      name: "primary-fill-foreground",
      varName: "--primary-fill-foreground",
      description: "Label or glyph on a primary fill (text-primary-fill-foreground). White in both themes.",
    },
    {
      name: "brand",
      varName: "--brand",
      description:
        "Crimson, the logo only (and brand chrome) — never an interactive affordance. The one warm accent in a blue UI.",
    },
    {
      name: "brand-muted",
      varName: "--brand-muted",
      description: "Soft brand wash for header strips",
    },
    {
      name: "destructive",
      varName: "--destructive",
      description: "Delete / irreversible action confirms",
    },
    {
      name: "destructive-foreground",
      varName: "--destructive-foreground",
      description: "Label on a destructive fill",
    },
    {
      name: "accent",
      varName: "--accent",
      description: "Hover/highlight surface",
    },
    {
      name: "control",
      varName: "--control",
      description:
        "Fill of interactive form surfaces (input, textarea, select trigger, outline button). Light raises it to white; dark recesses it below --card. Use bg-control — bg-background is reserved for the page shell, the sidebar rail and the switch thumb.",
    },
    {
      name: "input",
      varName: "--input",
      description:
        "BORDER color of form controls, consumed as border-input — not a fill. The fill is --control; there is deliberately no --input-background.",
    },
    {
      name: "muted-foreground",
      varName: "--muted-foreground",
      description: "Secondary text",
    },
    {
      name: "status-ok",
      varName: "--status-ok",
      description: "Healthy / passing — swatch color (dots, bars, soft tints)",
    },
    {
      name: "status-ok-foreground",
      varName: "--status-ok-foreground",
      description: "Text on a soft status-ok tint (badges, alerts)",
    },
    {
      name: "status-warning",
      varName: "--status-warning",
      description: "Degraded — swatch color",
    },
    {
      name: "status-warning-foreground",
      varName: "--status-warning-foreground",
      description: "Text on a soft status-warning tint",
    },
    {
      name: "status-error",
      varName: "--status-error",
      description: "Failing — swatch color",
    },
    {
      name: "status-error-foreground",
      varName: "--status-error-foreground",
      description: "Text on a soft status-error tint",
    },
  ];

const CHART_TOKENS: { name: string; varName: string; description?: string }[] =
  [
    { name: "chart-1", varName: "--chart-1", description: "= --primary" },
    { name: "chart-2", varName: "--chart-2" },
    { name: "chart-3", varName: "--chart-3" },
    { name: "chart-4", varName: "--chart-4" },
    { name: "chart-5", varName: "--chart-5", description: "Indigo-violet" },
    {
      name: "chart-degraded",
      varName: "--chart-degraded",
      description: "Degraded spans on the response-time chart (= --status-warning)",
    },
  ];

function Swatch({
  varName,
  label,
  description,
}: {
  varName: string;
  label: string;
  description?: string;
}) {
  return (
    <div
      className="flex items-center gap-3 rounded-md border bg-card p-3"
      data-testid="color-swatch"
      data-var-name={varName}
    >
      <div
        className="h-10 w-10 shrink-0 rounded-md border"
        style={{ backgroundColor: `var(${varName})` }}
        data-testid="color-swatch-box"
      />
      <div className="min-w-0 flex-1">
        <p className="text-sm font-medium leading-tight">{label}</p>
        <p className="font-mono text-xs text-muted-foreground">{varName}</p>
        {description ? (
          <p className="mt-0.5 text-xs text-muted-foreground">{description}</p>
        ) : null}
      </div>
    </div>
  );
}

function PortReferenceExample() {
  const [port, setPort] = useState("443");
  return (
    <div className="space-y-2">
      <PortInput value={port} onChange={setPort} placeholder="443" />
      <PortChips type="tcp" value={port} onSelect={setPort} />
    </div>
  );
}

function ButtonsBadgesSection() {
  const { org } = Route.useParams();
  return (
    <Section
      id="buttons-badges"
      title="Buttons & badges"
      description="All variants and sizes shipped today. Pick the one with the least visual weight that still does the job. Action buttons should pair an icon with a short verb and collapse to icon-only on mobile. The detail-page header that composes these into a breadcrumb, title row and primary/secondary/overflow action cluster lives in the Page header section."
    >
      <div className="space-y-4">
        <h3 className="text-sm font-medium">Button variants</h3>
        <ExampleRow
          preview={
            <>
              <Button>Default</Button>
              <Button variant="destructive">Destructive</Button>
              <Button variant="outline">Outline</Button>
              <Button variant="secondary">Secondary</Button>
              <Button variant="ghost">Ghost</Button>
              <Button variant="link">Link</Button>
            </>
          }
          importLine={`import { Button } from "@/components/ui/button";`}
        />
        <h3 className="text-sm font-medium">Chips and port input</h3>
        <ExampleRow
          preview={
            <>
              <Chip>22 SSH</Chip>
              <Chip selected>443 HTTPS</Chip>
            </>
          }
          importLine={`import { Chip } from "@/components/ui/chip";\n// One-click suggested values under a field. Not a toggle group.\n<Chip selected={value === "443"} onClick={() => set("443")}>443 HTTPS</Chip>`}
        />
        <ExampleRow
          preview={<PortReferenceExample />}
          importLine={`import { PortInput, PortChips } from "@/components/checks/form/port-input";\n// Text input (no spinner), digits only, 1-65535; chips for common ports.\n<PortInput value={port} onChange={setPort} placeholder="443" />\n<PortChips type="tcp" value={port} onSelect={setPort} />`}
        />
        <ExampleRow
          preview={<Button variant="brand">Sign in</Button>}
          importLine={`// Auth pages only (login, register…): the crimson of the logo, matching the\n// card's border-t-brand. Everywhere else the primary action is the default variant.\n<Button variant="brand">Sign in</Button>`}
        />

        <h3 className="text-sm font-medium" id="gradients">
          Gradients: tonal, rationed, no glow
        </h3>
        <div
          className="space-y-2 text-sm text-muted-foreground"
          data-testid="gradient-rules"
        >
          <p>
            <strong>One gradient, one blue family.</strong>{" "}
            <code className="rounded bg-muted px-1 py-0.5 text-xs">--primary-gradient</code>{" "}
            goes from cyan-blue to deep electric blue, never into violet. It
            paints three things, always over{" "}
            <code className="rounded bg-muted px-1 py-0.5 text-xs">bg-primary-fill</code>
            : the default Button, the page-header tile (and the onboarding
            card&apos;s tile) and the Progress fill. White clears 4.5:1 on every
            stop.
          </p>
          <p>
            <strong>Status washes say where to look.</strong> A status or
            primary color may fade from one edge of a surface to transparent (
            <code className="rounded bg-muted px-1 py-0.5 text-xs">
              bg-linear-to-r from-status-error/15 to-transparent to-70%
            </code>
            ): the dashboard status banner, a KPI tile&apos;s tone, the
            onboarding &quot;next up&quot; row. Alpha tints, so one class works
            in both themes, and text sits on the faded part.
          </p>
          <p>
            <strong>No glow.</strong> No tinted or colored drop shadow, no
            blurred blob, no glow behind a surface: elevation stays the neutral{" "}
            <code className="rounded bg-muted px-1 py-0.5 text-xs">shadow-card</code>
            . The page glow lives only behind the auth form. Everything else
            (badges, cards, tables, inputs, switches, checkboxes, the other
            Button variants) is flat.
          </p>
          <p>
            <strong>Hover changes color or shadow, never position.</strong>{" "}
            Nothing lifts or translates. The default Button slides its gradient
            to the darker half (
            <code className="rounded bg-muted px-1 py-0.5 text-xs">hover:bg-bottom-right</code>
            , a background-position transition); the other variants are{" "}
            <code className="rounded bg-muted px-1 py-0.5 text-xs">transition-colors</code>
            . Every Button variant is{" "}
            <code className="rounded bg-muted px-1 py-0.5 text-xs">rounded-md</code>{" "}
            and carries a hairline{" "}
            <code className="rounded bg-muted px-1 py-0.5 text-xs">shadow-xs</code>{" "}
            at most.
          </p>
          <p>
            <strong>One primary Button per group.</strong> Next to it,
            everything else is outline, ghost or destructive.
          </p>
          <p>
            <strong>Icons:</strong> children are spaced by{" "}
            <code className="rounded bg-muted px-1 py-0.5 text-xs">gap-2</code>.
            Pass a bare icon (
            <code className="rounded bg-muted px-1 py-0.5 text-xs">&lt;Plus /&gt;</code>
            ). A legacy{" "}
            <code className="rounded bg-muted px-1 py-0.5 text-xs">mr-2</code> on
            it is cancelled by the base{" "}
            <code className="rounded bg-muted px-1 py-0.5 text-xs">[&amp;&gt;svg]:mr-0</code>
            .
          </p>
          <p>
            <strong>Focus:</strong> every Button draws a 2px{" "}
            <code className="rounded bg-muted px-1 py-0.5 text-xs">--ring</code>{" "}
            ring, offset 2px from its edge (
            <code className="rounded bg-muted px-1 py-0.5 text-xs">
              ring-offset-2 ring-offset-background
            </code>
            ), so it stays visible on a solid fill. Text fields show{" "}
            <code className="rounded bg-muted px-1 py-0.5 text-xs">
              border-ring
            </code>{" "}
            plus a 3px ring of --ring at 25%. Tab through the row below.
          </p>
        </div>
        <ExampleRow
          preview={
            <div
              className="flex flex-wrap gap-2"
              data-testid="primary-button-group"
            >
              <Button>
                <Plus />
                Create check
              </Button>
              <Button variant="outline">Cancel</Button>
              <Button variant="ghost">Details</Button>
              <Button variant="destructive">
                <Trash2 />
                Remove
              </Button>
            </div>
          }
          importLine={`// ONE default Button per group: the primary action.\n<div className="flex gap-2">\n  <Button><Plus />Create check</Button>\n  <Button variant="outline">Cancel</Button>\n  <Button variant="ghost">Details</Button>\n  <Button variant="destructive"><Trash2 />Remove</Button>\n</div>\n\n// Default variant (components/ui/button.tsx):\n//   bg-primary-fill bg-primary-gradient text-primary-fill-foreground shadow-xs\n//   transition-[color,background-position] duration-300 hover:bg-bottom-right\n// Focus ring on every Button:\n//   focus-visible:ring-2 ring-ring ring-offset-2 ring-offset-background\n// Text fields (Input, Textarea, Select trigger):\n//   focus-visible:border-ring ring-[3px] ring-ring/25`}
        />

        <h3 className="text-sm font-medium" id="primary-fill">
          Primary fill
        </h3>
        <p className="text-sm text-muted-foreground" data-testid="primary-fill-rule">
          <code className="rounded bg-muted px-1 py-0.5 text-xs">bg-primary-fill</code>{" "}
          with{" "}
          <code className="rounded bg-muted px-1 py-0.5 text-xs">
            text-primary-fill-foreground
          </code>{" "}
          (white) is the solid blue of the on state of Switch, Checkbox and
          Stepper, and the fallback under the primary gradient (default
          Button, page-header tile, Progress). It is a token of its own
          because dark mode&apos;s{" "}
          <code className="rounded bg-muted px-1 py-0.5 text-xs">--primary</code>{" "}
          is a light blue meant for text, too pale to carry a white label. The
          fill stays saturated in both themes. Use it for anything solid blue;
          tints stay on{" "}
          <code className="rounded bg-muted px-1 py-0.5 text-xs">bg-primary/10</code>
          . Toggle the theme to compare.
        </p>
        <ExampleRow
          preview={
            <div
              className="flex flex-wrap items-center gap-3"
              data-testid="primary-fill-example"
            >
              <span
                className="inline-flex h-9 items-center rounded-md bg-primary-fill px-3 text-sm font-medium text-primary-fill-foreground"
                data-testid="primary-fill-solid-example"
              >
                bg-primary-fill
              </span>
              <span
                className="inline-flex h-9 items-center rounded-md bg-primary-fill bg-primary-gradient px-3 text-sm font-medium text-primary-fill-foreground"
                data-testid="primary-gradient-example"
              >
                + bg-primary-gradient
              </span>
              <span className="inline-flex h-9 items-center rounded-md border border-primary/15 bg-primary/10 px-3 text-sm font-medium text-primary">
                bg-primary/10 tint
              </span>
            </div>
          }
          importLine={`// Solid: the fill token, white label, same contrast in both themes.\n<span className="bg-primary-fill text-primary-fill-foreground" />\n// The gradient goes OVER the fill (background-image only; cn() drops it\n// when a later class sets another background color).\n<span className="bg-primary-fill bg-primary-gradient text-primary-fill-foreground" />\n// Soft tint: the default Badge, a "next up" pill.\n<span className="border border-primary/15 bg-primary/10 text-primary" />`}
        />

        <h3 className="text-sm font-medium">On states (primary fill)</h3>
        <p className="text-sm text-muted-foreground">
          A checked switch, a checked checkbox and the stepper&apos;s done dots
          and connectors paint the solid{" "}
          <code className="rounded bg-muted px-1 py-0.5 text-xs">
            bg-primary-fill
          </code>
          ; the progress fill adds the primary gradient on top. The only thing
          on them is a white check glyph. A full Progress with
          destructiveWhenFull (the default) turns{" "}
          <code className="rounded bg-muted px-1 py-0.5 text-xs">
            bg-destructive
          </code>
          .
        </p>
        <ExampleRow
          preview={
            <div className="w-full space-y-4" data-testid="control-on-states">
              <div className="flex flex-wrap items-center gap-4">
                <label className="flex items-center gap-2 text-sm">
                  <Switch defaultChecked />
                  On
                </label>
                <label className="flex items-center gap-2 text-sm">
                  <Switch />
                  Off
                </label>
                <label className="flex items-center gap-2 text-sm">
                  <Checkbox defaultChecked />
                  Checked
                </label>
                <label className="flex items-center gap-2 text-sm">
                  <Checkbox />
                  Unchecked
                </label>
              </div>
              <div className="space-y-2">
                <Progress
                  value={60}
                  max={100}
                  aria-label="Progress at 60%"
                  data-testid="progress-partial"
                />
                <Progress
                  value={100}
                  max={100}
                  aria-label="Progress full (destructive)"
                  data-testid="progress-full-destructive"
                />
              </div>
              <Stepper
                steps={[{ label: "Pick" }, { label: "Mint" }, { label: "Run" }]}
                current={3}
              />
            </div>
          }
          importLine={`import { Switch } from "@/components/ui/switch";\nimport { Checkbox } from "@/components/ui/checkbox";\nimport { Progress } from "@/components/ui/progress";\nimport { Stepper } from "@/components/ui/stepper";\n\n<Switch checked={on} onCheckedChange={setOn} />\n<Checkbox checked={tls} onCheckedChange={(v) => setTls(v === true)} />\n<Progress value={used} max={quota} /> {/* red once used >= quota */}\n<Progress value={done} max={total} destructiveWhenFull={false} />\n<Stepper steps={steps} current={step} />`}
        />

        <h3 className="text-sm font-medium">Button sizes</h3>
        <ExampleRow
          preview={
            <>
              <Button size="sm">Small</Button>
              <Button size="default">Default</Button>
              <Button size="lg">Large</Button>
              <Button size="icon" aria-label="Icon button">
                <ArrowRight />
              </Button>
            </>
          }
          importLine={`import { Button } from "@/components/ui/button";`}
        />

        <h3 className="text-sm font-medium">
          Action buttons (icon + label, mobile collapses to icon)
        </h3>
        <p className="text-sm text-muted-foreground">
          Pair every action with a recognisable icon and a one-word verb. Use{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            Save
          </code>{" "}
          (floppy disk) for save,{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            Trash2
          </code>{" "}
          for delete,{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            Pencil
          </code>{" "}
          for edit, and{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            RotateCw
          </code>{" "}
          for reload. Below the{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">sm</code>{" "}
          breakpoint, the label collapses and only the icon remains: wrap the
          label in{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            &lt;span className=&quot;hidden sm:inline&quot;&gt;
          </code>{" "}
          and pair every button with an{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            aria-label
          </code>{" "}
          so screen readers still announce the action when the text is gone.
          Resize your viewport to verify.
        </p>
        <ExampleRow
          preview={
            <>
              <Button aria-label="Save">
                <Save />
                <span className="hidden sm:inline">Save</span>
              </Button>
              <Button variant="destructive" aria-label="Delete">
                <Trash2 />
                <span className="hidden sm:inline">Delete</span>
              </Button>
              <Button variant="outline" aria-label="Edit">
                <Pencil />
                <span className="hidden sm:inline">Edit</span>
              </Button>
              <Button variant="outline" aria-label="Reload">
                <RotateCw />
                <span className="hidden sm:inline">Reload</span>
              </Button>
            </>
          }
          importLine={`<Button aria-label="Save">\n  <Save />\n  <span className="hidden sm:inline">Save</span>\n</Button>`}
        />

        <h3 className="text-sm font-medium">
          Header refresh button (icon-only on mobile)
        </h3>
        <p className="text-sm text-muted-foreground">
          The canonical list-page refresh control (detail pages rely on live updates and do not carry one). An{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            outline
          </code>{" "}
          button wrapping{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            RefreshCw
          </code>{" "}
          that shows the word <strong>Refresh</strong> from the{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">sm</code>{" "}
          breakpoint up and collapses to icon-only below it. Drop{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            size=&quot;icon&quot;
          </code>{" "}
          so the button sizes to its content, put{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            sm:mr-2
          </code>{" "}
          on the icon so the gap only appears with the label, and keep an{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            aria-label
          </code>{" "}
          for the icon-only state. Add{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            animate-spin
          </code>{" "}
          while the query is refetching. (Use the localized{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            common:refresh
          </code>{" "}
          string on real pages.)
        </p>
        <ExampleRow
          preview={
            <Button variant="outline" aria-label="Refresh">
              <RefreshCw className="h-4 w-4 sm:mr-2" />
              <span className="hidden sm:inline">Refresh</span>
            </Button>
          }
          importLine={`<Button variant="outline" onClick={() => void refetch()} disabled={isRefetching} aria-label={t("common:refresh")}>\n  <RefreshCw className={\`h-4 w-4 sm:mr-2 \${isRefetching ? "animate-spin" : ""}\`} />\n  <span className="hidden sm:inline">{t("common:refresh")}</span>\n</Button>`}
        />

        <h3 className="text-sm font-medium">Badge variants</h3>
        <p className="text-sm text-muted-foreground">
          The default Badge is a soft tint (
          <code className="rounded bg-muted px-1 py-0.5 text-xs">
            border-primary/25 bg-primary/10 text-primary
          </code>
          ), like the status variants, so a badge never competes with the
          primary Button.
        </p>
        <ExampleRow
          preview={
            <>
              <Badge>Default</Badge>
              <Badge variant="secondary">Secondary</Badge>
              <Badge variant="success">Success</Badge>
              <Badge variant="warning">Warning</Badge>
              <Badge variant="destructive">Destructive</Badge>
              <Badge variant="outline">Outline</Badge>
            </>
          }
          importLine={`import { Badge } from "@/components/ui/badge";`}
        />

        <h3 className="text-sm font-medium">
          Button with &quot;Last used&quot; badge
        </h3>
        <p className="text-sm text-muted-foreground">
          The promoted-slot pattern used on the login page: a full-width action
          button carries an inline{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            secondary
          </code>{" "}
          Badge marking the option a returning user picked last. Keep the badge
          last in the button and spaced with{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            ml-2
          </code>
          .
        </p>
        <ExampleRow
          preview={
            <Button variant="outline" className="w-full">
              <KeyRound className="mr-2 h-4 w-4" />
              Sign in with passkey
              <Badge variant="secondary" className="ml-2">
                Last used
              </Badge>
            </Button>
          }
          importLine={`import { Button } from "@/components/ui/button";\nimport { Badge } from "@/components/ui/badge";\n\n<Button variant="outline" className="w-full">\n  <KeyRound className="mr-2 h-4 w-4" />\n  Sign in with passkey\n  <Badge variant="secondary" className="ml-2">Last used</Badge>\n</Button>`}
        />

        <h3 className="text-sm font-medium">Support message bubble</h3>
        <p className="text-sm text-muted-foreground">
          One message in a support-inbox thread. Inbound sits left in{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            bg-muted
          </code>
          , our own replies sit right in{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            bg-primary
          </code>
          , so the thread reads like the WhatsApp/Telegram/SMS conversation the
          person is actually sitting in. The body is rendered as{" "}
          <strong>text, never as markup</strong> — these bodies arrive from
          publicly reachable phone numbers and are attacker-influenced by
          definition. A body stored over the cap shows the truncation note; a
          reply whose provider send failed shows the delivery warning, because a
          failed reply that left no trace is how an operator answers the same
          person twice.
        </p>
        <ExampleRow
          preview={
            <div className="w-full max-w-md space-y-2">
              <SupportMessageBubble
                message={{
                  uid: "m1",
                  threadUid: "t1",
                  channel: "whatsapp",
                  direction: "inbound",
                  body: "is the api down for you too?",
                  rawType: "text",
                  createdAt: SUPPORT_BUBBLE_INBOUND_AT,
                }}
              />
              <SupportMessageBubble
                message={{
                  uid: "m2",
                  threadUid: "t1",
                  channel: "whatsapp",
                  direction: "outbound",
                  body: "looking into it now",
                  rawType: "text",
                  delivery: { status: "failed" },
                  createdAt: SUPPORT_BUBBLE_OUTBOUND_AT,
                }}
              />
            </div>
          }
          importLine={`import { SupportMessageBubble } from "@/components/support/message-bubble";\n\n<SupportMessageBubble message={message} />`}
        />

        <h3 className="text-sm font-medium">Status dot</h3>
        <p className="text-sm text-muted-foreground">
          The small dot rendered beside a check name (listing) and the detail
          header. Colours come from the single source of truth{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            statusStyle()
          </code>{" "}
          so the dot always matches the{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            StatusBadge
          </code>{" "}
          beside it. A <strong>disabled</strong> check (
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            enabled === false
          </code>
          ) renders a neutral grey dot that overrides the last/live status
          colour, so a paused check no longer reads as "healthy & live". Pass a
          localized{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            title
          </code>{" "}
          (the translated "Disabled") for the tooltip and accessible label.
        </p>
        <ExampleRow
          preview={
            <>
              <span className="inline-flex items-center gap-1.5 text-sm">
                <StatusDot status="up" /> Up
              </span>
              <span className="inline-flex items-center gap-1.5 text-sm">
                <StatusDot status="warning" /> Warning
              </span>
              <span className="inline-flex items-center gap-1.5 text-sm">
                <StatusDot status="down" /> Down
              </span>
              <span className="inline-flex items-center gap-1.5 text-sm">
                <StatusDot status="stale" /> No data
              </span>
              <span className="inline-flex items-center gap-1.5 text-sm">
                <StatusDot status="unknown" /> Unknown
              </span>
              <span className="inline-flex items-center gap-1.5 text-sm">
                <StatusDot status="up" enabled={false} title="Disabled" />{" "}
                Disabled
              </span>
            </>
          }
          importLine={`import { StatusDot } from "@/components/shared/status-dot";\n\n<StatusDot\n  status={check.status ?? check.lastResult?.status}\n  enabled={check.enabled}\n  title={check.enabled === false ? t("checks:detail.disabled") : undefined}\n/>`}
        />

        <h3 className="text-sm font-medium">Check status badges</h3>
        <p className="text-sm text-muted-foreground">
          Every check status goes through{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            StatusBadge
          </code>
          , which always reads its label from{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            checks:status.*
          </code>{" "}
          — never the raw wire token. <strong>No data</strong> (
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            stale
          </code>
          , spec 2026-09-25-02) is a check nobody is measuring: no real result
          for max(3 × period, 5 min). It is neither up nor down, so it is gray
          and carries a clock — never green. The raw status stays on{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            data-status
          </code>{" "}
          for tests.
        </p>
        <ExampleRow
          preview={
            <div className="flex flex-wrap items-center gap-2">
              <StatusBadge status="up" />
              <StatusBadge status="warning" />
              <StatusBadge status="validating" />
              <StatusBadge status="down" />
              <StatusBadge status="stale" />
              <StatusBadge status="created" />
            </div>
          }
          importLine={`import { StatusBadge } from "@/components/shared/status-badge";\n\n<StatusBadge status={check.status} />`}
        />

        <h3 className="text-sm font-medium">No data &amp; region freshness</h3>
        <p className="text-sm text-muted-foreground">
          The check detail header of a stale check says how long nobody has
          been looking ("No data since 13:41"), and lists every region's own
          age whenever one of them is silent — a check still reporting from
          another region keeps its status, and this list is how the dead region
          shows up anyway. Both read the server's{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            lastResultAt
          </code>{" "}
          and{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            regionFreshness
          </code>{" "}
          (<code className="text-xs">with=region_freshness</code>), never a
          client-side re-derivation.
        </p>
        <ExampleRow
          preview={
            <div className="space-y-3">
              <div className="flex items-center gap-2">
                <StatusBadge status="stale" />
                <StaleSince check={DESIGN_REF_STALE_CHECK} />
              </div>
              <RegionFreshnessList check={DESIGN_REF_STALE_CHECK} />
            </div>
          }
          importLine={`import { RegionFreshnessList, StaleSince } from "@/components/checks/check-freshness";\n\n<StatusBadge status={check.status} />\n<StaleSince check={check} />\n<RegionFreshnessList check={check} regions={regionsData?.regions} />`}
        />

        <h3 className="text-sm font-medium">Region placement</h3>
        <p className="text-sm text-muted-foreground">
          A check is either <strong>pinned</strong> (it runs from exactly the
          regions the user chose, and never moves) or placed{" "}
          <strong>automatically</strong> (spec 2026-09-25-06): the scheduler
          picks N healthy regions and moves the check off a region that goes
          dark. The form shows the automatic mode as one line with a "Choose
          regions" way out to the pinned picker; the check detail shows the
          placement and the automatic moves (the{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            check.placement_changed
          </code>{" "}
          events).
        </p>
        <ExampleRow
          preview={
            <div className="w-full max-w-md space-y-3">
              <AutoPlacementSummary
                count={2}
                maxCount={4}
                onCountChange={() => {}}
                onChoose={() => {}}
                currentRegions={["Paris (paris)", "Gravelines (gravelines)"]}
              />
              <CheckPlacementDetail org={org} check={DESIGN_REF_AUTO_CHECK} />
            </div>
          }
          importLine={`import { AutoPlacementSummary } from "@/components/shared/check-form";\nimport { CheckPlacementDetail } from "@/components/checks/check-placement";\n\n<CheckPlacementDetail org={org} check={check} regions={regionsData?.regions} />`}
        />

        <h3 className="text-sm font-medium">Regional issue (multi-region quorum)</h3>
        <p className="text-sm text-muted-foreground">
          Spec 2026-09-25-10. A check running from several regions is down
          only when{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            effectiveFailQuorum
          </code>{" "}
          of them fail for the confirmation period. Fewer failing regions is a
          regional issue: the status is a plain amber{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">warning</code>{" "}
          (status0 shows exactly that, nothing more), and the check page says
          which regions and why with the amber banner, never the destructive
          one (no incident is open). The banner reads the server&apos;s{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">regionalIssue</code>{" "}
          and renders nothing without one. The check
          form&apos;s &ldquo;Regions that must fail&rdquo; select (in Incident
          tracking, shown from 2 regions) defaults to Default and says what it
          resolves to for the picked regions.
        </p>
        <ExampleRow
          preview={
            <div className="w-full max-w-md space-y-3">
              <CheckRegionalIssueBanner
                check={DESIGN_REF_REGIONAL_CHECK}
                regions={DESIGN_REFERENCE_REGIONS}
              />
              <CheckPlacementDetail org={org} check={DESIGN_REF_REGIONAL_CHECK} />
            </div>
          }
          importLine={`import { CheckRegionalIssueBanner } from "@/components/checks/regional-issue-banner";\nimport { CheckPlacementDetail } from "@/components/checks/check-placement";\n\n<CheckRegionalIssueBanner check={check} regions={regionsData?.regions} />`}
        />

        <h3 className="text-sm font-medium">IPv6 capability badge</h3>
        <p className="text-sm text-muted-foreground">
          What a region's <strong>live</strong> workers report about their IPv6
          egress (spec 2026-08-15-11). Three states, three renderings —{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            unknown
          </code>{" "}
          means "not reported yet" (no live worker, or an older agent) and must{" "}
          <strong>never</strong> be rendered as{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">no</code>.
          The value is a hint only: it never hides, disables or filters a
          region, because the run-time egress probe is the authority. Use{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            hideUnknown
          </code>{" "}
          on dense inline surfaces (the region picker) — "no" always renders, so
          a missing badge can never be misread as a negative.
        </p>
        <ExampleRow
          preview={
            <>
              <Ipv6CapabilityBadge capability="yes" />
              <Ipv6CapabilityBadge capability="no" />
              <Ipv6CapabilityBadge capability="unknown" />
            </>
          }
          importLine={`import {\n  Ipv6CapabilityBadge,\n  ipv6Capability,\n} from "@/components/shared/ipv6-capability";\n\n<Ipv6CapabilityBadge\n  capability={ipv6Capability(region.capabilities)}\n  hideUnknown={!pinnedIpv6}\n/>`}
        />

        <h3 className="text-sm font-medium">Single-region select (discovery)</h3>
        <p className="text-sm text-muted-foreground">
          Where a scan runs (spec 2026-10-22-05). A plain single-select, not the
          check-form checkbox grid. The first option is the server itself and is
          dropped when the server cannot run the scan; a private region whose{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            capabilities.discovery
          </code>{" "}
          is not{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">yes</code>{" "}
          is disabled with a hint. The value sent is the region slug (
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">@dc1</code>
          ).
        </p>
        <ExampleRow
          preview={
            <Select defaultValue="@dc1">
              <SelectTrigger className="w-64" aria-label="Run from">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="__server__">Server (default)</SelectItem>
                <SelectItem value="@dc1">@dc1</SelectItem>
                <SelectItem value="@dc2" disabled>
                  @dc2 · discovery not enabled
                </SelectItem>
              </SelectContent>
            </Select>
          }
          importLine={`import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";\n\n<SelectItem value={r.slug} disabled={r.capabilities?.discovery !== "yes"}>\n  {r.name}\n</SelectItem>`}
        />

        <h3 className="text-sm font-medium">Browser capability icon</h3>
        <p className="text-sm text-muted-foreground">
          What a region's <strong>live</strong> workers report about having a
          headless browser available (spec 2026-08-26-01). Same three-state
          contract as the IPv6 badge above —{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            unknown
          </code>{" "}
          means "not reported yet" and must <strong>never</strong> be rendered
          as{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">no</code>.
          Rendered as a single icon with no label text — a second text badge
          next to IPv6 would crowd the region picker — so the state lives in the
          icon's color and the tooltip. The value is a hint only: it never
          hides, disables or filters a region. Use{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            hideUnknown
          </code>{" "}
          on dense inline surfaces (the region picker) — "no" always renders, so
          a missing icon can never be misread as a negative.
        </p>
        <ExampleRow
          preview={
            <>
              <BrowserCapabilityIcon capability="yes" />
              <BrowserCapabilityIcon capability="no" />
              <BrowserCapabilityIcon capability="unknown" />
            </>
          }
          importLine={`import {\n  BrowserCapabilityIcon,\n  browserCapability,\n} from "@/components/shared/browser-capability";\n\n<BrowserCapabilityIcon\n  capability={browserCapability(region.capabilities)}\n  hideUnknown={type !== "browser"}\n/>`}
        />

        <h3 className="text-sm font-medium">Flapping badge</h3>
        <p className="text-sm text-muted-foreground">
          "Flapping ×N" for an incident that opened or reopened at an escalated
          adaptive-recovery flap level (spec 2026-08-24-05,
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            incident.flapLevel
          </code>
          ). Used identically on the incidents list and the incident detail page
          — one component so the amber tone (
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            flappingBadgeClass
          </code>
          ) can never drift between the two. The component does not self-hide —
          callers guard on{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            flapLevel &gt; 0
          </code>
          .
        </p>
        <ExampleRow
          preview={
            <div className="flex flex-wrap items-center gap-2">
              <FlappingBadge flapLevel={1} t={asTranslateFn(designReferenceFlappingT)} />
              <FlappingBadge flapLevel={3} t={asTranslateFn(designReferenceFlappingT)} />
            </div>
          }
          importLine={`import { FlappingBadge } from "@/components/shared/flapping-badge";\n\n{(incident.flapLevel ?? 0) > 0 && (\n  <FlappingBadge flapLevel={incident.flapLevel} t={t} />\n)}`}
        />

        <h3 className="text-sm font-medium">Incident kind chip</h3>
        <p className="text-sm text-muted-foreground">
          What an incident is <em>about</em> (spec 2026-09-27-02):{" "}
          <strong>Down</strong> (red, an outage), <strong>Degraded</strong>{" "}
          (amber, intermittence or latency) and <strong>SLO burn</strong>{" "}
          (violet, an error-budget burn alert). Kind and state read
          independently: an active incident gets a tinted fill and border, a
          resolved one a transparent fill and a neutral border while the icon
          and label keep the kind colour. A missing or unknown kind renders as
          Down, since every pre-existing incident is an outage. It replaces the
          active/resolved status dot on the incidents list; the kind colour
          itself comes from{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            incidentKindTextClass
          </code>{" "}
          (lib/incident-kind.ts), so copy next to the chip (the list&apos;s
          &quot;ongoing · 8m&quot;) matches it.
        </p>
        <ExampleRow
          preview={
            <div
              className="grid grid-cols-3 gap-2"
              data-testid="incident-kind-chip-matrix"
            >
              {(["active", "resolved"] as const).map((state) =>
                (["check", "degraded", "slo_burn"] as const).map((kind) => (
                  <IncidentKindChip
                    key={`${state}-${kind}`}
                    kind={kind}
                    state={state}
                  />
                )),
              )}
            </div>
          }
          importLine={`import { IncidentKindChip } from "@/components/shared/incident-kind-chip";\n\n<IncidentKindChip kind={incident.kind} state={incident.state} />`}
        />

        <h3 className="text-sm font-medium">Open-incident row tint</h3>
        <p className="text-sm text-muted-foreground">
          The incidents list tints a row whose incident has not ended yet, so
          that <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            state=all
          </code>{" "}
          separates what is happening from what ended without the chip saying
          it twice. The colour follows the kind, one step lighter than the
          chip&apos;s fill so the chip stays the stronger element on top of it:
          light red for an outage, light amber for a degraded check, light
          violet for an SLO burn. A resolved row keeps the card&apos;s own
          background — the tint is the whole signal.{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            incidentRowClass
          </code>{" "}
          (lib/incident-kind.ts) returns the tint, or the neutral hover once
          the incident resolves, so the row never carries both.
        </p>
        <ExampleRow
          preview={
            <div className="w-full overflow-hidden rounded-xl border bg-card shadow-card">
              <Table>
                <TableHeader className="bg-muted/30">
                  <TableRow>
                    <TableHead>Incident</TableHead>
                    <TableHead className="w-px whitespace-nowrap">
                      When
                    </TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {[
                    {
                      label: "demo-api-health is down",
                      state: "active",
                      kind: "check",
                      when: "ongoing · 1d 5h",
                    },
                    {
                      label: "demo-docs is degraded",
                      state: "active",
                      kind: "degraded",
                      when: "ongoing · 2h 3m",
                    },
                    {
                      label: "demo-dns-solidping is down",
                      state: "resolved",
                      kind: "check",
                      when: "✓ lasted 21m",
                    },
                  ].map((row) => (
                    <TableRow
                      key={row.label}
                      className={cn(
                        "transition-colors",
                        incidentRowClass(row.state, row.kind),
                      )}
                    >
                      <TableCell>
                        <span className="font-medium text-foreground">
                          {row.label}
                        </span>
                      </TableCell>
                      <TableCell className="w-px whitespace-nowrap text-xs font-mono text-muted-foreground">
                        {row.when}
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </div>
          }
          importLine={`// The helper returns the tint AND the row's hover state — pass it both\n// ways so an open row and a resolved one never both emit a hover class.\nimport { incidentRowClass } from "@/lib/incident-kind";\nimport { cn } from "@/lib/utils";\n\n<TableRow\n  className={cn("transition-colors", incidentRowClass(incident.state, incident.kind))}\n>`}
        />

        <h3 className="text-sm font-medium">Row-kind badge</h3>
        <p className="text-sm text-muted-foreground">
          For rows the system wrote on its own schedule rather than in response
          to something that happened — today, a passive check&apos;s{" "}
          <em>scheduler evaluation</em> row (spec 2026-09-02-04), which a
          heartbeat check writes every period alongside the beats its callers
          send. It sits <strong>after</strong> the status badge and never uses a
          status colour: the status is still the row&apos;s real status, and a
          second coloured chip next to it would read as a competing verdict.
          Outline variant plus{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            text-muted-foreground
          </code>{" "}
          keeps it clearly subordinate. Wrap it in a Tooltip — the badge is one
          word, so the explanation has to live somewhere.
        </p>
        <ExampleRow
          preview={
            <div className="flex flex-wrap items-center gap-1">
              <StatusBadge status="up" />
              <Badge variant="outline" className="text-muted-foreground">
                Evaluation
              </Badge>
            </div>
          }
          importLine={`import { Badge } from "@/components/ui/badge";\nimport { StatusBadge } from "@/components/shared/status-badge";\nimport { isEvaluationOutput } from "@/components/checks/evaluation-card";\n\n<div className="flex flex-wrap items-center gap-1">\n  <StatusBadge status={result.status} />\n  {isEvaluationOutput(result.output) && (\n    <Tooltip>\n      <TooltipTrigger asChild>\n        <Badge variant="outline" className="text-muted-foreground">\n          {t("checks:detail.results.evaluationBadge")}\n        </Badge>\n      </TooltipTrigger>\n      <TooltipContent>{t("checks:detail.results.evaluationTooltip")}</TooltipContent>\n    </Tooltip>\n  )}\n</div>`}
        />

        <h3 className="text-sm font-medium">
          SLO state chip &amp; error-budget meter
        </h3>
        <p className="text-sm text-muted-foreground">
          The four objective states (spec 2026-08-20-01) and the
          remaining-budget meter that accompanies them.{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            unknown
          </code>{" "}
          is the no-data state and is deliberately{" "}
          <strong>neutral grey, never green</strong>: an objective over a window
          with no probes has null attainment, and rendering that as a healthy
          100% would turn "we were not watching" into "everything was fine".
          Attainment itself follows the same rule — render{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            null
          </code>{" "}
          as a dash via{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            formatAttainment
          </code>
          . The meter is clamped to [0, 1] by{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            budgetRemainingFraction
          </code>
          , while the label keeps the sign so an overspent budget reads as{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            -12m 30s
          </code>
          .
        </p>
        <ExampleRow
          preview={
            <div className="w-full space-y-3">
              <div className="flex flex-wrap items-center gap-2">
                <Badge className={sloStateBadgeClass("healthy")}>Healthy</Badge>
                <Badge className={sloStateBadgeClass("at_risk")}>At risk</Badge>
                <Badge className={sloStateBadgeClass("breached")}>
                  Breached
                </Badge>
                <Badge className={sloStateBadgeClass("unknown")}>No data</Badge>
              </div>
              <div className="max-w-xs space-y-1">
                <div className="h-2.5 w-full overflow-hidden rounded-full bg-muted">
                  <div
                    className={`h-full rounded-full ${sloBudgetBarClass("at_risk")}`}
                    style={{ width: "38%" }}
                  />
                </div>
                <p className="text-xs text-muted-foreground">
                  {formatBudgetSeconds(990)} of {formatBudgetSeconds(2592)}{" "}
                  remaining
                </p>
              </div>
            </div>
          }
          importLine={`import {\n  budgetRemainingFraction,\n  formatAttainment,\n  formatBudgetSeconds,\n  sloBudgetBarClass,\n  sloStateBadgeClass,\n} from "@/lib/slo-format";\n\n<Badge className={sloStateBadgeClass(row.state)}>\n  {t(\`state.\${row.state}\`)}\n</Badge>`}
        />

        <h3 className="text-sm font-medium">Error-budget burn-down chart</h3>
        <p className="text-sm text-muted-foreground">
          The objective detail page's burn-down (spec 2026-08-20-01): remaining
          budget over the current window against the straight "ideal" line that
          spends it exactly. Two conventions are load-bearing. The actual series
          is <strong>never clamped at zero</strong> — an overspent budget dips
          below the dashed destructive reference line, and flattening it there
          would hide the magnitude of a breach. And every DATA dot renders a{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            &lt;title&gt;
          </code>
          , which recharts' hover activeDot does not, so an E2E can count{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            circle:has(title)
          </code>{" "}
          deterministically.
        </p>
        <ExampleRow
          preview={
            <div className="w-full max-w-lg">
              <BudgetBurndownChart burndown={designReferenceBurndown} />
            </div>
          }
          importLine={`import { BudgetBurndownChart } from "@/components/slos/budget-burndown-chart";\n\n<BudgetBurndownChart\n  burndown={burndown}\n  isLoading={burndownLoading}\n/>`}
        />

        <h3 className="text-sm font-medium">Agent version cell</h3>
        <p className="text-sm text-muted-foreground">
          Compares an agent's self-reported build version against this server's
          own (spec 2026-08-19-07). Unlike the IPv6 badge above, this is not a
          stored three-state value — it is a comparison computed at read time
          from two inputs, each already two-state: the agent's version (
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            null
          </code>{" "}
          = never reported) and the server's own (from{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            useVersion()
          </code>
          ). Matching and unknown render as plain text; only a genuine mismatch
          gets the amber "Drifted" badge —{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            null
          </code>{" "}
          must <strong>never</strong> render as drifted, or an agent that simply
          predates this feature would look broken.
        </p>
        <ExampleRow
          preview={
            <div className="flex flex-col items-start gap-2">
              <AgentVersionCell agentVersion="0.17.0" serverVersion="0.17.0" />
              <AgentVersionCell agentVersion="0.16.2" serverVersion="0.17.0" />
              <AgentVersionCell agentVersion="0.16.2" serverVersion="0.17.0" pinned />
              <AgentVersionCell agentVersion={null} serverVersion="0.17.0" />
              <AgentVersionCell
                agentVersion="0.50.0"
                serverVersion="0.60.0"
                outdated
                minVersion="0.54.0"
              />
            </div>
          }
          importLine={`import { AgentVersionCell } from "@/components/shared/agent-version";\n\n<AgentVersionCell\n  agentVersion={agent.version}\n  serverVersion={versionData?.version}\n  pinned={agent.versionPinned}\n/>`}
        />

        <h3 className="text-sm font-medium">Check group status header</h3>
        <p className="text-sm text-muted-foreground">
          The checks index (
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            checks.index.tsx
          </code>
          ) buckets checks by{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            checkGroupUid
          </code>{" "}
          into collapsible sections. The header always reuses the same{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            StatusBadge
          </code>{" "}
          as check rows — no new colors — next to a compact member summary
          derived from the group's{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            memberStatusCounts
          </code>
          : the "N/N up" form when every counted member is up (the
          collapse-eligible case), otherwise severity-ordered parts like "1 down
          · 3 up". A group defaults to collapsed only when its rollup status is{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">up</code>;
          any manual toggle overrides the default and persists per org in
          localStorage.
        </p>
        <ExampleRow
          preview={
            <>
              <div className="flex items-center gap-2 rounded-md border px-3 py-2 text-sm">
                <ChevronRight className="h-4 w-4 text-muted-foreground" />
                <span className="font-semibold">prod-eu-west</span>
                <StatusBadge status="up" />
                <span className="text-xs text-muted-foreground">4/4 up</span>
                <Badge variant="secondary" className="text-xs">
                  4
                </Badge>
              </div>
              <div className="flex items-center gap-2 rounded-md border px-3 py-2 text-sm">
                <ChevronDown className="h-4 w-4 text-muted-foreground" />
                <span className="font-semibold">prod-us-east</span>
                <StatusBadge status="degraded" />
                <span className="text-xs text-muted-foreground">
                  1 down · 3 up
                </span>
                <Badge variant="secondary" className="text-xs">
                  4
                </Badge>
              </div>
            </>
          }
          importLine={`import { StatusBadge } from "@/components/shared/status-badge";\n\n<StatusBadge status={group.status} />\n<span className="text-xs text-muted-foreground">{formatMemberSummary(group.memberStatusCounts, t)}</span>`}
        />

        <h3 className="text-sm font-medium">Incident group header</h3>
        <p className="text-sm text-muted-foreground">
          Incidents are per-check (spec 2026-08-24-14): six members of a group
          going down produce six incidents, which is what makes each one
          independently pageable and lets any of them act as a dependency-rollup
          parent. The consolidated &quot;N/M down&quot; view is rebuilt at READ
          time — the incidents list (
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            incidents.index.tsx
          </code>
          ) and the dashboard&apos;s Active-incidents card group what they hold
          with{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            groupIncidentsByCheckGroup
          </code>{" "}
          and render this header above the member rows.
        </p>
        <p className="text-sm text-muted-foreground">
          Deliberately NOT collapsible, unlike the checks-index group header
          above: there is no per-group open/closed state worth persisting across
          filters, sorts and pagination. The count is what is LOADED, so the
          denominator is dropped rather than overstated when a group&apos;s
          members straddle a page boundary — never assert a fleet-wide total the
          client cannot see.
        </p>
        <ExampleRow
          preview={
            <div className="w-full overflow-hidden rounded-md border">
              <div className="flex items-center gap-2 bg-muted/40 px-3 py-2 text-sm">
                <Layers className="h-4 w-4 shrink-0 text-muted-foreground" />
                <span className="font-semibold">RabbitMQ — 2/6 down</span>
              </div>
              <div className="border-t px-3 py-2 text-sm text-muted-foreground">
                rabbitmq-prod
              </div>
              <div className="border-t px-3 py-2 text-sm text-muted-foreground">
                rabbitmq-nonprod
              </div>
            </div>
          }
          importLine={`import { groupIncidentsByCheckGroup, groupHeaderCounts } from "@/lib/incident-grouping";\n\nconst rows = groupIncidentsByCheckGroup(incidents, checks, checkGroups);`}
        />

        <h3 className="text-sm font-medium">Live connection status dot</h3>
        <p className="text-sm text-muted-foreground">
          Passive indicator for the org live-updates WebSocket, mounted in the
          sidebar footer utility row alongside{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            LanguageSwitcher
          </code>{" "}
          and{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            ThemeToggle
          </code>
          . Reads{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            useLiveConnectionStatus()
          </code>{" "}
          from{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            LiveEventsContext
          </code>{" "}
          — green while streaming, red while dropped/retrying, grey while
          connecting or when realtime is disabled/forbidden server-side (never
          red for a by-design non-live state). Purely informational: no click
          action, no popover. The dot below reflects this page's actual live
          connection.
        </p>
        <ExampleRow
          preview={
            <span className="inline-flex items-center gap-1.5 text-sm">
              <LiveStatusDot /> Hover for the current state
            </span>
          }
          importLine={`import { LiveStatusDot } from "@/components/layout/live-status-dot";\n\n<LiveStatusDot />`}
        />

        <h3 className="text-sm font-medium">Server version indicator</h3>
        <p className="text-sm text-muted-foreground">
          Also mounted in the sidebar footer utility row (spec 2026-08-28-01).
          Discreet in the common case: just the current server version, small
          and muted. The loaded version is captured once, from the first{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            /api/mgmt/version
          </code>{" "}
          response after boot, and never overwritten —{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            useVersion()
          </code>{" "}
          polls the live server every 15 minutes and on window
          focus/visibilitychange. Since dash0 is embedded in the Go binary, a
          poll returning a different version than the loaded baseline means the
          server was redeployed after this page loaded — the row then adds the
          loaded version and a red reload icon (
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            location.reload()
          </code>
          ). The live instance below reflects this tab's actual state, so it
          normally shows the muted form — the icon only appears after a real
          redeploy.
        </p>
        <ExampleRow
          preview={<ServerVersionIndicator />}
          importLine={`import { ServerVersionIndicator } from "@/components/layout/server-version-indicator";\n\n<ServerVersionIndicator />`}
        />

        <h3 className="text-sm font-medium">Relative time (live)</h3>
        <p className="text-sm text-muted-foreground">
          Live-ticking "N ago" text for a timestamp — used by the check summary
          cards' "last checked" line and the private locations agents table's
          "Last seen" column. Ticks on its own 1s interval (cleared on unmount)
          via{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            LiveDurationAgo
          </code>
          , formats with the shared{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            formatDuration()
          </code>{" "}
          (caps at{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            Xd Yh Zm
          </code>
          ), and wraps the result in the translated{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            checks:detail.summary.ago
          </code>{" "}
          template so FR/DE/ES render correctly instead of a hard-coded "ago"
          suffix. Pair it with a{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            title
          </code>{" "}
          carrying the full local timestamp so the exact moment stays reachable
          on hover, and keep a separate "never" fallback for a null/undefined
          timestamp — the component itself has no empty state.
        </p>
        <ExampleRow
          preview={
            <span
              className="text-sm text-muted-foreground"
              title={new Date(RELATIVE_TIME_DEMO_SINCE).toLocaleString()}
            >
              <LiveDurationAgo since={RELATIVE_TIME_DEMO_SINCE} />
            </span>
          }
          importLine={`import { LiveDurationAgo } from "@/components/shared/relative-time";\n\n{agent.lastSeenAt ? (\n  <span title={new Date(agent.lastSeenAt).toLocaleString()}>\n    <LiveDurationAgo since={agent.lastSeenAt} />\n  </span>\n) : (\n  t("privateLocations.agents.never", "never")\n)}`}
        />

        <h3 className="text-sm font-medium">
          TimeAgo (hover/tap + click-to-copy)
        </h3>
        <p className="text-sm text-muted-foreground">
          The incidents list, incident detail (timeline, comments, header) and
          jobs pages' timestamp. Unlike{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            LiveDurationAgo
          </code>{" "}
          above, the absolute time isn't just a passive{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            title
          </code>{" "}
          — hovering (or tapping, on touch) opens a{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            Tooltip
          </code>{" "}
          with both local and UTC time, and clicking copies the UTC time as
          ISO&nbsp;8601 (
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            2026-08-14T09:31:07Z
          </code>
          ) to the clipboard — the format that pastes cleanly into a log query.
          The{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            inline
          </code>{" "}
          variant's always-visible clock is the browser's LOCAL time, suffixed
          with a short zone marker (
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            11:31:07 CEST
          </code>
          , falling back to a UTC-offset label like{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            UTC+2
          </code>{" "}
          when the runtime can't name the zone) — an on-call operator comparing
          an incident against their own wall clock shouldn't have to do offset
          arithmetic in their head. UTC stays one hover away, in the same
          Tooltip. All instances share a single 30s re-render timer (not one{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            setInterval
          </code>{" "}
          per row) so long-lived tabs don't drift.
        </p>
        <ExampleRow
          preview={
            <span className="text-sm">
              <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
                tooltip
              </code>{" "}
              (default, dense lists):{" "}
              <TimeAgo
                date={TIME_AGO_DEMO_DATE}
                data-testid="design-ref-time-ago-tooltip"
              />
            </span>
          }
          importLine={`import { TimeAgo } from "@/components/ui/time-ago";\n\n// Dense lists (incidents index, jobs): compact relative text, absolute\n// time behind hover/tap.\n{incident.startedAt ? <TimeAgo date={incident.startedAt} /> : "-"}`}
        />
        <ExampleRow
          preview={
            <span className="text-sm">
              <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
                inline
              </code>{" "}
              (incident detail — several timestamps compared at once):{" "}
              <TimeAgo
                date={TIME_AGO_DEMO_DATE}
                variant="inline"
                data-testid="design-ref-time-ago-inline"
              />
            </span>
          }
          importLine={`import { TimeAgo } from "@/components/ui/time-ago";\n\n// Incident detail (timeline, comments, header): absolute LOCAL time shown\n// inline instead of hidden behind hover (UTC is one hover away).\n<TimeAgo date={u.publishedAt} variant="inline" />`}
        />

        <h3 className="text-sm font-medium">
          Relative time + channel icon (breakdown tooltip)
        </h3>
        <p className="text-sm text-muted-foreground">
          The Members table's{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            Last seen
          </code>{" "}
          column (spec 2026-09-09-05). Two independent, nullable timestamps —
          dashboard presence and credential (PAT/OAuth) activity — collapse into
          one headline value via{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            lastSeenFor()
          </code>{" "}
          (
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            @/lib/last-seen
          </code>
          , ties go to the session), rendered with{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            TimeAgoOrDash
          </code>{" "}
          so a member who never signed in reads as "Never" rather than a bare
          dash. A small icon next to it (
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            Monitor
          </code>{" "}
          for a dashboard session,{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            KeyRound
          </code>{" "}
          for a token) names which channel won, and its Tooltip lists{" "}
          <em>both</em> channels' own relative times — the point of keeping the
          two API fields apart is exactly that a departed employee whose
          automation is still running should look like "no dashboard since
          March, token used last night," not "active." No icon renders when both
          timestamps are null.
        </p>
        <ExampleRow
          preview={
            <div className="flex items-center gap-1.5 text-sm">
              <TimeAgoOrDash
                date={LAST_SEEN_TOKEN_DEMO_DATE}
                emptyLabel="Never"
                data-testid="design-ref-last-seen"
              />
              <Tooltip>
                <TooltipTrigger asChild>
                  <span
                    role="img"
                    aria-label="Dashboard · 3 weeks ago, API token · 2 hours ago"
                    className="inline-flex shrink-0 text-muted-foreground"
                    data-testid="design-ref-last-seen-via"
                    data-via="token"
                  >
                    <KeyRound className="h-3.5 w-3.5" aria-hidden="true" />
                  </span>
                </TooltipTrigger>
                <TooltipContent>
                  <div>
                    Dashboard · <TimeAgo date={LAST_SEEN_SESSION_DEMO_DATE} />
                  </div>
                  <div>
                    API token · <TimeAgo date={LAST_SEEN_TOKEN_DEMO_DATE} />
                  </div>
                </TooltipContent>
              </Tooltip>
            </div>
          }
          importLine={`import { TimeAgoOrDash } from "@/components/ui/time-ago";\nimport { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";\nimport { Monitor, KeyRound } from "lucide-react";\nimport { lastSeenFor } from "@/lib/last-seen";\nimport { formatRelativeTime } from "@/lib/time-ago";\n\nconst { lastSeenAt, lastSeenVia } = lastSeenFor(member);\n\n<div className="flex items-center gap-1.5">\n  <TimeAgoOrDash date={lastSeenAt} emptyLabel={t("members.lastSeen.never")} />\n  {lastSeenVia && (\n    <Tooltip>\n      <TooltipTrigger asChild>\n        <span className="inline-flex text-muted-foreground" data-via={lastSeenVia}>\n          {lastSeenVia === "session" ? (\n            <Monitor className="h-3.5 w-3.5" />\n          ) : (\n            <KeyRound className="h-3.5 w-3.5" />\n          )}\n        </span>\n      </TooltipTrigger>\n      <TooltipContent>\n        <div>{t("members.lastSeen.breakdownLine", { channel: t("members.lastSeen.viaSession"), time: sessionRelative })}</div>\n        <div>{t("members.lastSeen.breakdownLine", { channel: t("members.lastSeen.viaToken"), time: tokenRelative })}</div>\n      </TooltipContent>\n    </Tooltip>\n  )}\n</div>`}
        />

        <h3 className="text-sm font-medium">Session card</h3>
        <p className="text-sm text-muted-foreground">
          The account Sessions page (
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            /orgs/$org/account/sessions
          </code>
          ) lists login/refresh-token sessions distinctly from API tokens. Each
          row: a device icon from{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            parseUserAgent().device
          </code>{" "}
          (
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            Smartphone
          </code>{" "}
          /{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            Tablet
          </code>{" "}
          /{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            Monitor
          </code>
          ), a{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            border-primary
          </code>{" "}
          accent + &quot;Current session&quot; badge on the caller&apos;s own
          row, a login-method badge, the raw user agent as muted mono text, and
          a destructive ghost icon revoke button. Static mock below — the real
          page is data-driven via{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            useSessions(org)
          </code>
          .
        </p>
        <ExampleRow
          preview={
            <div className="w-full space-y-2">
              <Card className="border-primary">
                <CardContent className="flex items-start justify-between gap-3 p-4">
                  <div className="flex gap-3">
                    <Monitor className="mt-0.5 h-5 w-5 shrink-0 text-muted-foreground" />
                    <div className="space-y-1">
                      <div className="flex flex-wrap items-center gap-2">
                        <span className="font-medium">Chrome 128 on macOS</span>
                        <Badge className="border-primary">
                          Current session
                        </Badge>
                        <Badge variant="secondary">password</Badge>
                      </div>
                      <div className="text-xs text-muted-foreground font-mono">
                        Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)...
                      </div>
                      <div className="text-xs text-muted-foreground">
                        Connected 3d ago · Last active just now · IP 203.0.113.5
                      </div>
                    </div>
                  </div>
                  <Button
                    variant="ghost"
                    size="icon"
                    className="h-8 w-8 shrink-0 text-destructive hover:text-destructive"
                    aria-label="Revoke"
                  >
                    <Trash2 className="h-4 w-4" />
                  </Button>
                </CardContent>
              </Card>
              <div className="flex justify-end">
                <Button variant="destructive" size="sm">
                  <LogOut className="mr-2 h-4 w-4" />
                  Sign out other sessions
                </Button>
              </div>
            </div>
          }
          importLine={`import { Card, CardContent } from "@/components/ui/card";\nimport { Badge } from "@/components/ui/badge";\nimport { parseUserAgent } from "@/lib/user-agent";\n\n<Card className={session.isCurrent ? "border-primary" : undefined}>\n  <CardContent className="flex items-start justify-between gap-3 p-4">\n    {/* device icon + browser/OS + badges + revoke button */}\n  </CardContent>\n</Card>`}
        />

        <h3 className="text-sm font-medium">Organization row</h3>
        <p className="text-sm text-muted-foreground">
          The account Organizations page (
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            /orgs/$org/account/organizations
          </code>
          ) reuses the same current-marker card as the session list above: a{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            border-primary
          </code>{" "}
          accent + &quot;Current&quot; badge on the active org&apos;s row. The
          logo box falls back to the{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            Building
          </code>{" "}
          icon exactly like the sidebar org switcher, and every other row gets
          an outline Switch button instead of a revoke action.
        </p>
        <ExampleRow
          preview={
            <div className="w-full space-y-2">
              <Card className="border-primary">
                <CardContent className="flex flex-col gap-3 p-4 sm:flex-row sm:items-center sm:justify-between">
                  <div className="flex min-w-0 items-center gap-3">
                    <div className="flex h-9 w-9 shrink-0 items-center justify-center overflow-hidden rounded bg-muted">
                      <Building className="h-5 w-5 text-muted-foreground" />
                    </div>
                    <div className="min-w-0">
                      <div className="flex flex-wrap items-center gap-2">
                        <span className="truncate font-medium">Acme Corp</span>
                        <Badge className="border-primary">Current</Badge>
                      </div>
                      <div className="text-xs text-muted-foreground">
                        acme · Role: owner
                      </div>
                    </div>
                  </div>
                </CardContent>
              </Card>
              <Card>
                <CardContent className="flex flex-col gap-3 p-4 sm:flex-row sm:items-center sm:justify-between">
                  <div className="flex min-w-0 items-center gap-3">
                    <div className="flex h-9 w-9 shrink-0 items-center justify-center overflow-hidden rounded bg-muted">
                      <Building className="h-5 w-5 text-muted-foreground" />
                    </div>
                    <div className="min-w-0">
                      <span className="truncate font-medium">Other Org</span>
                      <div className="text-xs text-muted-foreground">
                        other-org · Role: admin
                      </div>
                    </div>
                  </div>
                  <Button variant="outline" size="sm" className="shrink-0">
                    Switch
                  </Button>
                </CardContent>
              </Card>
            </div>
          }
          importLine={`import { Card, CardContent } from "@/components/ui/card";\nimport { Badge } from "@/components/ui/badge";\nimport { Building } from "lucide-react";\n\n<Card className={isCurrent ? "border-primary" : undefined}>\n  <CardContent className="flex flex-col gap-3 p-4 sm:flex-row sm:items-center sm:justify-between">\n    {/* logo/Building fallback + name + slug + role, "Current" badge or a Switch button */}\n  </CardContent>\n</Card>`}
        />

        <h3 className="text-sm font-medium">
          Secondary-path divider + sub-card
        </h3>
        <p className="text-sm text-muted-foreground">
          When a page has one primary action and a clearly subordinate
          alternative path (e.g. the empty-state onboarding hero&apos;s
          &quot;let AI set everything up&quot; MCP link under the quick-create
          form), separate them with a hairline &quot;or&quot; divider followed
          by a bordered sub-card: icon + title/description on the left, an
          outline{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            Button asChild
          </code>{" "}
          CTA on the right. Stacks vertically below{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">sm</code>.
          The divider is decorative — mark it{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            aria-hidden
          </code>
          .
        </p>
        <ExampleRow
          preview={
            <div className="w-full max-w-md space-y-4">
              <div className="flex items-center gap-3" aria-hidden="true">
                <div className="h-px flex-1 bg-border" />
                <span className="text-xs uppercase text-muted-foreground">
                  or
                </span>
                <div className="h-px flex-1 bg-border" />
              </div>
              <div className="flex flex-col gap-3 rounded-md border bg-card p-4 text-left sm:flex-row sm:items-center">
                <div className="flex flex-1 items-start gap-3">
                  <Bot className="mt-0.5 h-5 w-5 shrink-0 text-primary" />
                  <div>
                    <p className="text-sm font-medium">
                      Let AI set everything up
                    </p>
                    <p className="mt-0.5 text-xs text-muted-foreground">
                      Connect an AI assistant and ask it to do the work for you.
                    </p>
                  </div>
                </div>
                <Button variant="outline" size="sm" className="shrink-0">
                  Set up MCP
                  <ArrowRight className="ml-1 h-4 w-4" />
                </Button>
              </div>
            </div>
          }
          importLine={`import { Button } from "@/components/ui/button";\nimport { Link } from "@tanstack/react-router";\n\n<div className="flex items-center gap-3" aria-hidden="true">\n  <div className="h-px flex-1 bg-border" />\n  <span className="text-xs uppercase text-muted-foreground">{t("welcome.or")}</span>\n  <div className="h-px flex-1 bg-border" />\n</div>\n<div className="flex flex-col gap-3 rounded-md border bg-card p-4 text-left sm:flex-row sm:items-center">\n  {/* icon + title/description */}\n  <Button asChild variant="outline" size="sm" className="shrink-0">\n    <Link to="/orgs/$org/account/mcp" params={{ org }}>…</Link>\n  </Button>\n</div>`}
        />
      </div>
    </Section>
  );
}

function ColorFieldExample() {
  const [value, setValue] = useState<string | undefined>("#0077b6");
  return (
    <div className="w-full max-w-sm">
      <ColorField
        name="design-reference"
        label="Brand color"
        value={value}
        onChange={setValue}
        inherited="#da1d69"
        resetLabel="Reset to the inherited color"
        invalidLabel="Use a color like #0077b6"
      />
    </div>
  );
}

function FormsSection() {
  return (
    <Section
      id="forms"
      title="Forms"
      description="Inputs, controls, and the canonical assembled form. Each field group uses space-y-2 internally; spacing between fields is space-y-4."
    >
      <div className="space-y-4">
        <ExampleRow
          preview={
            <div className="w-full max-w-sm space-y-2">
              <Label htmlFor="dr-input">Input</Label>
              <Input id="dr-input" placeholder="A standard text input" />
            </div>
          }
          importLine={`import { Input } from "@/components/ui/input";\nimport { Label } from "@/components/ui/label";`}
        />

        <ExampleRow
          preview={
            <div className="w-full max-w-sm space-y-2">
              <Label htmlFor="dr-textarea">Textarea</Label>
              <Textarea
                id="dr-textarea"
                placeholder="Multi-line input"
                rows={3}
              />
            </div>
          }
          importLine={`import { Textarea } from "@/components/ui/textarea";`}
        />

        <ExampleRow
          preview={<ColorFieldExample />}
          importLine={`import { ColorField } from "@/components/ui/color-field";\n\n<ColorField\n  name="brand"\n  label="Brand"\n  value={color}            // "#rrggbb" or undefined (inherit)\n  onChange={setColor}      // valid hex, or undefined when cleared\n  inherited="#da1d69"      // placeholder + picker while unset\n  resetLabel={t("reset")}\n  invalidLabel={t("invalid")}\n/>\n\n{/* A native picker and a hex input kept in sync; invalid hex is flagged and never emitted. */}`}
        />

        <ExampleRow
          preview={<SecretKeyValueRowsExample />}
          importLine={`import { SecretKeyValueRows } from "@/components/ui/secret-key-value-rows";\n\nconst [rows, setRows] = useState<KeyValueRow[]>([]);\nconst [dirty, setDirty] = useState(false);\n\n<SecretKeyValueRows\n  label="Secrets"\n  description="Stored encrypted, never shown again."\n  rows={rows}\n  dirty={dirty}\n  onChange={(next, nextDirty) => { setRows(next); setDirty(nextDirty); }}\n  stored={configPrivateKeys?.includes("secrets")}\n  storedLabel={t("http.encryptedEnterNewValues")}\n  addLabel="Add secret"\n  testIdPrefix="js-secret"\n/>\n\n{/* Untouched (dirty === false) ⇒ omit the key from the submitted\n    config ⇒ the server preserves the stored values. */}`}
        />

        <ExampleRow
          preview={<WebhookHeadersEditorExample />}
          importLine={`import { WebhookHeadersEditor } from "@/components/integrations/webhook-headers-editor";\nimport { headerRowsFromSettings, splitHeaderRows } from "@/lib/webhook-headers";\n\nconst [rows, setRows] = useState(headerRowsFromSettings(settings, integration.secretHeaderNames));\n\n<WebhookHeadersEditor rows={rows} onChange={setRows} />\n\n{/* A row with "Secret" goes to settings.secretHeaders, the others to settings.headers.\n    A stored secret shows its name and a pill, never its value; splitHeaderRows\n    leaves the secrets out while they are untouched. */}`}
        />

        <ExampleRow
          preview={<AuditStreamPanelExample />}
          importLine={`import { AuditStreamPanel } from "@/components/integrations/audit-stream-panel";\n\n<AuditStreamPanel\n  type={integration.type}          // renders nothing for a type that cannot stream\n  value={auditStream}              // { enabled, categories }\n  onChange={setAuditStream}\n  savedEnabled={integration.auditStream?.enabled}  // turning off then asks in the page\n/>`}
        />

        <ExampleRow
          preview={<KeyValueRowsExample />}
          importLine={`import { KeyValueRows } from "@/components/ui/key-value-rows";\n\nconst [rows, setRows] = useState<KeyValueRow[]>([]);\n\n<KeyValueRows\n  rows={rows}\n  onChange={setRows}\n  addLabel="Add header"\n  keyPlaceholder="Header-Name"\n  valuePlaceholder="value"\n  removeLabel={(key) => \`Remove \${key}\`}\n  testIdPrefix="request-header"\n/>\n\n{/* secretValues renders the value inputs as password fields */}`}
        />

        <ExampleRow
          preview={<OptionalPropertiesExample />}
          importLine={`import { ContextProperties } from "@/components/knowledge/context-properties";\n\nconst [fields, setFields] = useState<ContextPropertyValues>(entry?.fields ?? {});\n\n<ContextProperties value={fields} onChange={setFields} disabled={!canEdit} />\n\n{/* Optional short fields: only the set ones take room, the menu adds\n    the others. Save filledFields(fields). */}`}
        />

        <ExampleRow
          preview={
            <div className="w-full max-w-sm space-y-2">
              <Label htmlFor="dr-code-textarea">Code textarea</Label>
              <CodeTextarea
                id="dr-code-textarea"
                rows={4}
                placeholder={":root {\n  --brand: #ff5500;\n}"}
              />
              <p className="text-xs text-muted-foreground">
                Monospace, with spell-check / autocorrect / autocapitalize off.
                Use for CSS, JSON and other code input.
              </p>
            </div>
          }
          importLine={`import { CodeTextarea } from "@/components/ui/code-textarea";`}
        />

        <ExampleRow
          preview={
            <div className="w-full max-w-sm space-y-2">
              <Label htmlFor="dr-password">Password input</Label>
              <PasswordInput id="dr-password" placeholder="••••••••" />
            </div>
          }
          importLine={`import { PasswordInput } from "@/components/ui/password-input";`}
        />

        <ExampleRow
          preview={
            <div className="w-full max-w-sm space-y-2">
              <Label htmlFor="dr-select">Select</Label>
              <Select>
                <SelectTrigger id="dr-select">
                  <SelectValue placeholder="Pick one" />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="alpha">Alpha</SelectItem>
                  <SelectItem value="beta">Beta</SelectItem>
                  <SelectItem value="gamma">Gamma</SelectItem>
                </SelectContent>
              </Select>
            </div>
          }
          importLine={`import {\n  Select,\n  SelectContent,\n  SelectItem,\n  SelectTrigger,\n  SelectValue,\n} from "@/components/ui/select";`}
        />

        {/* Grouped options: for a long list that a flat Select would make
            unscannable — the events page's type filter (every event type, in
            families) is the shipped case. */}
        <ExampleRow
          preview={
            <div className="w-full max-w-sm space-y-2">
              <Label htmlFor="dr-select-grouped">Select with groups</Label>
              <Select defaultValue="beta">
                <SelectTrigger id="dr-select-grouped">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="all">All of them</SelectItem>
                  <SelectGroup>
                    <SelectLabel>First group</SelectLabel>
                    <SelectItem value="alpha">Alpha</SelectItem>
                    <SelectItem value="beta">Beta</SelectItem>
                  </SelectGroup>
                  <SelectGroup>
                    <SelectLabel>Second group</SelectLabel>
                    <SelectItem value="gamma">Gamma</SelectItem>
                  </SelectGroup>
                </SelectContent>
              </Select>
            </div>
          }
          importLine={`import {\n  Select,\n  SelectContent,\n  SelectGroup,\n  SelectItem,\n  SelectLabel,\n  SelectTrigger,\n  SelectValue,\n} from "@/components/ui/select";`}
        />

        <ExampleRow
          preview={
            <div className="flex items-center gap-2">
              <Checkbox id="dr-checkbox" />
              <Label htmlFor="dr-checkbox">Checkbox label</Label>
            </div>
          }
          importLine={`import { Checkbox } from "@/components/ui/checkbox";`}
        />

        <ExampleRow
          preview={
            <label className="flex items-center gap-2">
              <Checkbox id="dr-checkbox-hint" />
              <span className="text-sm">Use implicit TLS</span>
            </label>
          }
          importLine={`<label className="flex items-center gap-2">\n  <Checkbox checked={tls} onCheckedChange={(v) => setTls(v === true)} />\n  <span className="text-sm">Use implicit TLS</span>\n</label>\n<p className="text-xs text-muted-foreground">Port 993 uses implicit TLS.</p>`}
        />
        <p className="text-sm text-muted-foreground">
          A hint line under a checkbox is a plain{" "}
          <code className="rounded bg-muted px-1 py-0.5 text-xs">
            {'<p className="text-xs text-muted-foreground">'}
          </code>{" "}
          immediately below the label row — no dedicated hint/description
          component exists. Used e.g. by the IMAP/POP3 check form's
          port&harr;TLS auto-toggle affordance to explain why the toggle just
          flipped.
        </p>

        <ExampleRow
          preview={
            <div className="flex items-center gap-2">
              <Switch id="dr-switch" />
              <Label htmlFor="dr-switch">Switch label</Label>
            </div>
          }
          importLine={`import { Switch } from "@/components/ui/switch";`}
        />

        <h3 className="text-sm font-medium">
          Security toggle with a follow-up nudge
        </h3>
        <p className="text-sm text-muted-foreground">
          When flipping a switch hardens something but leaves a residue the user
          still has to clean up, the switch alone is not enough — say what is
          left to do, and only while it is true. Render the Switch with a hint
          line, then a plain <code>Alert</code> that appears{" "}
          <strong>only when the switch is on</strong>. Used by the heartbeat
          check&apos;s <code>require_hmac</code> toggle: turning it on stops
          plaintext beats, but the token may already have been sniffed and is
          also the signing key, so the alert asks for a rotation.
        </p>

        <ExampleRow
          preview={
            <div className="space-y-3">
              <div className="flex items-start gap-2">
                <Switch id="dr-security-switch" defaultChecked />
                <div className="space-y-1">
                  <Label htmlFor="dr-security-switch">
                    Require signed beats (HMAC)
                  </Label>
                  <p className="text-xs text-muted-foreground">
                    Reject the plaintext form on TCP and UDP.
                  </p>
                </div>
              </div>
              <Alert>
                <AlertTriangle className="h-4 w-4" />
                <AlertDescription>
                  This check has accepted plaintext beats, so its token may
                  already have been seen on the wire. Regenerate it now.
                </AlertDescription>
              </Alert>
            </div>
          }
          importLine={`import { Switch } from "@/components/ui/switch";\nimport { Label } from "@/components/ui/label";\nimport { Alert, AlertDescription } from "@/components/ui/alert";\nimport { AlertTriangle } from "lucide-react";`}
        />

        <h3 className="text-sm font-medium">Name + slug pair</h3>
        <p className="text-sm text-muted-foreground">
          When a resource has both a human-readable name and a URL slug, render{" "}
          <strong>Name first</strong> and auto-fill the slug from it via{" "}
          <code className="rounded bg-muted px-1 py-0.5 text-xs">
            slugify()
          </code>{" "}
          from{" "}
          <code className="rounded bg-muted px-1 py-0.5 text-xs">
            @/lib/utils
          </code>
          . Stop auto-filling once the user has manually edited the slug, so
          their override is never clobbered. Don't surface a separate "edit
          slug" toggle — letting them type into the slug field is enough.
        </p>
        <NameSlugExample />

        <h3 className="text-sm font-medium">Image / logo field</h3>
        <p className="text-sm text-muted-foreground">
          A field that accepts <em>either</em> a pasted URL or an uploaded file
          renders as one row: a fixed-size preview tile with a{" "}
          <code className="rounded bg-muted px-1 py-0.5 text-xs">lucide</code>{" "}
          placeholder icon, then <em>one</em> of two mutually-exclusive
          affordances for the source, then an outline <strong>Upload</strong>/
          <strong>Replace</strong> button driving a hidden{" "}
          <code className="rounded bg-muted px-1 py-0.5 text-xs">
            &lt;input type="file"&gt;
          </code>
          , and — only when something is set — a destructive{" "}
          <code className="rounded bg-muted px-1 py-0.5 text-xs">Trash2</code>{" "}
          icon button to clear it. The row wraps on narrow screens; the input
          takes the remaining width with{" "}
          <code className="rounded bg-muted px-1 py-0.5 text-xs">
            min-w-0 flex-1
          </code>{" "}
          so it never overflows.
        </p>
        <p className="text-sm text-muted-foreground">
          <strong>
            Never feed a stored value into the URL input sight-unseen.
          </strong>{" "}
          If the current value can also come from an upload (a relative,
          server-generated path rather than a URL the user typed), track the
          source in state instead of overloading one{" "}
          <code className="rounded bg-muted px-1 py-0.5 text-xs">
            type="url"
          </code>{" "}
          field: an uploaded value renders as a{" "}
          <code className="rounded bg-muted px-1 py-0.5 text-xs">
            Badge variant="secondary"
          </code>{" "}
          ("Uploaded file") plus a text{" "}
          <code className="rounded bg-muted px-1 py-0.5 text-xs">
            variant="link"
          </code>{" "}
          button ("Use an external URL instead") that swaps in the input; a
          typed or empty URL renders the input itself. A relative path landing
          in a{" "}
          <code className="rounded bg-muted px-1 py-0.5 text-xs">
            type="url"
          </code>{" "}
          input fails native constraint validation and silently blocks the whole
          form's submit — this pattern exists to rule that out structurally.
          Last-action-wins: a successful upload always switches back to the
          badge view. Shipped in{" "}
          <code className="rounded bg-muted px-1 py-0.5 text-xs">
            components/shared/org-profile-card.tsx
          </code>
          .
        </p>
        <ImageFieldExample />

        <h3 className="text-sm font-medium">Assembled form</h3>
        <div className="rounded-md border bg-card p-4">
          <form
            className="max-w-md space-y-4"
            onSubmit={(e) => e.preventDefault()}
          >
            <div className="space-y-2">
              <Label htmlFor="dr-name">Name</Label>
              <Input id="dr-name" placeholder="Acme Inc." />
              <p className="text-xs text-muted-foreground">
                Used as the display name across the dashboard.
              </p>
            </div>
            <div className="space-y-2">
              <Label htmlFor="dr-email">Email</Label>
              <Input
                id="dr-email"
                type="email"
                placeholder="contact@acme.test"
                aria-invalid="true"
                aria-describedby="dr-email-error"
              />
              <p id="dr-email-error" className="text-xs text-destructive">
                This is what an inline error message looks like.
              </p>
            </div>
            <div className="space-y-2">
              <Label htmlFor="dr-notes">Notes</Label>
              <Textarea id="dr-notes" rows={3} />
            </div>
            <div className="flex justify-end gap-2">
              <Button type="button" variant="outline">
                Cancel
              </Button>
              <Button type="submit">Save</Button>
            </div>
          </form>
        </div>
      </div>
    </Section>
  );
}

function ImageFieldExample() {
  const [url, setUrl] = useState("");
  // Mirrors org-profile-card.tsx: an uploaded value never lands in the
  // type="url" input — it renders as a badge + "use a URL instead" toggle.
  const [uploaded, setUploaded] = useState(false);
  const previewUrl = uploaded ? "/pub/assets/example-uid" : url;

  return (
    <ExampleRow
      preview={
        <div className="flex w-full flex-wrap items-center gap-3">
          <div className="flex h-14 w-14 shrink-0 items-center justify-center overflow-hidden rounded-md border bg-muted">
            {previewUrl ? (
              <div className="flex h-full w-full items-center justify-center bg-primary/10 text-[10px] font-medium text-primary">
                IMG
              </div>
            ) : (
              <Building2 className="h-6 w-6 text-muted-foreground" />
            )}
          </div>
          {uploaded ? (
            <div className="flex min-w-0 flex-1 flex-wrap items-center gap-x-3 gap-y-1">
              <Badge variant="secondary">Uploaded file</Badge>
              <Button
                type="button"
                variant="link"
                className="h-auto p-0 text-xs"
                onClick={() => setUploaded(false)}
              >
                Use an external URL instead
              </Button>
            </div>
          ) : (
            <Input
              type="url"
              placeholder="https://example.com/logo.png"
              value={url}
              onChange={(e) => setUrl(e.target.value)}
              className="min-w-0 flex-1"
            />
          )}
          <Button
            type="button"
            variant="outline"
            onClick={() => setUploaded(true)}
          >
            <Upload className="mr-2 h-4 w-4" />
            {previewUrl ? "Replace" : "Upload"}
          </Button>
          {previewUrl && (
            <Button
              type="button"
              variant="ghost"
              size="icon"
              className="text-destructive"
              aria-label="Remove image"
              onClick={() => {
                setUrl("");
                setUploaded(false);
              }}
            >
              <Trash2 className="h-4 w-4" />
            </Button>
          )}
        </div>
      }
      importLine={`const fileInput = useRef<HTMLInputElement>(null);\n// isUploadedLogoPath(value) === !value.startsWith("http") && value !== ""\n\n<div className="flex h-14 w-14 shrink-0 items-center justify-center overflow-hidden rounded-md border bg-muted">\n  {currentUrl ? <img src={currentUrl} alt="" className="h-full w-full object-contain" /> : <Building2 className="h-6 w-6 text-muted-foreground" />}\n</div>\n{showUrlField ? (\n  <Input type="url" value={urlDraft} onChange={...} className="min-w-0 flex-1" />\n) : (\n  <div className="flex min-w-0 flex-1 flex-wrap items-center gap-x-3 gap-y-1">\n    <Badge variant="secondary">Uploaded file</Badge>\n    <Button type="button" variant="link" className="h-auto p-0 text-xs" onClick={() => setShowUrlField(true)}>Use an external URL instead</Button>\n  </div>\n)}\n<input ref={fileInput} type="file" accept="image/png,image/jpeg,image/webp,image/gif,image/svg+xml" className="hidden" onChange={...} />\n<Button type="button" variant="outline" onClick={() => fileInput.current?.click()}>\n  <Upload className="mr-2 h-4 w-4" />\n  {currentUrl ? "Replace" : "Upload"}\n</Button>\n<Button type="button" variant="ghost" size="icon" className="text-destructive" aria-label="Remove image">\n  <Trash2 className="h-4 w-4" />\n</Button>`}
    />
  );
}

// OptionalPropertiesExample showcases the compact row for a fixed set of
// optional fields: set ones inline, the others behind "Add property".
function OptionalPropertiesExample() {
  const [fields, setFields] = useState<ContextPropertyValues>({
    owner: "team-core",
    criticality: "high",
  });
  return (
    <div className="w-full space-y-2">
      <Label>Optional properties</Label>
      <ContextProperties value={fields} onChange={setFields} />
      <p className="text-xs text-muted-foreground">
        For a few optional short fields. Never a grid of empty inputs.
      </p>
    </div>
  );
}

// KeyValueRowsExample showcases the shared key/value row editor used for HTTP
// request headers, secret headers and other Record<string, string> config keys.
function KeyValueRowsExample() {
  const [rows, setRows] = useState<KeyValueRow[]>([
    { key: "Content-Type", value: "application/json" },
  ]);
  return (
    <div className="w-full max-w-sm space-y-2">
      <Label>Key / value rows</Label>
      <KeyValueRows
        rows={rows}
        onChange={setRows}
        addLabel="Add header"
        keyPlaceholder="Header-Name"
        valuePlaceholder="value"
        removeLabel={(key) => `Remove ${key || "header"}`}
        testIdPrefix="dr-key-value"
      />
      <p className="text-xs text-muted-foreground">
        Stacks key over value below <code>sm</code> so it never scrolls
        horizontally on a phone. Pass <code>secretValues</code> for masked
        values.
      </p>
    </div>
  );
}

// WebhookHeadersEditorExample: a plain header, a stored secret (name and pill
// only) and the "Secret" box a credential-looking name pre-checks.
function WebhookHeadersEditorExample() {
  const [rows, setRows] = useState<WebhookHeaderRow[]>([
    { name: "X-Tenant", value: "acme", secret: false, stored: false },
    { name: "Authorization", value: "", secret: true, stored: true },
  ]);
  return (
    <div className="w-full max-w-xl">
      <WebhookHeadersEditor rows={rows} onChange={setRows} />
    </div>
  );
}

// AuditStreamPanelExample: the "Audit events" section of an integration form.
function AuditStreamPanelExample() {
  const [value, setValue] = useState<AuditStreamFormValue>({ enabled: false, categories: [] });
  return (
    <div className="w-full max-w-xl">
      <AuditStreamPanel type="webhook" value={value} onChange={setValue} />
    </div>
  );
}

// SecretKeyValueRowsExample showcases the WRITE-ONLY variant: a stored-value
// placeholder plus the dirty rule that keeps an untouched section out of the
// submitted config. Use it for any encrypted map key (a JS check's `secrets`);
// plain KeyValueRows stays right for a public map.
function SecretKeyValueRowsExample() {
  const [rows, setRows] = useState<KeyValueRow[]>([]);
  const [dirty, setDirty] = useState(false);
  return (
    <div className="w-full max-w-sm space-y-2">
      <SecretKeyValueRows
        label="Secrets (encrypted)"
        description="Stored encrypted, never returned on a read."
        rows={rows}
        dirty={dirty}
        onChange={(next, nextDirty) => {
          setRows(next);
          setDirty(nextDirty);
        }}
        stored
        storedLabel="(encrypted — enter new values to replace)"
        addLabel="Add secret"
        keyPlaceholder="PASSWORD"
        valuePlaceholder="value"
        removeLabel={(key) => `Remove ${key || "secret"}`}
        testIdPrefix="dr-secret-key-value"
      />
      <p className="text-xs text-muted-foreground">
        Clicking <em>Add</em> does not dirty the section; typing or removing a
        row does. That is what stops a stray click plus a save from wiping a
        stored credential.
      </p>
    </div>
  );
}

function NameSlugExample() {
  const [name, setName] = useState("");
  const [slug, setSlug] = useState("");
  const [slugManuallyEdited, setSlugManuallyEdited] = useState(false);
  return (
    <ExampleRow
      preview={
        <div className="grid w-full max-w-lg grid-cols-2 gap-4">
          <div className="space-y-2">
            <Label htmlFor="dr-name-slug-name">Name</Label>
            <Input
              id="dr-name-slug-name"
              value={name}
              onChange={(e) => {
                setName(e.target.value);
                if (!slugManuallyEdited) setSlug(slugify(e.target.value));
              }}
              placeholder="Production paging"
            />
          </div>
          <div className="space-y-2">
            <Label htmlFor="dr-name-slug-slug">Slug</Label>
            <Input
              id="dr-name-slug-slug"
              value={slug}
              onChange={(e) => {
                setSlug(e.target.value);
                setSlugManuallyEdited(true);
              }}
              placeholder="prod-paging"
            />
          </div>
        </div>
      }
      importLine={`import { slugify } from "@/lib/utils";\n\nconst [name, setName] = useState("");\nconst [slug, setSlug] = useState("");\nconst [slugManuallyEdited, setSlugManuallyEdited] = useState(false);\n\n<Input\n  value={name}\n  onChange={(e) => {\n    setName(e.target.value);\n    if (!slugManuallyEdited) setSlug(slugify(e.target.value));\n  }}\n/>\n<Input\n  value={slug}\n  onChange={(e) => {\n    setSlug(e.target.value);\n    setSlugManuallyEdited(true);\n  }}\n/>`}
    />
  );
}

type MockRow = {
  id: string;
  name: string;
  status: "up" | "down" | "warning" | "degraded";
  latency: string;
};

// A stale check for the "No data & region freshness" example: one region
// went silent eight hours ago, the check produced nothing anywhere since.
const DESIGN_REF_AUTO_CHECK: CheckModel = {
  uid: "design-ref-auto",
  name: "api.example.com",
  status: "up",
  placement: "auto",
  regionCount: 2,
  regions: ["paris", "gravelines"],
  regionFreshness: [
    { region: "paris", lastResultAt: new Date(Date.now() - 40_000).toISOString(), stale: false },
    { region: "gravelines", lastResultAt: new Date(Date.now() - 65_000).toISOString(), stale: false },
  ],
};

// A 3-region check with one region failing: below the default quorum (2 of
// 3), so a regional issue and no incident (spec 2026-09-25-10).
const DESIGN_REF_REGIONAL_CHECK: CheckModel = {
  uid: "design-ref-regional",
  name: "api.example.com",
  status: "warning",
  placement: "auto",
  regionCount: 3,
  regions: ["paris", "gravelines", "lauterbourg"],
  failQuorum: "default",
  effectiveFailQuorum: 2,
  regionalIssue: { failingRegions: ["lauterbourg"], failQuorum: 2, regionCount: 3 },
  regionFreshness: [
    { region: "paris", lastResultAt: new Date(Date.now() - 20_000).toISOString(), stale: false, status: "up" },
    { region: "gravelines", lastResultAt: new Date(Date.now() - 35_000).toISOString(), stale: false, status: "up" },
    {
      region: "lauterbourg",
      lastResultAt: new Date(Date.now() - 10_000).toISOString(),
      stale: false,
      status: "timeout",
      statusSince: new Date(Date.now() - 14 * 60_000).toISOString(),
    },
  ],
};

const DESIGN_REF_STALE_CHECK: CheckModel = {
  uid: "design-ref-stale",
  name: "api.example.com",
  status: "stale",
  lastResultAt: new Date(Date.now() - 8 * 3600_000).toISOString(),
  regionFreshness: [
    { region: "eu-west", lastResultAt: new Date(Date.now() - 8 * 3600_000).toISOString(), stale: true },
    { region: "lauterbourg", lastResultAt: new Date(Date.now() - 8 * 3600_000).toISOString(), stale: true },
  ],
};

const MOCK_ROWS: MockRow[] = [
  { id: "1", name: "api.example.com", status: "up", latency: "120 ms" },
  { id: "2", name: "checkout-prod", status: "up", latency: "85 ms" },
  // "warning" is the live amber status ("up, but something to report");
  // "degraded" is its aggregated rollup counterpart — both render amber and
  // route through the shared statusStyle() util.
  { id: "3", name: "billing-staging", status: "warning", latency: "950 ms" },
  { id: "6", name: "cdn-edge (24h)", status: "degraded", latency: "210 ms" },
  { id: "4", name: "auth.example.com", status: "down", latency: "—" },
  { id: "5", name: "static.example.com", status: "up", latency: "42 ms" },
];

function MockTableHeader() {
  return (
    <TableHeader>
      <TableRow>
        <TableHead>Name</TableHead>
        <TableHead>Status</TableHead>
        <TableHead>Latency</TableHead>
      </TableRow>
    </TableHeader>
  );
}

function HappyTable() {
  const [search, setSearch] = useState("");
  const debouncedSearch = useDebounce(search, 300);
  const rows = useMemo(() => {
    const q = debouncedSearch.trim().toLowerCase();
    if (!q) return MOCK_ROWS;
    return MOCK_ROWS.filter((r) => r.name.toLowerCase().includes(q));
  }, [debouncedSearch]);

  return (
    <div className="space-y-3">
      <div className="relative max-w-xs">
        <Search className="absolute left-3 top-1/2 -translate-y-1/2 h-4 w-4 text-muted-foreground" />
        <Input
          placeholder="Search…"
          value={search}
          onChange={(e) => setSearch(e.target.value)}
          className="pl-9"
        />
      </div>
      <div className="rounded-md border">
        <Table>
          <MockTableHeader />
          <TableBody>
            {rows.length === 0 ? (
              <TableRow>
                <TableCell
                  colSpan={3}
                  className="py-8 text-center text-sm text-muted-foreground"
                >
                  No matches.
                </TableCell>
              </TableRow>
            ) : (
              rows.map((row) => (
                <TableRow key={row.id}>
                  <TableCell className="font-medium">{row.name}</TableCell>
                  <TableCell>
                    <StatusBadge status={row.status} />
                  </TableCell>
                  <TableCell className="font-mono text-xs">
                    {row.latency}
                  </TableCell>
                </TableRow>
              ))
            )}
          </TableBody>
        </Table>
      </div>
    </div>
  );
}

function LoadingTable() {
  return (
    <div className="space-y-3">
      <Skeleton className="h-9 max-w-xs" />
      <div className="rounded-md border">
        <Table>
          <MockTableHeader />
          <TableBody>
            {Array.from({ length: 5 }).map((_, i) => (
              <TableRow key={i}>
                <TableCell colSpan={3}>
                  <Skeleton className="h-5 w-full" />
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </div>
    </div>
  );
}

function EmptyTable() {
  return (
    <div className="space-y-3">
      <div className="relative max-w-xs">
        <Search className="absolute left-3 top-1/2 -translate-y-1/2 h-4 w-4 text-muted-foreground" />
        <Input placeholder="Search…" disabled className="pl-9" />
      </div>
      <div className="rounded-md border">
        <Table>
          <MockTableHeader />
          <TableBody>
            <TableRow>
              <TableCell
                colSpan={3}
                className="py-12 text-center text-sm text-muted-foreground"
              >
                No items yet. Create the first one to get started.
              </TableCell>
            </TableRow>
          </TableBody>
        </Table>
      </div>
    </div>
  );
}

/** ClickableTable demonstrates the whole-row navigation pattern: the entire
 * <TableRow> is the click/keyboard target (no nested link or button), so the
 * row reads as a single `role="link"` to assistive tech. Used by list pages
 * whose rows open a detail route (e.g. discovery scans). In real code `onClick`
 * calls `navigate(...)`; here it's inert because the reference page has no live
 * detail target. */
function ClickableTable() {
  return (
    <div className="rounded-md border">
      <Table>
        <MockTableHeader />
        <TableBody>
          {MOCK_ROWS.slice(0, 3).map((row) => (
            <TableRow
              key={row.id}
              className="cursor-pointer hover:bg-muted/50"
              role="link"
              tabIndex={0}
              onClick={() => {
                /* navigate({ to: "/…/$uid", params: { uid: row.id } }) */
              }}
              onKeyDown={(e) => {
                if (e.key === "Enter" || e.key === " ") {
                  e.preventDefault();
                  /* navigate(...) */
                }
              }}
            >
              <TableCell className="font-medium">{row.name}</TableCell>
              <TableCell>
                <StatusBadge status={row.status} />
              </TableCell>
              <TableCell className="font-mono text-xs">{row.latency}</TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </div>
  );
}

/** Narrow rows where one cell holds an unpredictably long, unbreakable value
 * (a URL, a name with no natural wrap point). `max-w-0 w-full truncate` on the
 * <TableCell> — not just the text inside it — is what makes an auto-layout
 * <table> respect the column's fair share instead of growing to fit content;
 * pair it with `title` (or the Tooltip primitive above) so the full value is
 * still one hover/focus away. Columns that must never wrap (a badge, an
 * icon-link) get `whitespace-nowrap` so the flexible column absorbs the
 * leftover width — that's also the mechanism the blast-radius table on the
 * incident detail page uses to survive a 375px viewport. */
function TruncatedCellTable() {
  const rows = [
    {
      id: "1",
      name: "api.acme-staging.io document-storage version (http)",
      status: "up" as const,
    },
    {
      id: "2",
      name: "84698cfb-5b01-4fab-b898-13beda200722",
      status: "down" as const,
    },
  ];

  return (
    <div className="max-w-xs rounded-md border">
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead className="w-full">Check</TableHead>
            <TableHead className="whitespace-nowrap">State</TableHead>
            <TableHead className="whitespace-nowrap px-2" />
          </TableRow>
        </TableHeader>
        <TableBody>
          {rows.map((row) => (
            <TableRow key={row.id}>
              <TableCell className="w-full max-w-0">
                <a
                  href="#"
                  title={row.name}
                  className="block truncate text-primary hover:underline"
                >
                  {row.name}
                </a>
              </TableCell>
              <TableCell className="whitespace-nowrap">
                <StatusBadge status={row.status} />
              </TableCell>
              <TableCell className="whitespace-nowrap px-2 text-right">
                <a
                  href="#"
                  aria-label="Open check"
                  className="inline-flex text-muted-foreground hover:text-foreground"
                >
                  <ArrowUpRight className="h-3.5 w-3.5" />
                </a>
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </div>
  );
}

// Every provider type the icon map knows about, so the catalog shows all
// eight brand marks at once. A real instance renders whatever
// /api/v1/auth/providers reports, usually one or two of these.
const designReferenceAuthProviders = [
  { type: "google", name: "Google" },
  { type: "github", name: "GitHub" },
  { type: "microsoft", name: "Microsoft" },
  { type: "gitlab", name: "GitLab" },
  { type: "slack", name: "Slack" },
  { type: "discord", name: "Discord" },
  { type: "oidc", name: "SSO" },
  { type: "saml", name: "SAML" },
];

function OAuthProviderButtonsSection() {
  return (
    <Section
      id="oauth-provider-buttons"
      title="OAuth provider buttons"
      description="The two-column grid of third-party sign-in buttons plus its 'or' divider, shared by /login and /register. Feed it the provider list from useProviders(); it renders nothing when there is none, so no emptiness check at the call site. Clicking records oauth:<type> as the last-used method and performs a full-page navigation to the provider — every callback runs findOrCreateUser, so the same button both signs in and signs up. testIdPrefix namespaces the data-testids per page. The promoted 'last used' slot on /login is deliberately NOT part of this component: /register must not have one."
    >
      <div className="grid gap-3 rounded-md border bg-card p-4 md:grid-cols-[minmax(0,1fr)_minmax(0,1fr)] md:items-start">
        {/* Capture-phase stopPropagation so the catalog stays a catalog: a
            stray click here would otherwise really redirect the browser out
            of the app and into a provider's consent screen. */}
        <div
          className="min-w-0 max-w-sm"
          onClickCapture={(event) => event.stopPropagation()}
        >
          <OAuthProviderButtons
            org="default"
            providers={designReferenceAuthProviders}
            testIdPrefix="login"
          />
        </div>
        <CodeSnippet
          code={`import { OAuthProviderButtons } from "@/components/auth/oauth-provider-buttons";\n\nconst { data: providersData } = useProviders();\n\n<OAuthProviderButtons\n  org={org}\n  providers={providersData?.providers}\n  disabled={register.isPending}\n  testIdPrefix="register"\n/>`}
        />
      </div>
    </Section>
  );
}

function TwoFactorChallengeSection() {
  return (
    <Section
      id="two-factor-challenge"
      title="Two-factor challenge"
      description="The code step of a sign-in for a user with TOTP enabled: a 6-digit authenticator code, or a recovery code. Shared by the password login page and the federated-login handoff route (/auth/complete), so both ask the same way. It submits through AuthContext's verify2FA / useRecoveryCode, maps the attempt throttle's 429 to a translated message, and hands every other failure to onError. The caller renders the error and decides where to land."
    >
      <div className="grid gap-3 rounded-md border bg-card p-4 md:grid-cols-[minmax(0,1fr)_minmax(0,1fr)] md:items-start">
        {/* Capture-phase stopPropagation keeps the catalog inert: a submit here
            would otherwise send a fake temp token to the API. */}
        <div
          className="min-w-0 max-w-sm"
          onSubmitCapture={(event) => {
            event.preventDefault();
            event.stopPropagation();
          }}
        >
          <TwoFactorChallenge
            tempToken="design-reference"
            onVerified={() => {}}
            onError={() => {}}
            onBack={() => {}}
          />
        </div>
        <CodeSnippet
          code={`import { TwoFactorChallenge } from "@/components/shared/two-factor-challenge";\n\n<TwoFactorChallenge\n  tempToken={challenge.tempToken}\n  onAttempt={() => setError(null)}\n  onVerified={(result) => land(result)}\n  onError={(err, message) => setError(message ?? describe(err))}\n  onBack={() => navigate({ to: "/login" })}\n/>`}
        />
      </div>
    </Section>
  );
}

function ResendConfirmationSection() {
  return (
    <Section
      id="resend-confirmation"
      title="Resend confirmation"
      description="The 'Send it again' button of a sign-up's confirmation email, with its spam-folder line and 60 s countdown. Used on the 'Check your email' screen (justSent: the countdown starts at once) and on the sign-in page when the address is not confirmed yet."
    >
      <div className="grid gap-3 rounded-md border bg-card p-4 md:grid-cols-[minmax(0,1fr)_minmax(0,1fr)] md:items-start">
        {/* Capture-phase stopPropagation keeps the catalog inert: a click here
            would otherwise call the API. */}
        <div
          className="min-w-0 max-w-sm"
          onClickCapture={(event) => event.stopPropagation()}
        >
          <ResendConfirmation email="alice@acme.com" />
        </div>
        <CodeSnippet
          code={`import { ResendConfirmation } from "@/components/auth/resend-confirmation";\n\n<ResendConfirmation email={submittedEmail} justSent />`}
        />
      </div>
    </Section>
  );
}

function KeyboardShortcutsSection() {
  return (
    <Section
      id="keyboard-shortcuts"
      title="Keyboard shortcuts"
      description="Page-level shortcuts use useHotkey (src/hooks/use-hotkey.ts): it skips events already handled (Radix layers consume Esc first), typing in inputs, and Ctrl/Cmd/Alt unless declared with mod. Cmd/Ctrl+Enter clicks the button marked data-submit-shortcut via useSubmitShortcut. The ? dialog (ShortcutsHelp) lists them. Hint keys use the Kbd primitive, hidden on narrow widths."
    >
      <div className="flex flex-wrap items-center gap-2" data-testid="design-kbd-examples">
        <Kbd>Esc</Kbd>
        <Kbd>/</Kbd>
        <Kbd>n</Kbd>
        <Kbd>?</Kbd>
        <Kbd>Ctrl/Cmd</Kbd>
        <Kbd>Enter</Kbd>
      </div>
      <div className="mt-3 max-w-md space-y-2 rounded-md border p-3" data-testid="design-shortcuts-help-content">
        <ShortcutsList />
        <Button
          size="sm"
          variant="outline"
          data-testid="design-open-shortcuts-help"
          onClick={() =>
            document.dispatchEvent(new KeyboardEvent("keydown", { key: "?", bubbles: true }))
          }
        >
          Open the ? dialog
        </Button>
      </div>
      <pre className="mt-3 overflow-x-auto rounded-md border bg-muted p-3 text-xs">{`useHotkey("n", () => navigate(...));
useHotkey("Escape", onEsc, { allowInEditable: true });
useHotkey("Enter", submit, { mod: true, allowInEditable: true });`}</pre>
    </Section>
  );
}

function DataDisplaySection() {
  return (
    <Section
      id="data-display"
      title="Data display"
      description="The canonical list pattern: rounded-md border around the table, debounced search input, status badge per row. Three side-by-side variants — happy, loading, empty — because new features cut corners on these states."
    >
      <div className="grid gap-4 lg:grid-cols-3">
        <div className="space-y-2">
          <h3 className="text-sm font-medium">Happy path</h3>
          <HappyTable />
        </div>
        <div className="space-y-2">
          <h3 className="text-sm font-medium">Loading</h3>
          <LoadingTable />
        </div>
        <div className="space-y-2">
          <h3 className="text-sm font-medium">Empty</h3>
          <EmptyTable />
        </div>
      </div>
      <CodeSnippet
        code={`import {\n  Table,\n  TableBody,\n  TableCell,\n  TableHead,\n  TableHeader,\n  TableRow,\n} from "@/components/ui/table";\nimport { Skeleton } from "@/components/ui/skeleton";\nimport { useDebounce } from "@/lib/use-debounce";`}
      />

      <div className="space-y-2 pt-2">
        <h3 className="text-sm font-medium">Clickable rows</h3>
        <p className="text-sm text-muted-foreground">
          When a row opens a detail route, make the whole <code>TableRow</code>{" "}
          the target — not a trailing "View" link. Add{" "}
          <code>cursor-pointer hover:bg-muted/50</code> for affordance, and keep
          it keyboard-accessible with <code>role="link"</code>,{" "}
          <code>tabIndex=&#123;0&#125;</code>, and an Enter/Space{" "}
          <code>onKeyDown</code>. The row must contain no nested links or
          buttons so the click target is unambiguous.
        </p>
        <ClickableTable />
      </div>
      <CodeSnippet
        code={`import { useNavigate } from "@tanstack/react-router";\n\nconst navigate = useNavigate();\nconst open = () =>\n  void navigate({ to: "/orgs/$org/widgets/$uid", params: { org, uid: row.uid } });\n\n<TableRow\n  className="cursor-pointer hover:bg-muted/50"\n  role="link"\n  tabIndex={0}\n  onClick={open}\n  onKeyDown={(e) => {\n    if (e.key === "Enter" || e.key === " ") {\n      e.preventDefault();\n      open();\n    }\n  }}\n>\n  {/* cells — no nested <Link>/<Button> */}\n</TableRow>`}
      />

      <div className="space-y-2 pt-2">
        <h3 className="text-sm font-medium">Truncated cell</h3>
        <p className="text-sm text-muted-foreground">
          When a column's value has no natural break point (a UUID, a long URL),
          let it truncate instead of wrapping to several lines or forcing the
          table wider than its container. Give the <code>TableCell</code> itself{" "}
          <code>max-w-0</code> — not just the text node inside it — so the
          browser's table layout algorithm shrinks that column to its fair share
          instead of growing to fit the content. <code>max-w-0</code> alone is
          not enough: it leaves the column with zero preferred width, so the
          table hands all its spare width to the <em>other</em> columns and the
          name ends up a few characters wide even on a desktop. Add{" "}
          <code>w-full</code> to that column (head and cell) so it claims the
          spare width, and give the columns that must stay one line (a badge,
          an icon-link) <code>whitespace-nowrap</code> so they shrink to their
          content. Pair the truncated
          element with a <code>title</code> attribute (or Tooltip, above) so the
          full value is still reachable on hover/focus. Two link targets in one
          row (here: the name → detail page, the trailing icon → a related page)
          stay distinguishable by weight — underlined text vs. a muted icon —
          rather than by color alone.
        </p>
        <TruncatedCellTable />
      </div>
      <CodeSnippet
        code={`<TableHead className="w-full">Check</TableHead>\n<TableHead className="whitespace-nowrap">State</TableHead>\n<TableHead className="whitespace-nowrap px-2" />\n\n<TableCell className="w-full max-w-0">\n  <Link to="..." title={name} className="block truncate text-primary hover:underline">\n    {name}\n  </Link>\n</TableCell>\n<TableCell className="whitespace-nowrap">\n  <Badge>{state}</Badge>\n</TableCell>\n<TableCell className="whitespace-nowrap px-2 text-right">\n  <Link to="..." aria-label="Open check" className="inline-flex text-muted-foreground hover:text-foreground">\n    <ArrowUpRight className="h-3.5 w-3.5" />\n  </Link>\n</TableCell>`}
      />

      <div className="space-y-2 pt-2" data-testid="design-ref-screenshot">
        <h3 className="text-sm font-medium">Screenshot image</h3>
        <p className="text-sm text-muted-foreground">
          A stored capture is rendered with{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            ScreenshotImageLink
          </code>
          : the image is a link to its full-size self, opened in a new tab, so
          the browser&apos;s own viewer is the lightbox (no dependency). The
          incident screenshot card and the check page&apos;s Screenshots card
          both use it, which is what keeps a capture looking the same wherever
          it appears. Full width for the latest capture; for a thumbnail strip,
          give the frame an aspect ratio and the image{" "}
          <code>object-cover object-top</code>, and put the capture time in{" "}
          <code>title</code>. The <code>src</code> is the signed{" "}
          <code>downloadUrl</code>, which expires after an hour: re-fetch the
          listing rather than caching it.
        </p>
        <div className="grid max-w-xl gap-3">
          <ScreenshotImageLink src={DESIGN_REF_SCREENSHOT} alt="Example capture" />
          <ul className="grid grid-cols-2 gap-2 sm:grid-cols-4">
            {[0, 1, 2, 3].map((i) => (
              <li key={i}>
                <ScreenshotImageLink
                  src={DESIGN_REF_SCREENSHOT}
                  alt="Example thumbnail"
                  title="Captured 10:42 from eu-west"
                  className="aspect-video"
                  imgClassName="h-full w-full object-cover object-top"
                />
              </li>
            ))}
          </ul>
        </div>
      </div>
      <CodeSnippet
        code={`import { ScreenshotImageLink } from "@/components/shared/screenshot-image";\n\n<ScreenshotImageLink src={shot.downloadUrl} alt={t("…alt")} />\n\n// Thumbnail in a strip\n<ScreenshotImageLink\n  src={shot.downloadUrl}\n  alt={t("…alt")}\n  title={capturedAtAndRegion}\n  className="aspect-video"\n  imgClassName="h-full w-full object-cover object-top"\n/>`}
      />

      <div className="space-y-2 pt-2">
        <h3 className="text-sm font-medium">Evaluation card</h3>
        <p className="text-sm text-muted-foreground">
          The result-detail card for a passive check&apos;s scheduler-written
          row (spec 2026-09-02-04). It is the reading half of the Row-kind badge
          in Buttons &amp; badges: the badge says &quot;this row is not a
          beat&quot; in a table, this card says it on the row&apos;s own page
          and links to the beat the evaluation actually read. Same shape as{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            DnsblCard
          </code>{" "}
          and{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            EmailDeliveryCard
          </code>
          : it self-hides when the output is not its own, and it exports the
          keys it renders so the page can strip them from the raw Output dump —
          which is what makes that dump disappear entirely here instead of
          repeating the card as JSON.
        </p>
        <EvaluationCardExample />
      </div>
      <CodeSnippet
        code={`import {\n  EvaluationCard,\n  EVALUATION_OUTPUT_KEYS,\n  isEvaluationOutput,\n} from "@/components/checks/evaluation-card";\n\n<EvaluationCard\n  org={org}\n  checkUid={checkUid}\n  checkType={check?.type}\n  output={result.output}\n  periodStart={result.periodStart}\n/>`}
      />
    </Section>
  );
}

/* A stand-in capture for the Screenshot image example: an inline SVG data URL
 * (img-src allows data:), so the catalog needs no stored file. */
const DESIGN_REF_SCREENSHOT =
  "data:image/svg+xml;utf8," +
  encodeURIComponent(
    '<svg xmlns="http://www.w3.org/2000/svg" width="640" height="360" viewBox="0 0 640 360">' +
      '<rect width="640" height="360" fill="#f1f5f9"/>' +
      '<rect width="640" height="48" fill="#1e3a8a"/>' +
      '<rect x="32" y="88" width="360" height="24" rx="4" fill="#cbd5e1"/>' +
      '<rect x="32" y="128" width="520" height="14" rx="4" fill="#e2e8f0"/>' +
      '<rect x="32" y="152" width="480" height="14" rx="4" fill="#e2e8f0"/>' +
      '<rect x="32" y="200" width="160" height="40" rx="6" fill="#2563eb"/>' +
      "</svg>",
  );

/* A live EvaluationCard on a synthetic evaluation row: an on-time heartbeat
 * evaluated by SolidPing 12 s after the beat it read. */
function EvaluationCardExample() {
  return (
    <div className="max-w-xl">
      <EvaluationCard
        org="default"
        checkUid="00000000-0000-7000-8000-00000000cafe"
        checkType="heartbeat"
        periodStart="2026-09-02T12:36:50.000Z"
        output={{
          message: "Heartbeat on time",
          evaluation: true,
          lastSignalAt: "2026-09-02T12:36:38Z",
          lastSignalResultUid: "00000000-0000-7000-8000-00000000beef",
        }}
      />
    </div>
  );
}

/* Two example tables sharing the same tier logic as the checks and incidents
 * list pages (spec 2026-08-28-08): identity + the one "live signal" column +
 * row actions stay visible at every width; the widest or most redundant
 * columns fold away first via `hidden <bp>:table-cell`. Shrink the browser
 * window (or the design-reference iframe) to see Type/Target/Status drop off
 * below `sm`/`md`. */
function ResponsiveDemoTable() {
  const rows: {
    id: string;
    name: string;
    type: string;
    target: string;
    status: "up" | "warning";
    response: string;
  }[] = [
    {
      id: "1",
      name: "api.acme.com health",
      type: "HTTP",
      target: "https://api.acme.com/health",
      status: "up",
      response: "42ms",
    },
    {
      id: "2",
      name: "checkout-prod-gateway-eu",
      type: "TCP",
      target: "checkout.acme.com:443",
      status: "warning",
      response: "812ms",
    },
  ];

  return (
    <div className="rounded-md border">
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>Name</TableHead>
            <TableHead className="hidden sm:table-cell">Type</TableHead>
            <TableHead className="hidden md:table-cell">Target</TableHead>
            <TableHead className="hidden md:table-cell">Status</TableHead>
            <TableHead>Response</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {rows.map((row) => (
            <TableRow key={row.id}>
              <TableCell className="max-w-0">
                <div className="flex min-w-0 items-center gap-2">
                  <StatusDot status={row.status} />
                  <span className="min-w-0 truncate">{row.name}</span>
                </div>
              </TableCell>
              <TableCell className="hidden sm:table-cell">{row.type}</TableCell>
              <TableCell className="hidden max-w-[220px] truncate font-mono text-xs text-muted-foreground md:table-cell">
                {row.target}
              </TableCell>
              <TableCell className="hidden md:table-cell">
                <StatusBadge status={row.status} />
              </TableCell>
              <TableCell className="font-mono text-xs">
                {row.response}
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </div>
  );
}

function ResponsiveTableSection() {
  return (
    <Section
      id="responsive-table"
      title="Responsive table"
      description="Hide secondary columns below a breakpoint instead of letting a wide table fall back to horizontal scroll. Used by the checks and incidents list pages (spec 2026-08-28-08); the canonical pattern for any list page with more columns than fit a phone."
    >
      <ResponsiveDemoTable />
      <CodeSnippet
        code={`<TableHead>Name</TableHead>\n<TableHead className="hidden sm:table-cell">Type</TableHead>\n<TableHead className="hidden md:table-cell">Target</TableHead>\n\n<TableCell className="max-w-0">\n  <div className="flex min-w-0 items-center gap-2">\n    <StatusDot status={row.status} />\n    {/* min-w-0 on the span too — a flex item's default min-width:auto\n        stops "truncate" from ever actually shrinking it below its\n        content size. */}\n    <span className="min-w-0 truncate">{row.name}</span>\n  </div>\n</TableCell>\n<TableCell className="hidden sm:table-cell">{row.type}</TableCell>\n<TableCell className="hidden md:table-cell">{row.target}</TableCell>`}
      />
      <ul className="list-disc space-y-1.5 pl-5 text-sm text-muted-foreground">
        <li>
          <strong className="text-foreground">
            Always the head/cell pair.
          </strong>{" "}
          Apply the exact same <code>hidden &lt;bp&gt;:table-cell</code> class
          to the <code>TableHead</code> AND every matching{" "}
          <code>TableCell</code> in that column. A mismatched pair doesn't error
          — it silently shifts every following column under the wrong header,
          and only at the breakpoint where it applies, so it's easy to ship and
          hard to notice in review.
        </li>
        <li>
          <strong className="text-foreground">
            Tier by importance, not by width.
          </strong>{" "}
          Identity (name/title, ideally with its status dot folded in), the one
          live/primary signal, and row actions stay visible at every width. The
          widest or most redundant columns — a status badge next to a dot that
          already conveys it, a "check" column that duplicates the row's own
          title — fold away first, at <code>sm</code> then <code>md</code>.
        </li>
        <li>
          <strong className="text-foreground">
            Hiding columns alone doesn't stop overflow.
          </strong>{" "}
          A remaining cell whose content can't shrink — a long check name, an
          incident title, a UUID — still forces the page wider even after every
          secondary column is gone. Give that <code>TableCell</code>{" "}
          <code>max-w-0</code> and its content <code>truncate</code> (add an
          explicit <code>max-w-[…]</code> when the cell holds more than one flex
          child, as in the incidents title cell's dot + badges + title). When
          the truncated element is itself a flex item (inside a{" "}
          <code>flex</code> row, not just a plain block), it also needs its own{" "}
          <code>min-w-0</code> — a flex item's default{" "}
          <code>min-width: auto</code> stops <code>truncate</code> from ever
          shrinking it below its content size, so the class is present but
          silently does nothing. A badge cluster in the same cell needs{" "}
          <code>flex-wrap</code> too, or a badge-heavy row overflows regardless
          of column hiding. Verify against{" "}
          <code>document.documentElement.scrollWidth {"<="} clientWidth</code>{" "}
          at 375px — the real invariant, not just "the columns look hidden."
        </li>
      </ul>
    </Section>
  );
}

function CopyableCodeSection() {
  return (
    <Section
      id="copyable-code"
      title="Copyable code"
      description="A short, always-visible monospace value (URL, one-liner command) with an inline copy-to-clipboard button. Use for values that should never require an extra click to reveal. For long or optional payloads, use Collapsible code below instead. Lives on the AI assistants (MCP) page."
    >
      <div className="grid gap-3 rounded-md border bg-card p-4 md:grid-cols-[minmax(0,1fr)_minmax(0,1fr)] md:items-start">
        <div className="space-y-2">
          <CopyableCode code="https://monitoring.example.com/api/v1/mcp" />
          <CopyableCode code="claude mcp add --transport http solidping <url>" />
          {/* Multi-line variant: the block scrolls horizontally inside its card (Server > Usage payload). */}
          <CopyableCode code={'{\n  "schema": 1,\n  "version": "1.2.3",\n  "metrics": { "checks": 12 }\n}'} />
        </div>
        <CodeSnippet
          code={`import { CopyableCode } from "@/components/shared/copyable-code";\n\n<CopyableCode code="https://monitoring.example.com/api/v1/mcp" />`}
        />
      </div>
    </Section>
  );
}

function SecretTextSection() {
  return (
    <Section
      id="secret-text"
      title="Secret text"
      description="Every secret shown to the user as text goes through this: a shown-once token, a generated key, a signing secret, recovery codes, a command line that embeds one. It renders a <code> (or a pre, div or span through the as prop) that always carries ph-no-capture and data-secret-text, so PostHog session replay (which keeps page text, only typed values are masked) and autocapture never record it. A secret in a CopyableCode or CopyableInline takes their secret prop; a text-type secret input takes data-secret-input. The ESLint rule secret-local/require-secret-text flags a <code>/<pre> rendering a secret-named value without it. That rule cannot see a value passed under a generic name, so a generic config renderer (CheckConfigView) must wrap the keys the check response lists in redactedConfigKeys (the heartbeat/email token, the SMTP delivery_to) in SecretText and leave the other rows readable. Lives in the region key and enrollment token dialogs."
    >
      <div className="grid gap-3 rounded-md border bg-card p-4 md:grid-cols-[minmax(0,1fr)_minmax(0,1fr)] md:items-start">
        <div className="min-w-0 space-y-2">
          <SecretText
            className="block overflow-x-auto rounded bg-muted px-2 py-1.5 text-xs"
            data-testid="design-reference-secret-text"
          >
            AGE-SECRET-KEY-1EXAMPLEEXAMPLEEXAMPLEEXAMPLEEXAMPLEEXAMPLEEXAMPLE
          </SecretText>
          <SecretText as="pre" className="max-w-full overflow-x-auto rounded bg-muted p-2 text-xs">
            SP_AGENT_REGION_KEYS=AGE-SECRET-KEY-1EXAMPLE…
          </SecretText>
        </div>
        <CodeSnippet
          code={`import { SecretText } from "@/components/ui/secret-text";\n\n// Every secret shown to the user as text goes through this.\n<SecretText className="text-xs" data-testid="minted-token">{minted.token}</SecretText>\n<SecretText as="pre">{dockerRunCommand(origin, minted.token)}</SecretText>\n\n// A credential in a copyable block:\n<CopyableCode secret code={dockerRun} />`}
        />
      </div>
    </Section>
  );
}

function AnalyticsConsentBannerSection() {
  return (
    <Section
      id="analytics-consent-banner"
      title="Analytics consent banner"
      description="The one question asked before product analytics (PostHog) loads, mounted by AnalyticsProvider in the bottom corner, only where PostHog is configured, never when the browser sends Do Not Track or Global Privacy Control. Refuse and Accept are the same outline button side by side: refusing must be as easy as accepting. The answer lasts 6 months and is changed in Account > Profile. Shown here inline (inline prop, buttons inert)."
    >
      <div className="grid gap-3 rounded-md border bg-card p-4 md:grid-cols-[minmax(0,1fr)_minmax(0,1fr)] md:items-start">
        <AnalyticsConsentBanner hosted inline />
        <CodeSnippet
          code={`import { AnalyticsConsentBanner } from "@/components/shared/analytics-consent-banner";\n\n// Mounted by AnalyticsProvider; do not mount it elsewhere.\n<AnalyticsConsentBanner hosted={deploymentMode === "saas"} />`}
        />
      </div>
    </Section>
  );
}

function CopyableInlineSection() {
  return (
    <Section
      id="copyable-inline"
      title="Copyable inline"
      description="A copy-to-clipboard icon button for a value shown elsewhere on the page — a form-field-style ID/URL row (inline, the default) or a bare button next to a caller-rendered value block, e.g. a <pre> error box (inline={false}). For a boxed, always-visible code block use Copyable code above; for a collapsible block use Collapsible code below. Lives on the notification delivery detail page."
    >
      <div className="grid gap-3 rounded-md border bg-card p-4 md:grid-cols-[minmax(0,1fr)_minmax(0,1fr)] md:items-start">
        <div className="space-y-3">
          <div className="space-y-1">
            <div className="text-muted-foreground text-xs">Request URL</div>
            <CopyableInline
              value="https://hooks.example.com/incoming/018e"
              label="request URL"
            />
          </div>
          <div className="flex items-start gap-2">
            <pre className="min-w-0 flex-1 overflow-x-auto whitespace-pre-wrap break-words rounded-md bg-muted p-3 font-mono text-xs text-destructive">
              connect ECONNREFUSED
            </pre>
            <CopyableInline
              value="connect ECONNREFUSED"
              label="error"
              inline={false}
              size="md"
            />
          </div>
        </div>
        <CodeSnippet
          code={`import { CopyableInline } from "@/components/shared/copyable-code";\n\n// Form-field-style row (inline, default)\n<CopyableInline value={url} label="request URL" />\n\n// Bare button next to a caller-rendered value block\n<CopyableInline value={error} label="error" inline={false} size="md" />`}
        />
      </div>
    </Section>
  );
}

function DnsRecordRowSection() {
  return (
    <Section
      id="dns-record-row"
      title="DNS record row"
      description="A single DNS record the user must create — a labeled Type / Name / Value grid with copy-to-clipboard buttons on the copyable values. Used by the status-page custom-domain section, which since v0.8.0 asks for exactly one record: the routing CNAME (shared mode below, or the per-page token target in token mode)."
    >
      <div className="grid gap-3 rounded-md border bg-card p-4 md:grid-cols-[minmax(0,1fr)_minmax(0,1fr)] md:items-start">
        <div className="space-y-2">
          <DnsRecordRow
            record={{
              type: "CNAME",
              name: "status.acme.com",
              value: "cname.solidping.io",
            }}
          />
          <DnsRecordRow
            record={{
              type: "CNAME",
              name: "status.acme.com",
              value: "spq7f3k2m6x4t7b.cname.solidping.io",
            }}
          />
        </div>
        <CodeSnippet
          code={`import { DnsRecordRow } from "@/components/shared/dns-record-row";\n\n<DnsRecordRow record={{ type: "CNAME", name: "status.acme.com", value: "cname.solidping.io" }} />`}
        />
      </div>
    </Section>
  );
}

function CollapsibleCodeSection() {
  return (
    <Section
      id="collapsible-code"
      title="Collapsible code"
      description="A native <details> disclosure wrapping a copyable monospace block. Use for long, optional payloads (webhook request/response bodies, raw JSON) that should default collapsed but stay one click from view. Keyboard- and touch-friendly; no extra dependency. Shared by the notification delivery detail page and the AI assistants page."
    >
      <div className="grid gap-3 rounded-md border bg-card p-4 md:grid-cols-[minmax(0,1fr)_minmax(0,1fr)] md:items-start">
        <div className="space-y-2">
          <CollapsibleCode
            label="Request payload"
            value={`{\n  "type": "incident.created",\n  "data": { "incident": { "uid": "018e…" } }\n}`}
          />
          <CollapsibleCode
            label="Response body"
            value={`{ "error": "service unavailable" }`}
            defaultOpen
          />
        </div>
        <CodeSnippet
          code={`import { CollapsibleCode } from "@/components/shared/copyable-code";\n\n<CollapsibleCode label="Response body" value={json} defaultOpen={failed} />`}
        />
      </div>
    </Section>
  );
}

// A 1x1 transparent PNG: the reference page must be self-contained, so the
// sample image is inline rather than a network fetch.
const sampleEvidenceImage =
  "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==";

function EvidenceImageSection() {
  return (
    <Section
      id="evidence-image"
      title="Evidence image (captioned)"
      description="A captured image shown as evidence, wrapped in <figure>/<figcaption>. Use whenever an image is a PROBE ARTIFACT rather than decoration: the caption must say when and from where it was captured, and must not overclaim what it proves. The image is a link to its own full-resolution URL (no lightbox dependency), and scales to the container so it stays usable on a phone. Used by the incident screenshot card."
    >
      <div className="grid gap-3 rounded-md border bg-card p-4 md:grid-cols-[minmax(0,1fr)_minmax(0,1fr)] md:items-start">
        <figure className="space-y-2">
          <a
            href={sampleEvidenceImage}
            target="_blank"
            rel="noopener noreferrer"
            className="block overflow-hidden rounded-md border bg-muted"
          >
            <img
              src={sampleEvidenceImage}
              alt="Sample captured evidence"
              loading="lazy"
              className="h-24 w-full max-w-full object-cover"
            />
          </a>
          <figcaption className="text-xs text-muted-foreground">
            Captured 21/08/2026, 09:14:02 from eu-west, shortly after failure
            detection.
          </figcaption>
        </figure>
        <CodeSnippet
          code={`<figure className="space-y-2">\n  <a href={url} target="_blank" rel="noopener noreferrer"\n     className="block overflow-hidden rounded-md border bg-muted">\n    <img src={url} alt={alt} loading="lazy" className="h-auto w-full max-w-full" />\n  </a>\n  <figcaption className="text-xs text-muted-foreground">{caption}</figcaption>\n</figure>`}
        />
      </div>
    </Section>
  );
}

function MutedInlineExternalLinkSection() {
  return (
    <Section
      id="muted-inline-external-link"
      title="Muted inline external link"
      description='A quiet outbound link inline in muted text — for a footer or aside where the link is a courtesy, not a call to action, so it must not compete with the page&apos;s real actions. Keeps text-muted-foreground even on hover, gains underline-offset-4 hover:underline for the click affordance, and always carries target="_blank" rel="noopener noreferrer" (dash0&apos;s standard for any link leaving the app). Used by the login page footer&apos;s brand and changelog links.'
    >
      <div className="grid gap-3 rounded-md border bg-card p-4 md:grid-cols-[minmax(0,1fr)_minmax(0,1fr)] md:items-start">
        <div className="text-center text-xs text-muted-foreground">
          <a
            href="https://www.solidping.io/"
            target="_blank"
            rel="noopener noreferrer"
            className="underline-offset-4 hover:underline"
          >
            SolidPing
          </a>{" "}
          <a
            href="https://docs.solidping.io/changelog"
            target="_blank"
            rel="noopener noreferrer"
            className="underline-offset-4 hover:underline"
          >
            v0.24.0
          </a>
        </div>
        <CodeSnippet
          code={`<a href={url} target="_blank" rel="noopener noreferrer"\n   className="text-muted-foreground underline-offset-4 hover:underline">\n  {label}\n</a>`}
        />
      </div>
    </Section>
  );
}

function CollapsibleSectionSection() {
  const [errSignal, setErrSignal] = useState(0);
  return (
    <Section
      id="collapsible-section"
      title="Collapsible section"
      description="Progressive-disclosure section for long forms: a header that shows the section title, a value-summary line while collapsed, and a 'customized' badge when values deviate from defaults. Bump expandSignal to force-open + scroll a section (validation error on submit, or a ?section= deep-link). Default it open when it already holds non-default values. Used to tame the check create/edit form."
    >
      <div className="grid gap-3 rounded-md border bg-card p-4 md:grid-cols-[minmax(0,1fr)_minmax(0,1fr)] md:items-start">
        <div className="space-y-3">
          <CollapsibleSection
            id="demo-flapping"
            title="Flapping"
            summary="window 6h, cooldown ×5 (defaults)"
          >
            <p className="text-sm text-muted-foreground">
              Tuning knobs live here — collapsed by default because most users
              never touch them.
            </p>
          </CollapsibleSection>
          <CollapsibleSection
            title="Incident tracking"
            summary="confirm 300s, recover 120s"
            customized
            defaultOpen
          >
            <p className="text-sm text-muted-foreground">
              Opens by default and shows the "customized" badge because its
              values deviate from the defaults.
            </p>
          </CollapsibleSection>
          <CollapsibleSection
            title="Advanced"
            summary="timeout 15s (default)"
            expandSignal={errSignal}
          >
            <p className="text-sm text-destructive">
              A field in here has an error — the section force-expanded.
            </p>
          </CollapsibleSection>
          <Button
            size="sm"
            variant="outline"
            onClick={() => setErrSignal((n) => n + 1)}
          >
            Simulate submit error (expand "Advanced")
          </Button>
        </div>
        <CodeSnippet
          code={`import { CollapsibleSection } from "@/components/ui/collapsible-section";\n\n<CollapsibleSection\n  id="flapping"\n  title="Flapping"\n  summary="window 6h, cooldown ×5 (defaults)"\n  customized={isCustomized}\n  defaultOpen={hasNonDefaults}\n  expandSignal={hasError ? submitNonce : 0}\n>\n  {/* fields */}\n</CollapsibleSection>`}
        />
      </div>
    </Section>
  );
}

function SecondaryDisclosureCardSection() {
  return (
    <Section
      id="secondary-disclosure-card"
      title="Secondary disclosure card"
      description="Two actions that used to sit side by side with equal weight, where one is now clearly the default: the primary form goes above, full width, and the rarer option becomes an outlined card whose heading and one-line description stay visible while its body collapses behind a trigger. Used by /no-org — 'here is an organization for you' first, 'join an existing one' below. Unlike Collapsible section (above), the heading is a SIBLING of the trigger, not inside it, so it stays a real heading for assistive tech and role-based tests. Reach for Collapsible section instead when you are taming a long form."
    >
      <div className="grid gap-3 rounded-md border bg-card p-4 md:grid-cols-[minmax(0,1fr)_minmax(0,1fr)] md:items-start">
        <SecondaryDisclosureCard
          title="Join an existing organization"
          description="Ask the admins of an organization to add you."
          expandLabel="I'd rather join an existing organization"
          collapseLabel="Hide"
        >
          <p className="text-sm text-muted-foreground">
            The rarer path lives here — present, one click away, and visibly not
            the thing we expect you to do.
          </p>
        </SecondaryDisclosureCard>
        <CodeSnippet
          code={`import { SecondaryDisclosureCard } from "@/components/ui/secondary-disclosure-card";\n\n<SecondaryDisclosureCard\n  title={t("noOrg.joinTitle")}\n  description={t("noOrg.joinDescription")}\n  expandLabel={t("noOrg.joinExpand")}\n  collapseLabel={t("noOrg.joinCollapse")}\n  data-testid="no-org-join-toggle"\n>\n  {/* the secondary form */}\n</SecondaryDisclosureCard>`}
        />
      </div>
    </Section>
  );
}

/** Escapes a value for safe interpolation into a double-quoted HTML attribute
 * — same helper `StatusPageWidgetCard` uses to build its preview `srcDoc`. */
function demoEscapeHtmlAttr(value: string): string {
  return value
    .replace(/&/g, "&amp;")
    .replace(/"/g, "&quot;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;");
}

function SandboxedPreviewSection() {
  const [label, setLabel] = useState('Try: "><b>bold</b>');
  // The frame has an opaque origin, so it cannot read the app's CSS variables —
  // it renders on browser defaults (black on transparent) and goes unreadable
  // over a dark page. Hand it concrete colors instead, the same way
  // StatusPageWidgetCard builds its own preview.
  const dark = useIsDarkTheme();
  const surface = dark
    ? { background: "#0b1220", color: "#e5e7eb", border: "#374151" }
    : { background: "#f8fafc", color: "#1f2937", border: "#d1d5db" };
  const srcDoc = `<!doctype html><html><body style="margin:0;padding:16px;font-family:ui-sans-serif,system-ui,sans-serif;display:flex;align-items:center;justify-content:center;height:100%;box-sizing:border-box;background:${surface.background};color:${surface.color};">
  <span data-label="${demoEscapeHtmlAttr(label)}" style="border:1px solid ${surface.border};border-radius:9999px;padding:6px 12px;">${demoEscapeHtmlAttr(label)}</span>
</body></html>`;

  return (
    <Section
      id="sandboxed-preview"
      title="Sandboxed preview (iframe)"
      description={
        "Renders third-party or user-typed HTML byte-for-byte — not a React " +
        "replica that could drift — via a sandboxed <iframe srcDoc>. Two rules " +
        'keep it safe: sandbox="allow-scripts" only (no allow-same-origin, so ' +
        "the frame gets an opaque origin and can't reach the parent document " +
        "or its storage), and every interpolated value is HTML-attribute-" +
        "escaped before it goes into the srcDoc string — the preview parses " +
        "user input as markup, so an unescaped quote could inject a new " +
        "attribute or tag. Used by StatusPageWidgetCard to preview the real " +
        "/embed/v1/widget.js script with the operator's own label overrides."
      }
    >
      <div className="grid gap-3 rounded-md border bg-card p-4 md:grid-cols-[minmax(0,1fr)_minmax(0,1fr)] md:items-start">
        <div className="space-y-3">
          <div className="space-y-2">
            <Label htmlFor="demo-sandboxed-preview-input">
              Label (try a quote-breakout attempt)
            </Label>
            <Input
              id="demo-sandboxed-preview-input"
              value={label}
              onChange={(event) => setLabel(event.target.value)}
            />
          </div>
          <div className="overflow-hidden rounded-lg border border-dashed">
            <iframe
              title="Sandboxed preview demo"
              srcDoc={srcDoc}
              sandbox="allow-scripts"
              className="h-28 w-full"
            />
          </div>
          <p className="text-xs text-muted-foreground">
            The typed value renders as inert text even when it contains markup —
            escaping happens before the string ever reaches the iframe's HTML
            parser. The frame also gets explicit background and text colors: an
            opaque origin can't read the app's CSS variables, so a frame left on
            browser defaults renders black-on-transparent and disappears against
            dark mode.
          </p>
        </div>
        <CodeSnippet
          code={`function escapeHtmlAttr(value: string): string {\n  return value\n    .replace(/&/g, "&amp;")\n    .replace(/"/g, "&quot;")\n    .replace(/</g, "&lt;")\n    .replace(/>/g, "&gt;");\n}\n\n// Sandboxed frames can't see --background / --foreground: hand them\n// concrete colors, tracked off the app's own light/dark class.\nconst dark = useIsDarkTheme();\nconst surface = dark\n  ? { background: "#0b1220", color: "#e5e7eb" }\n  : { background: "#f8fafc", color: "#1f2937" };\n\nconst srcDoc = \`<!doctype html><html>...\n  <body style="background:\${surface.background};color:\${surface.color}">\n    <span>\${escapeHtmlAttr(userValue)}</span>\n  </body>\n...</html>\`;\n\n<iframe srcDoc={srcDoc} sandbox="allow-scripts" title="Preview" />`}
        />
      </div>
    </Section>
  );
}

function StepperSection() {
  return (
    <Section
      id="stepper"
      title="Stepper"
      description="Horizontal progress indicator for multi-step wizards (e.g. the guided agent-registration flow). Wraps via flex-wrap so labels stack under their circle instead of overflowing on a narrow phone. Step index and any sensitive step data (a one-shot secret, say) should live in component state, not the URL — a reload can't recover a secret that was shown exactly once anyway."
    >
      <div className="space-y-4 rounded-md border bg-card p-4">
        <Stepper
          steps={[
            { label: "Pick location" },
            { label: "Mint token" },
            { label: "Run the agent" },
            { label: "Wait for connection" },
          ]}
          current={2}
        />
      </div>
      <CodeSnippet
        code={`import { Stepper } from "@/components/ui/stepper";
import {
  PagingCoverageCell,
  EmailOnlyBadge,
} from "@/components/notifications/member-coverage";\n\n<Stepper\n  steps={[{ label: "Pick location" }, { label: "Mint token" }, { label: "Run the agent" }, { label: "Wait for connection" }]}\n  current={step}\n/>`}
      />
    </Section>
  );
}

// Sample regions for the region outage banner: one offline since 13:41 UTC
// today, one online.
const DESIGN_REFERENCE_REGIONS: RegionDefinition[] = [
  { slug: "paris", emoji: "🇫🇷", name: "Paris", status: "online" },
  {
    slug: "lauterbourg",
    emoji: "🇫🇷",
    name: "Lauterbourg",
    status: "offline",
    offlineSince: `${new Date().toISOString().slice(0, 10)}T13:41:00Z`,
  },
];

function FeedbackSection() {
  const { org } = Route.useParams();

  return (
    <Section
      id="feedback"
      title="Feedback"
      description="Inline alerts, dialogs, tooltips, popovers, and toasts. Each is rendered live — open every one to verify behavior in both themes."
    >
      <div className="space-y-4">
        <h3 className="text-sm font-medium">Alert</h3>
        <ExampleRow
          preview={
            <div className="flex w-full max-w-md flex-col gap-2">
              <Alert>
                <Info />
                <AlertTitle>Default</AlertTitle>
                <AlertDescription>
                  Neutral, informational message.
                </AlertDescription>
              </Alert>
              <Alert variant="success">
                <CheckCircle2 />
                <AlertTitle>Success</AlertTitle>
                <AlertDescription>
                  The action completed successfully.
                </AlertDescription>
              </Alert>
              <Alert variant="warning">
                <AlertTriangle />
                <AlertTitle>Warning</AlertTitle>
                <AlertDescription>
                  Something is degraded but still functional.
                </AlertDescription>
              </Alert>
              <Alert variant="destructive">
                <AlertCircle />
                <AlertTitle>Destructive</AlertTitle>
                <AlertDescription>
                  An error occurred. Action failed.
                </AlertDescription>
              </Alert>
            </div>
          }
          importLine={`import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";`}
        />

        <h3 className="text-sm font-medium">Over-limit banner</h3>
        <p className="text-sm text-muted-foreground">
          An org-level entitlement breach that is silently costing the customer
          something — here, check executions dropped by the per-minute rate
          gate. It is an amber{" "}
          <code className="rounded bg-muted px-1 py-0.5 text-xs">warning</code>{" "}
          Alert, never destructive: nothing is permanently lost and the remedy
          is the customer&apos;s to choose. It renders nothing when the org is
          inside its cap, so a page can mount it unconditionally.
        </p>
        <ExampleRow
          preview={
            <div className="w-full max-w-md">
              <CheckRateLimitBanner
                org={org}
                checksPerMinute={{ demand: 240, limit: 120, skippedToday: 613 }}
                showUsageLink
              />
            </div>
          }
          importLine={`import { CheckRateLimitBanner } from "@/components/shared/check-rate-limit-banner";`}
        />

        <h3 className="text-sm font-medium">Stale-publication banner</h3>
        <p className="text-sm text-muted-foreground">
          A public claim that has outlived the fact behind it — a status-page
          incident still open while every check it is linked to has recovered.
          The same amber{" "}
          <code className="rounded bg-muted px-1 py-0.5 text-xs">warning</code>{" "}
          Alert: nothing is broken, the remedy is one click on the entry, and it
          renders nothing when every page is clean. It is mounted on the checks
          list (where an operator lands when the wallboard goes amber) and on
          the status page&apos;s own detail route.
        </p>
        <ExampleRow
          preview={
            <div className="w-full max-w-md">
              <StalePublicationsBanner
                org={org}
                stale={[
                  {
                    page: {
                      uid: "11111111-1111-1111-1111-111111111111",
                      name: "Public status",
                      slug: "public",
                      visibility: "public",
                      isDefault: true,
                      enabled: true,
                    } as never,
                    publication: {
                      uid: "22222222-2222-2222-2222-222222222222",
                      statusPageUid: "11111111-1111-1111-1111-111111111111",
                      incidentUid: "33333333-3333-3333-3333-333333333333",
                      title: "Some services are experiencing issues",
                      state: "identified",
                      autoCreated: false,
                      humanTouched: false,
                      publishedAt: "2026-08-23T12:17:51Z",
                      createdAt: "2026-08-23T12:17:51Z",
                      updatedAt: "2026-08-23T12:18:21Z",
                      stale: true,
                    },
                  },
                ]}
              />
            </div>
          }
          importLine={`import { StalePublicationsBanner } from "@/components/shared/stale-publications-banner";`}
        />

        <h3 className="text-sm font-medium">Notice with two actions</h3>
        <p className="text-sm text-muted-foreground">
          A default (informational) Alert that explains a state and offers its
          two ways out, side by side, as small outline buttons, with a link
          that narrows the page to what it is about. Here, the first-boot
          sample checks (spec 2026-12-16-22): &ldquo;Remove the samples&rdquo; opens
          the bulk delete without the typed count, &ldquo;Keep them&rdquo; acts at
          once since nothing is lost. A paused sample is never red: it reads
          &ldquo;Could not run here&rdquo; in an outline badge, and every sample row
          carries the secondary &ldquo;Sample&rdquo; badge.
        </p>
        <ExampleRow
          preview={
            <div className="flex w-full max-w-md flex-col gap-2" data-testid="design-ref-samples-notice">
              <SamplesNotice
                count={11}
                paused={2}
                filterActive={false}
                canManage
                onToggleFilter={() => {}}
                onRemove={() => {}}
                onKeep={() => {}}
              />
              <div className="flex flex-wrap gap-2">
                <SampleBadge />
                <CouldNotRunBadge />
              </div>
            </div>
          }
          importLine={`import { CouldNotRunBadge, SampleBadge, SamplesNotice } from "@/components/checks/sample";`}
        />

        <h3 className="text-sm font-medium">Region outage banner</h3>
        <p className="text-sm text-muted-foreground">
          A SolidPing region the server holds as offline (spec 2026-09-25-03):
          jobs assigned and no live worker. On a check page it is{" "}
          <code className="rounded bg-muted px-1 py-0.5 text-xs">destructive</code>{" "}
          when every region of the check is offline (the check is not running
          at all, so its &ldquo;No data&rdquo; is our outage, not the target&apos;s) and an
          amber{" "}
          <code className="rounded bg-muted px-1 py-0.5 text-xs">warning</code>{" "}
          when some regions still run it. The checks list mounts the summary
          form, which names the checks that stopped. Both render nothing when
          no region is offline.
        </p>
        <ExampleRow
          preview={
            <div className="flex w-full max-w-md flex-col gap-2">
              <CheckRegionOutageBanner
                check={{ regions: ["lauterbourg"] }}
                regions={DESIGN_REFERENCE_REGIONS}
              />
              <CheckRegionOutageBanner
                check={{ regions: ["lauterbourg", "paris"] }}
                regions={DESIGN_REFERENCE_REGIONS}
              />
              <ChecksRegionOutageBanner
                org={org}
                checks={[
                  { uid: "11111111-1111-1111-1111-111111111111", name: "API", regions: ["lauterbourg"] },
                  { uid: "22222222-2222-2222-2222-222222222222", name: "Website", regions: ["lauterbourg", "paris"] },
                ]}
                regions={DESIGN_REFERENCE_REGIONS}
              />
            </div>
          }
          importLine={`import { CheckRegionOutageBanner, ChecksRegionOutageBanner } from "@/components/shared/region-outage-banner";`}
        />

        <h3 className="text-sm font-medium">Dependency warnings</h3>
        <p className="text-sm text-muted-foreground">
          A <em>soft</em> lint on a configuration that is legal but will behave
          in a way the numbers on screen do not suggest — here, a check whose
          confirmation window is shorter than the time its hard parent needs to
          notice the same outage. It used to be a stacked amber{" "}
          <code className="rounded bg-muted px-1 py-0.5 text-xs">warning</code>{" "}
          Alert per warning, mounted above the Dependencies card's row list —
          proportionate for one warning, but a check with five hard parents
          sharing the same lint produced five near-identical banners before the
          reader ever reached the row they described (spec 2026-09-10-02). Each
          warning is keyed by{" "}
          <code className="rounded bg-muted px-1 py-0.5 text-xs">
            dependencyUid
          </code>{" "}
          and belongs to exactly one row of the "Depends on" list, so it now
          renders <em>inline on that row</em>, right after the kind badge: a
          small amber{" "}
          <code className="rounded bg-muted px-1 py-0.5 text-xs">Info</code>{" "}
          glyph (same amber family as the old Alert, so the semantic colour is
          unchanged) that opens the explanation in a{" "}
          <code className="rounded bg-muted px-1 py-0.5 text-xs">Popover</code>{" "}
          on click or tap — not a hover-only{" "}
          <code className="rounded bg-muted px-1 py-0.5 text-xs">Tooltip</code>,
          since the explanation has to be reachable on touch too. A row with no
          warning renders no hint at all; there is no longer a card-level banner
          to mount unconditionally.
        </p>
        <ExampleRow
          preview={
            <div className="w-full">
              <DependencyRowList>
                <DependencyRow
                  interactive
                  identity={
                    <span className="font-medium hover:underline">
                      rabbitmq-aws
                    </span>
                  }
                  kind={<DependencyKindBadge kind="hard" />}
                  hint={
                    <DependencyWarningHint
                      warning={{
                        code: "CONFIRMATION_MARGIN_TOO_SHORT",
                        dependencyUid: "edge-1",
                        parentCheck: {
                          uid: "p1",
                          slug: "rabbitmq-aws",
                          name: "RabbitMQ (AWS)",
                        },
                        childConfirmationSeconds: 120,
                        recommendedConfirmationSeconds: 195,
                        message: "",
                      }}
                    />
                  }
                  description={
                    <DependencyRowText>shares the database</DependencyRowText>
                  }
                />
                {/* Negative control: a well-margined (or soft) parent gets no
                    hint at all — the glyph is per-row, not per-list. */}
                <DependencyRow
                  interactive
                  identity={
                    <span className="font-medium hover:underline">
                      cdn.edge
                    </span>
                  }
                  kind={<DependencyKindBadge kind="soft" />}
                  description={
                    <DependencyRowText>
                      informational only — paging still fires
                    </DependencyRowText>
                  }
                />
              </DependencyRowList>
            </div>
          }
          importLine={`import { DependencyWarningHint } from "@/components/checks/dependency-warnings";\nimport { DependencyRow, DependencyRowList } from "@/components/checks/dependency-row";\n\n<DependencyRowList>\n  <DependencyRow\n    kind={<DependencyKindBadge kind="hard" />}\n    hint={warning ? <DependencyWarningHint warning={warning} /> : null}\n    …\n  />\n</DependencyRowList>`}
        />

        <h3 className="text-sm font-medium">Quota meter (pending draft)</h3>
        <p className="text-sm text-muted-foreground">
          A quota bar on a page that <em>edits</em> what fills it. The saved
          figure is struck through and the draft figure follows an arrow, so the
          consequence of an unsaved change is legible before anything is written
          — a bar showing only the saved number turns such a page into a
          guessing game. Over the cap it goes amber, matching the over-limit
          banner it sits with; red is reserved for destructive states. An absent
          limit means unlimited: the figure stays, the bar goes away, because
          there is nothing to be a fraction of.
        </p>
        <ExampleRow
          preview={
            <div className="w-full max-w-md space-y-6">
              <CheckRateMeter saved={84} draft={84} limit={120} />
              <CheckRateMeter saved={240} draft={96} limit={120} />
              <CheckRateMeter saved={240} draft={240} limit={null} />
            </div>
          }
          importLine={`import { CheckRateMeter } from "@/components/shared/check-rate-meter";\n\n<CheckRateMeter saved={savedTotal} draft={draftTotal} limit={limit} />`}
        />

        <h3 className="text-sm font-medium">Tinted panel</h3>
        <p className="text-sm text-muted-foreground">
          A sub-surface that needs to read as visually distinct from the{" "}
          <code className="rounded bg-muted px-1 py-0.5 text-xs">bg-card</code>{" "}
          it sits on — never a bare border alone. Neutral content (e.g. the
          incident timeline entries) uses{" "}
          <code className="rounded bg-muted px-1 py-0.5 text-xs">
            bg-muted/30
          </code>
          ; content that IS the error (e.g. the incident detail failure
          snapshot) uses the destructive tint plus{" "}
          <code className="rounded bg-muted px-1 py-0.5 text-xs">
            text-destructive
          </code>{" "}
          on the error text itself, so it reads as &quot;this is the error&quot;
          at a glance. Tokens only, no raw hex, so both stay correct in dark
          mode.
        </p>
        <ExampleRow
          preview={
            <div className="flex w-full max-w-md flex-col gap-2">
              <div className="space-y-1 rounded-md border bg-muted/30 p-3 text-sm">
                <div className="text-xs text-muted-foreground">
                  Neutral (timeline entries)
                </div>
                <div>
                  Use for grouped detail that isn&apos;t itself an error.
                </div>
              </div>
              <div className="space-y-1 rounded-lg border border-destructive/30 bg-destructive/5 p-3 text-sm">
                <div className="text-xs text-muted-foreground">
                  Destructive (failure snapshot)
                </div>
                <div className="font-mono text-destructive">
                  connect ECONNREFUSED
                </div>
              </div>
            </div>
          }
          importLine={`// Neutral\n<div className="rounded-md border bg-muted/30 p-3">...</div>\n\n// Destructive (this IS the error)\n<div className="rounded-lg border border-destructive/30 bg-destructive/5 p-4">\n  <div className="font-mono text-destructive">{errorText}</div>\n</div>`}
        />

        <h3 className="text-sm font-medium">Dialog</h3>
        <ExampleRow
          preview={
            <Dialog>
              <DialogTrigger asChild>
                <Button variant="outline">Open dialog</Button>
              </DialogTrigger>
              <DialogContent>
                <DialogHeader>
                  <DialogTitle>Dialog title</DialogTitle>
                  <DialogDescription>
                    Modal content for non-destructive flows.
                  </DialogDescription>
                </DialogHeader>
                <p className="text-sm">
                  Use Dialog for inline forms, multi-step pickers, or any
                  cancelable flow that doesn&apos;t carry irreversible
                  consequences.
                </p>
                <DialogFooter>
                  <Button variant="outline">Cancel</Button>
                  <Button>Confirm</Button>
                </DialogFooter>
              </DialogContent>
            </Dialog>
          }
          importLine={`import {\n  Dialog,\n  DialogContent,\n  DialogDescription,\n  DialogFooter,\n  DialogHeader,\n  DialogTitle,\n  DialogTrigger,\n} from "@/components/ui/dialog";`}
        />

        <h3 className="text-sm font-medium">Alert dialog</h3>
        <ExampleRow
          preview={
            <AlertDialog>
              <AlertDialogTrigger asChild>
                <Button variant="destructive">
                  <Trash2 />
                  Delete
                </Button>
              </AlertDialogTrigger>
              <AlertDialogContent>
                <AlertDialogHeader>
                  <AlertDialogTitle>Are you sure?</AlertDialogTitle>
                  <AlertDialogDescription>
                    This action is permanent. Use AlertDialog (not Dialog) for
                    destructive confirmations.
                  </AlertDialogDescription>
                </AlertDialogHeader>
                <AlertDialogFooter>
                  <AlertDialogCancel>Cancel</AlertDialogCancel>
                  <AlertDialogAction variant="destructive">
                    Delete
                  </AlertDialogAction>
                </AlertDialogFooter>
              </AlertDialogContent>
            </AlertDialog>
          }
          importLine={`import {\n  AlertDialog,\n  AlertDialogAction,\n  AlertDialogCancel,\n  AlertDialogContent,\n  AlertDialogDescription,\n  AlertDialogFooter,\n  AlertDialogHeader,\n  AlertDialogTitle,\n  AlertDialogTrigger,\n} from "@/components/ui/alert-dialog";`}
        />

        <h3 className="text-sm font-medium">Danger zone + confirm-by-typing</h3>
        <ExampleRow
          preview={
            <DangerZone
              title="Danger zone"
              description="Irreversible actions live here, at the bottom of a settings page."
            >
              <ConfirmByTypingButton
                buttonLabel="Delete organization"
                title="Delete this organization?"
                description="Everything it owns stops working. This cannot be undone."
                inputLabel="Type acme to confirm"
                confirmValue="acme"
                confirmLabel="Delete organization"
                onConfirm={() => {
                  toast.success("Confirmed");
                }}
              />
            </DangerZone>
          }
          importLine={`import {\n  ConfirmByTypingButton,\n  DangerZone,\n} from "@/components/shared/danger-zone";`}
        />

        <h3 className="text-sm font-medium">Toast (sonner)</h3>
        <p className="text-sm text-muted-foreground">
          Confirmation for an action the operator just took — never for
          information they have to keep. A toast keeps the neutral popover
          surface and carries its meaning in the{" "}
          <strong>icon color alone</strong> (
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            --status-ok
          </code>{" "}
          /{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            --status-warning
          </code>{" "}
          /{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            --status-error
          </code>
          ), so success and failure read apart at a glance without a saturated
          banner sliding over the UI. That mapping lives once in{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            components/ui/sonner.tsx
          </code>{" "}
          — call the typed helper and the color follows; never hand-color a
          toast at the call site.
        </p>
        <p className="text-sm text-muted-foreground">
          <strong>Always use a typed helper.</strong> A bare{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            toast("…")
          </code>{" "}
          has no type, and sonner gives an untyped toast no icon at all — it
          arrives as unlabelled text, and there is no setting that adds one,
          because the icon lookup is keyed on the type it's missing. A neutral,
          non-status message is{" "}
          <code className="mx-1 rounded bg-muted px-1 py-0.5 text-xs">
            toast.info()
          </code>
          , which carries the blue (i).
        </p>
        <ExampleRow
          preview={
            <div className="flex flex-wrap gap-2">
              <Button
                variant="outline"
                onClick={() =>
                  toast.info("Maintenance window starts in 10 minutes")
                }
              >
                Info toast
              </Button>
              <Button
                variant="outline"
                onClick={() => toast.success("Check enabled")}
              >
                Success toast
              </Button>
              <Button
                variant="outline"
                onClick={() => toast.warning("Check is flapping")}
              >
                Warning toast
              </Button>
              <Button
                variant="outline"
                onClick={() => toast.error("Something went wrong")}
              >
                Error toast
              </Button>
            </div>
          }
          importLine={`import { toast } from "sonner";\n\n// Typed helpers only — the icon and its color come from the type.\ntoast.success("Check enabled");\ntoast.warning("Check is flapping");\ntoast.error("Something went wrong");\ntoast.info("Maintenance window starts in 10 minutes");\n\n// Never a bare toast("…"): an untyped toast renders with no icon at\n// all, and sonner exposes no way to give it one.`}
        />

        <h3 className="text-sm font-medium">Tooltip</h3>
        <ExampleRow
          preview={
            <TooltipProvider>
              <Tooltip>
                <TooltipTrigger asChild>
                  <Button variant="outline">Hover me</Button>
                </TooltipTrigger>
                <TooltipContent>This is a tooltip.</TooltipContent>
              </Tooltip>
            </TooltipProvider>
          }
          importLine={`import {\n  Tooltip,\n  TooltipContent,\n  TooltipProvider,\n  TooltipTrigger,\n} from "@/components/ui/tooltip";`}
        />

        <h3 className="text-sm font-medium">Popover</h3>
        <ExampleRow
          preview={
            <Popover>
              <PopoverTrigger asChild>
                <Button variant="outline">Open popover</Button>
              </PopoverTrigger>
              <PopoverContent className="p-3">
                <p className="text-sm">
                  Popover content — useful for inline pickers and contextual
                  hints that need more space than a tooltip.
                </p>
              </PopoverContent>
            </Popover>
          }
          importLine={`import {\n  Popover,\n  PopoverContent,\n  PopoverTrigger,\n} from "@/components/ui/popover";`}
        />

        <h3 className="text-sm font-medium">Info popover next to a label</h3>
        <ExampleRow
          preview={
            <div className="flex items-center gap-1">
              <Label>Default language</Label>
              <Popover>
                <PopoverTrigger asChild>
                  <Button
                    type="button"
                    variant="ghost"
                    size="icon"
                    className="h-6 w-6 text-muted-foreground"
                    aria-label="About the default language"
                  >
                    <Info className="h-4 w-4" />
                  </Button>
                </PopoverTrigger>
                <PopoverContent className="w-64 p-3 text-sm">
                  A field explanation that must open on touch: use a popover,
                  never a hover-only tooltip.
                </PopoverContent>
              </Popover>
            </div>
          }
          importLine={`import {\n  Popover,\n  PopoverContent,\n  PopoverTrigger,\n} from "@/components/ui/popover";`}
        />

        <h3 className="text-sm font-medium">Dropdown menu</h3>
        <ExampleRow
          preview={
            <DropdownMenu>
              <DropdownMenuTrigger asChild>
                <Button variant="outline" size="icon" aria-label="Row actions">
                  <MoreVertical />
                </Button>
              </DropdownMenuTrigger>
              <DropdownMenuContent align="end">
                <DropdownMenuLabel>Actions</DropdownMenuLabel>
                <DropdownMenuSeparator />
                <DropdownMenuItem>
                  <Eye />
                  View
                </DropdownMenuItem>
                <DropdownMenuItem>
                  <Pencil />
                  Edit
                </DropdownMenuItem>
                <DropdownMenuSeparator />
                <DropdownMenuItem className="text-destructive focus:text-destructive">
                  <Trash2 />
                  Delete
                </DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>
          }
          importLine={`import {\n  DropdownMenu,\n  DropdownMenuContent,\n  DropdownMenuItem,\n  DropdownMenuLabel,\n  DropdownMenuSeparator,\n  DropdownMenuTrigger,\n} from "@/components/ui/dropdown-menu";`}
        />

        <h3 className="text-sm font-medium">Error state (boundary fallback)</h3>
        <ExampleRow
          preview={
            <ErrorFallbackCard
              error={
                new Error(
                  "Example failure — shown inside a collapsible details block",
                )
              }
              onRetry={() => toast.info("Retry clicked")}
            />
          }
          importLine={`import { ErrorFallbackCard, RouteErrorFallback } from "@/components/shared/error-boundary";\n// RouteErrorFallback is already wired as the router's defaultErrorComponent\n// (main.tsx): route errors render this card inside the layout, keeping the\n// sidebar usable. Reuse ErrorFallbackCard for any custom error surface.`}
        />
      </div>
    </Section>
  );
}

function BrandSection() {
  return (
    <Section
      id="brand"
      title="Brand"
      description="The SolidPing mark, plus the brand-color tokens reserved for chrome (logo tile, header strips, marketing accents). Brand color is never used as an interactive affordance in the operator UI — the rule that keeps brand-pink from competing with destructive / status-error reds."
    >
      <p className="text-sm" data-testid="brand-color-rule">
        <strong>Blue is the product color; crimson is the logo only.</strong>{" "}
        Every action, link, focus ring and “on” state is electric blue
        (--primary, and --primary-fill for solid fills), and the logo stays crimson because it is
        the single warm accent in an otherwise blue UI.
      </p>
      <div className="space-y-2">
        <h3 className="text-sm font-medium">Logo sizes</h3>
        <div className="flex flex-wrap items-end gap-6">
          {[16, 24, 32, 48, 64, 96].map((size) => (
            <div key={size} className="flex flex-col items-center gap-2">
              <Logo size={size} />
              <span className="text-xs text-muted-foreground">{size}px</span>
            </div>
          ))}
        </div>
      </div>
      <div className="space-y-2">
        <h3 className="text-sm font-medium">Wordmark variant</h3>
        <Logo size={32} variant="wordmark" />
      </div>
      <div className="space-y-2">
        <h3 className="text-sm font-medium">
          Brand swatches (kept distinct from primary / destructive /
          status-error)
        </h3>
        <div className="grid gap-3 sm:grid-cols-3">
          <Swatch
            varName="--brand"
            label="brand"
            description="Logo tile, header strips, marketing CTAs"
          />
          <Swatch
            varName="--brand-foreground"
            label="brand-foreground"
            description="Text on brand-colored chrome"
          />
          <Swatch
            varName="--brand-muted"
            label="brand-muted"
            description="Soft brand wash for header strips"
          />
        </div>
      </div>
    </Section>
  );
}

// CHECK_TYPE_FAMILY_TABLE documents the family → tone grouping for the
// design-reference page. It is display-only prose (kept in sync with
// CHECK_TYPE_IDENTITY by eye, same as the spec's own table) — the canonical,
// enforced source is CHECK_TYPE_IDENTITY in check-type-identity.tsx, guarded
// by check-type-identity.test.ts.
const CHECK_TYPE_FAMILY_TABLE: {
  family: string;
  types: string;
  tone: string;
}[] = [
  {
    family: "Web",
    types: "http/https, websocket, browser, crawl, health",
    tone: "blue (shipped)",
  },
  {
    family: "Raw network",
    types: "tcp, udp, ntp, snmp",
    tone: "cyan (shipped)",
  },
  { family: "Naming", types: "dns, domain, dnsbl", tone: "amber (shipped)" },
  { family: "Reachability", types: "icmp/ping", tone: "purple (shipped)" },
  { family: "Certificates", types: "ssl/tls", tone: "emerald (shipped)" },
  { family: "Remote access", types: "ssh, sftp, ftp, rdp", tone: "teal" },
  { family: "Mail", types: "smtp, pop3, imap, email", tone: "rose" },
  {
    family: "Databases",
    types: "postgresql, mysql, mssql, oracle, clickhouse, redis, mongodb",
    tone: "indigo",
  },
  {
    family: "Messaging/RPC",
    types: "grpc, kafka, mqtt, rabbitmq",
    tone: "fuchsia",
  },
  { family: "Game", types: "a2s, minecraft", tone: "lime" },
  {
    family: "Infra",
    types: "docker, systemd, host, prometheus, freebox_line, kubernetes, private-location",
    tone: "sky",
  },
  {
    family: "Scripted/synthetic",
    types: "js, sleep, heartbeat, sip",
    tone: "slate",
  },
];

const CHECK_TYPE_BADGE_SAMPLES = [
  "http",
  "tcp",
  "dns",
  "icmp",
  "ssl",
  "ssh",
  "smtp",
  "postgresql",
  "grpc",
  "minecraft",
  "docker",
  "heartbeat",
];

function CheckTypeIdentitySection() {
  return (
    <Section
      id="check-type-badge"
      title="Check type identity"
      description="The one canonical visual identity for a check type — label, tint, and icon — sourced from CHECK_TYPE_IDENTITY (check-type-identity.tsx) and used everywhere a check type is rendered: the checks list chip, the check detail page, and the new-check type picker. Keyed by the raw backend type string; a drift-guard test fails the build if a check type or docs-anchor entry ships without a registry entry."
    >
      <div className="space-y-2">
        <h3 className="text-sm font-medium">CheckTypeBadge — the 10px chip</h3>
        <p className="text-xs text-muted-foreground">
          Uppercase mono at 10px so a column of them aligns like a fixed-width
          key, one tinted family per type. Text-first, deliberately no icon
          inside the chip — at this size an abstract glyph is noise and the
          acronym is the signal. An unrecognized type falls back to the plain
          outline badge with its raw name, rather than inventing a new color.
        </p>
        <ExampleRow
          preview={
            <div className="flex flex-wrap items-center gap-2">
              {CHECK_TYPE_BADGE_SAMPLES.map((type) => (
                <CheckTypeBadge key={type} type={type} />
              ))}
              <CheckTypeBadge type="custom" />
            </div>
          }
          importLine={`import { CheckTypeBadge } from "@/components/shared/check-type-identity";\n\n<CheckTypeBadge type={check.type} />\n\n// Tone comes from the registry; an unknown type renders the plain\n// outline badge with its raw name — never a guessed color.`}
        />
      </div>

      <div className="space-y-2">
        <h3 className="text-sm font-medium">
          CheckTypeIcon and CheckTypeTile — leading glyph
        </h3>
        <p className="text-xs text-muted-foreground">
          A leading icon tinted to the same tone, for surfaces with room for one
          — the new-check type picker rows and the configuration card. The
          check detail header opens with <code>CheckTypeTile</code>, the same
          icon boxed at the page-header tile size. Never inside the 10px badge
          itself. Lucide today; the slot accepts any component rendering <code>currentColor</code> on a square viewBox, so
          an internally designed icon set can replace entries in the registry
          later with no call-site changes.
        </p>
        <ExampleRow
          preview={
            <div className="flex flex-wrap items-center gap-3">
              {CHECK_TYPE_BADGE_SAMPLES.slice(0, 6).map((type) => (
                <span key={type} className="inline-flex items-center gap-1.5">
                  <CheckTypeIcon type={type} />
                  <CheckTypeBadge type={type} />
                </span>
              ))}
              {CHECK_TYPE_BADGE_SAMPLES.slice(0, 6).map((type) => (
                <CheckTypeTile key={`tile-${type}`} type={type} />
              ))}
              <CheckTypeTile type="custom" />
            </div>
          }
          importLine={`import { CheckTypeIcon, CheckTypeTile, CheckTypeBadge } from "@/components/shared/check-type-identity";\n\n<span className="inline-flex items-center gap-1.5">\n  <CheckTypeIcon type={check.type} />\n  <CheckTypeBadge type={check.type} />\n</span>\n\n// Check detail header\n<CheckTypeTile type={check.type} />`}
        />
      </div>

      <div className="space-y-2">
        <h3 className="text-sm font-medium">Family → tone table</h3>
        <p className="text-xs text-muted-foreground">
          40 distinguishable hues don't exist, so tones are assigned per family.
          The five marked "shipped" are the original protocol-badge tints and
          must never change color — they're in users' muscle memory. Every other
          family gets its own hue, none colliding with the status colors
          (green=ok / red=down stay reserved).
        </p>
        <div className="overflow-x-auto rounded-md border">
          <table className="w-full text-left text-sm">
            <thead className="bg-muted/30 text-xs text-muted-foreground">
              <tr>
                <th className="px-3 py-2 font-medium">Family</th>
                <th className="px-3 py-2 font-medium">Types</th>
                <th className="px-3 py-2 font-medium">Tone</th>
              </tr>
            </thead>
            <tbody className="divide-y">
              {CHECK_TYPE_FAMILY_TABLE.map((row) => (
                <tr key={row.family}>
                  <td className="px-3 py-2 font-medium">{row.family}</td>
                  <td className="px-3 py-2 font-mono text-xs">{row.types}</td>
                  <td className="px-3 py-2">{row.tone}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </div>

      <div className="space-y-2">
        <h3 className="text-sm font-medium">Accessibility</h3>
        <p className="text-xs text-muted-foreground">
          Same rule as every other tinted badge in this app: the tint and the
          icon are decoration layered on the label, never the only signal. The
          text label always spells the check type out —{" "}
          <code>CheckTypeBadge</code> renders it even for a type with no
          registry entry, and the icon is marked <code>aria-hidden</code>.
        </p>
      </div>
    </Section>
  );
}

const EVENT_TONE_SAMPLES: { type: string; label: string }[] = [
  { type: "incident.created", label: "Incident Opened" },
  { type: "incident.resolved", label: "Incident Resolved" },
  { type: "incident.acknowledged", label: "Incident Acknowledged" },
  { type: "check.updated", label: "Check Updated" },
  { type: "org.activation.signup_completed", label: "Signup Completed" },
  { type: "something.unmapped", label: "Unmapped" },
];

// EVENT_BADGE_SAMPLES demonstrates the canonical per-event-type registry
// (EVENT_TYPE_REGISTRY in event-display.tsx) — the emoji+tone pairing that is
// binding across dash0 AND the backend chat integrations (msteamsbot.go,
// Telegram, Slack). The last two rows are deliberately NOT in the registry,
// to show the family fallback still renders a sane badge.
const EVENT_BADGE_SAMPLES: { type: string; label: string }[] = [
  { type: "incident.created", label: "Incident Created" },
  { type: "incident.reopened", label: "Incident Reopened" },
  { type: "incident.escalated", label: "Incident Escalated" },
  { type: "incident.escalation_failed", label: "Escalation Failed" },
  { type: "incident.resolved", label: "Incident Resolved" },
  { type: "incident.acknowledged", label: "Incident Acknowledged" },
  { type: "incident.unacknowledged", label: "Incident Unacknowledged" },
  { type: "incident.snoozed", label: "Incident Snoozed" },
  { type: "check.updated", label: "Check Updated" },
  { type: "something.unmapped", label: "Unmapped" },
];

// EVENT_LABEL_SAMPLES mixes loud, colored and quiet rows so the catalog shows
// what EventTypeLabel is for: routine rows recede, incidents stand out.
const EVENT_LABEL_SAMPLES: { type: string; label: string }[] = [
  { type: "incident.escalated", label: "Incident Escalated" },
  { type: "incident.created", label: "Incident Created" },
  { type: "incident.resolved", label: "Incident Resolved" },
  { type: "incident.acknowledged", label: "Incident Acknowledged" },
  { type: "auth.login_succeeded", label: "Sign-in Succeeded" },
  { type: "auth.token_misuse", label: "Token Misuse" },
  { type: "auth.impersonation_started", label: "Impersonation Started" },
  { type: "check.updated", label: "Check Updated" },
];

// designReferenceEventT is a stand-in for the real `t` from
// useTranslation("events") — this page is a static catalog, not localized —
// resolving `types.<eventType>` from the sample labels above and otherwise
// behaving like i18next's own `defaultValue` fallback.
function designReferenceEventT(
  key: string,
  options?: Record<string, unknown>,
): string {
  const sample = EVENT_BADGE_SAMPLES.find((s) => key === `types.${s.type}`);
  if (sample) return sample.label;
  const fallback = options?.defaultValue;
  return typeof fallback === "string" ? fallback : key;
}

// designReferenceFlappingT is a stand-in for the real `t` from
// useTranslation("incidents") — this page is a static catalog, not
// localized — reproducing the two keys FlappingBadge needs
// (locales/en/incidents.json: "flapping", "flappingHint").
function designReferenceFlappingT(
  key: string,
  options?: Record<string, unknown>,
): string {
  const count = typeof options?.count === "number" ? options.count : 0;
  if (key === "flapping") return `flapping ×${count}`;
  if (key === "flappingHint") {
    return `Opened at flap level ${count} — adaptive recovery escalated the required stability before this incident's auto-resolve.`;
  }
  return key;
}

function EventToneSection() {
  return (
    <Section
      id="event-tone"
      title="Event tone badge"
      description="The badge used for one row of an audit log, tinted by what KIND of thing happened so a long log can be triaged by color before it is read: failure and escalation red, recovery emerald, operator acknowledgement amber, configuration blue, onboarding milestones violet. Get the classes from getEventTone(eventType) rather than hand-picking a tint — that keeps every surface showing the same event agreeing on its color. Same rule as the protocol badge: the tint is decoration layered on the translated label, never the only signal, and an unmapped type falls back to the plain outline badge instead of inventing a seventh color."
    >
      <div className="space-y-2">
        <h3 className="text-sm font-medium">Tone families</h3>
        <ExampleRow
          preview={
            <div className="flex flex-wrap items-center gap-2">
              {EVENT_TONE_SAMPLES.map((sample) => (
                <Badge
                  key={sample.type}
                  variant="outline"
                  className={cn(
                    "gap-1.5 text-xs font-medium",
                    getEventTone(sample.type),
                  )}
                >
                  {sample.label}
                </Badge>
              ))}
            </div>
          }
          importLine={`import { getEventLabel, getEventTone } from "@/components/dashboard/event-display";\n\n<Badge\n  variant="outline"\n  className={cn("gap-1.5 text-xs font-medium", getEventTone(event.eventType))}\n>\n  {getEventLabel(event.eventType, t)}\n</Badge>\n\n// Pair it with a relative timestamp rather than a full locale string —\n// DurationAgo (non-ticking) is the right one for a historical log:\n//   <span title={new Date(event.createdAt).toLocaleString()}>\n//     <DurationAgo since={event.createdAt} />\n//   </span>`}
        />
      </div>
      <div className="space-y-2">
        <h3 className="text-sm font-medium">
          Per-event-type badge (emoji + label + tone)
        </h3>
        <p className="text-xs text-muted-foreground">
          <code>EventTypeBadge</code> is the canonical rendering of "which event
          was this" — used in notification lists (incident detail, notification
          detail), the events page, the dashboard feed, and the incident
          timeline. It layers a per-type emoji (from the EVENT_TYPE_REGISTRY map
          in event-display.tsx) on top of the same tone + label as above; a type
          with no registry entry (last two rows) still renders a plain badge via
          the family fallback. The emoji pairing is binding product-wide —
          msteamsbot.go, Telegram, and Slack are kept aligned to the same emoji
          per event type.
        </p>
        <ExampleRow
          preview={
            <div className="flex flex-wrap items-center gap-2">
              {EVENT_BADGE_SAMPLES.map((sample) => (
                <EventTypeBadge
                  key={sample.type}
                  eventType={sample.type}
                  t={asTranslateFn(designReferenceEventT)}
                />
              ))}
            </div>
          }
          importLine={`import { EventTypeBadge } from "@/components/dashboard/event-display";\n\n<EventTypeBadge eventType={row.eventType} t={t} />`}
        />
      </div>
      <div className="space-y-2">
        <h3 className="text-sm font-medium">
          Event label for dense logs (icon + text, no pill)
        </h3>
        <p className="text-xs text-muted-foreground">
          <code>EventTypeLabel</code> is used on the events page, where a column
          of pills is too loud. Only incident and security events get a colored
          icon; routine events (sign-in, config changes) are muted.{" "}
          The few that need action (escalations, token misuse) get a bold
          label. In a table, <code>getEventRowStripe</code> adds a stripe on
          the row's leading edge: red for those, green for recoveries.
        </p>
        <ExampleRow
          preview={
            <div className="flex flex-col gap-2">
              {EVENT_LABEL_SAMPLES.map((sample) => (
                <EventTypeLabel
                  key={sample.type}
                  eventType={sample.type}
                  t={asTranslateFn(designReferenceEventT)}
                />
              ))}
            </div>
          }
          importLine={`import { EventTypeLabel, getEventRowStripe } from "@/components/dashboard/event-display";\n\n<TableCell className={cn(getEventRowStripe(row.eventType))}>…</TableCell>\n<TableCell>\n  <EventTypeLabel eventType={row.eventType} t={t} />\n</TableCell>`}
        />
      </div>
    </Section>
  );
}

// EVENT_LOG_TABLE_STRINGS backs designReferenceEventLogT below with the
// events.json keys EventLogTable reads beyond `types.<type>` (which
// designReferenceEventT already covers): table headers, related-link text,
// actor-type words, and the activation-milestone description shown when an
// org.activation.* row carries no channel name.
const EVENT_LOG_TABLE_STRINGS: Record<string, string> = {
  "table.time": "Time",
  "table.event": "Event",
  "table.actor": "Actor",
  "table.related": "Related",
  "links.check": "Check",
  "links.incident": "Incident",
  "actorTypes.user": "user",
  "actorTypes.system": "system",
  "descriptions.org.activation.first_notification_configured":
    "You have set up your first notification channel.",
};

function designReferenceEventLogT(
  key: string,
  options?: Record<string, unknown>,
): string {
  return EVENT_LOG_TABLE_STRINGS[key] ?? designReferenceEventT(key, options);
}

// EVENT_LOG_TABLE_SAMPLES exercises every column: a loud incident row linked
// to a check, a quiet configuration row with a named actor, and an
// activation milestone with neither a check/incident link nor an actor name
// — which is exactly when its description line takes over (see
// getActivationDetail in event-log-table.tsx).
const EVENT_LOG_TABLE_SAMPLES: Event[] = [
  {
    uid: "sample-incident-created",
    eventType: "incident.created",
    actorType: "system",
    checkUid: "sample-check-uid",
    payload: { check_name: "Payments API" },
    createdAt: new Date(Date.now() - 5 * 60_000).toISOString(),
  },
  {
    uid: "sample-check-updated",
    eventType: "check.updated",
    actorType: "user",
    actorName: "Alice",
    checkUid: "sample-check-uid",
    payload: { check_name: "Payments API" },
    createdAt: new Date(Date.now() - 3 * 3600_000).toISOString(),
  },
  {
    uid: "sample-activation",
    eventType: "org.activation.first_notification_configured",
    actorType: "system",
    createdAt: new Date(Date.now() - 26 * 3600_000).toISOString(),
  },
];

function EventLogTableSection() {
  const { org } = Route.useParams();

  return (
    <Section
      id="event-log-table"
      title="Event log table"
      description={`The ONE rendering of an events table (spec 2026-09-25-32), shared by the Events page and the dashboard's Recent activity card so the two can't drift apart again. variant="standalone" (default) is its own bordered/shadowed surface — used as-is on the Events page. variant="embedded" drops that border (the parent Card already draws one) and hides the Actor column below the md breakpoint, so the card never gets wider than its siblings on a laptop screen — the column is hidden responsively, never dropped.`}
    >
      <div className="space-y-2">
        <h3 className="text-sm font-medium">Standalone (Events page)</h3>
        <ExampleRow
          preview={
            <EventLogTable
              org={org}
              events={EVENT_LOG_TABLE_SAMPLES}
              t={asTranslateFn(designReferenceEventLogT)}
            />
          }
          importLine={`import { EventLogTable } from "@/components/dashboard/event-log-table";\n\n<EventLogTable org={org} events={events} t={t} />`}
        />
      </div>
    </Section>
  );
}

function LiveDotSection() {
  return (
    <Section
      id="live-dot"
      title="Live & pulse dots"
      description="Bare status dots for list rows, where a full StatusDot with its label is too heavy. The pulsing variant marks a condition that is live RIGHT NOW (an active incident) — reserve the animation for that, because a page where several things pulse reads as noise and nothing draws the eye. Everything settled uses the static dot. For a labelled dot with an enabled/disabled state, use StatusDot instead."
    >
      <div className="space-y-2">
        <h3 className="text-sm font-medium">Pulsing (active incident)</h3>
        <ExampleRow
          preview={
            <div className="flex items-center gap-6">
              <span className="relative flex h-3 w-3" title="Active">
                <span className="animate-ping absolute inline-flex h-full w-full rounded-full bg-destructive opacity-75" />
                <span className="relative inline-flex h-3 w-3 rounded-full bg-destructive" />
              </span>
              <span className="text-muted-foreground text-xs">
                destructive · animate-ping
              </span>
            </div>
          }
          importLine={`// Two stacked spans: the ping expands and fades, the solid dot stays put.\n// The wrapper carries the tooltip so the animation never eats the hover.\n<span className="relative flex h-3 w-3" title={t("active")}>\n  <span className="animate-ping absolute inline-flex h-full w-full rounded-full bg-destructive opacity-75" />\n  <span className="relative inline-flex h-3 w-3 rounded-full bg-destructive" />\n</span>`}
        />
      </div>

      <div className="space-y-2">
        <h3 className="text-sm font-medium">Static (settled state)</h3>
        <ExampleRow
          preview={
            <div className="flex items-center gap-6">
              <span
                className="flex h-2.5 w-2.5 rounded-full bg-emerald-500"
                title="Resolved"
              />
              <span className="text-muted-foreground text-xs">
                emerald · no animation
              </span>
            </div>
          }
          importLine={`<span className="flex h-2.5 w-2.5 rounded-full bg-emerald-500" title={t("resolved")} />`}
        />
      </div>

      <div className="space-y-2">
        <h3 className="text-sm font-medium">
          radar-ping utility (heartbeat halo)
        </h3>
        <ExampleRow
          preview={
            <div className="flex items-center gap-6">
              <span className="radar-ping flex h-2.5 w-2.5 rounded-full bg-emerald-500" />
              <span className="text-muted-foreground text-xs">
                box-shadow halo · 2.5s loop
              </span>
            </div>
          }
          importLine={`// Defined in index.css (@utility radar-ping + @keyframes radar-pulse).\n// Unlike animate-ping this needs no second element — the halo is a\n// box-shadow on the dot itself, so it drops into a flex row cleanly.\n<span className="radar-ping flex h-2.5 w-2.5 rounded-full bg-emerald-500" />`}
        />
      </div>
    </Section>
  );
}

function ListSurfaceSection() {
  return (
    <Section
      id="list-surface"
      title="List surface"
      description="How an index page wraps its table: a card-elevated surface with the header tinted a step down from the rows, and a hover tint that makes the whole row read as one click target. Row titles are the only thing that underlines on hover — everything else in the row stays quiet so the eye lands on the name. Pair with the empty state below; a list that renders nothing must say so rather than showing an empty frame."
    >
      <div className="space-y-2">
        <h3 className="text-sm font-medium">Card-wrapped table</h3>
        <ExampleRow
          preview={
            <div className="w-full overflow-hidden rounded-xl border bg-card shadow-card">
              <Table>
                <TableHeader className="bg-muted/30">
                  <TableRow>
                    <TableHead>Name</TableHead>
                    <TableHead>Type</TableHead>
                    <TableHead className="w-[100px] text-right">
                      Interval
                    </TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {[
                    { name: "api.example.com", type: "http" },
                    { name: "db.internal", type: "tcp" },
                  ].map((row) => (
                    <TableRow
                      key={row.name}
                      className="transition-colors hover:bg-muted/40"
                    >
                      <TableCell>
                        <span className="font-medium text-foreground transition-colors hover:text-primary hover:underline">
                          {row.name}
                        </span>
                      </TableCell>
                      <TableCell>
                        <CheckTypeBadge type={row.type} />
                      </TableCell>
                      <TableCell className="text-right font-mono text-xs text-muted-foreground">
                        60s
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </div>
          }
          importLine={`// The card wrapper owns the radius + shadow; overflow-hidden keeps the\n// table's own corners inside it.\n<div className="rounded-xl border bg-card shadow-card overflow-hidden">\n  <Table>\n    <TableHeader className="bg-muted/30">…</TableHeader>\n    <TableBody>\n      <TableRow className="hover:bg-muted/40 transition-colors">\n        <TableCell>\n          <Link className="font-medium text-foreground hover:text-primary hover:underline transition-colors">\n            {check.name}\n          </Link>\n        </TableCell>\n      </TableRow>\n    </TableBody>\n  </Table>\n</div>`}
        />
      </div>

      <div className="space-y-2">
        <h3 className="text-sm font-medium">Empty state</h3>
        <p className="text-sm text-muted-foreground">
          The page's toolbar (search input, filters, Refresh — see{" "}
          <a href="#button-placement" className="text-primary hover:underline">
            Button placement
          </a>
          ) stays rendered above the empty state; only the table area swaps out,
          so the page doesn't jump. A truly empty list — zero rows, no filter
          applied — gets an icon, a title, and a one-line hint —{" "}
          <strong>no CTA button</strong>. The create action already lives once,
          in the page header (top right); repeating it inside the card would
          just duplicate it.
        </p>
        <ExampleRow
          preview={
            <div className="w-full space-y-3 rounded-xl border bg-card p-12 text-center shadow-card">
              <div className="mx-auto flex h-12 w-12 items-center justify-center rounded-full bg-muted">
                <Inbox className="h-6 w-6 text-muted-foreground" />
              </div>
              <p className="text-sm font-medium text-foreground">
                No checks yet
              </p>
              <p className="mx-auto max-w-sm text-xs text-muted-foreground">
                Create your first check to start monitoring.
              </p>
            </div>
          }
          importLine={`// Same card surface as the table it replaces, so the page doesn't jump.\n// Tint the icon circle when the emptiness is GOOD news (no open incidents):\n//   bg-emerald-500/10 text-emerald-600 dark:text-emerald-400\n// No CTA here — the create action already lives once, in the page header.\n<div className="rounded-xl border bg-card p-12 text-center shadow-card space-y-3">\n  <div className="mx-auto flex h-12 w-12 items-center justify-center rounded-full bg-muted">\n    <Inbox className="h-6 w-6 text-muted-foreground" />\n  </div>\n  <p className="font-medium text-sm text-foreground">No checks yet</p>\n  <p className="text-xs text-muted-foreground max-w-sm mx-auto">…</p>\n</div>`}
        />
      </div>

      <div className="space-y-2">
        <h3 className="text-sm font-medium">Empty state: no search matches</h3>
        <p className="text-sm text-muted-foreground">
          Rows exist, but the current search/filter hides all of them. Same card
          surface, a{" "}
          <code className="rounded bg-muted px-1 py-0.5 text-xs">Search</code>{" "}
          icon instead of the resource icon, title only —{" "}
          <strong>no CTA</strong> (the fix is to clear the filter, not to create
          a duplicate). Mirrors{" "}
          <code className="rounded bg-muted px-1 py-0.5 text-xs">
            escalation-policies.index.tsx
          </code>
          .
        </p>
        <ExampleRow
          preview={
            <div className="w-full space-y-3 rounded-xl border bg-card p-12 text-center shadow-card">
              <div className="mx-auto flex h-12 w-12 items-center justify-center rounded-full bg-muted">
                <Search className="h-6 w-6 text-muted-foreground" />
              </div>
              <p className="text-sm font-medium text-foreground">
                No checks match your search
              </p>
            </div>
          }
          importLine={`// Rows exist; the current filter just hides all of them — no CTA.\n<div className="rounded-xl border bg-card p-12 text-center shadow-card space-y-3">\n  <div className="mx-auto flex h-12 w-12 items-center justify-center rounded-full bg-muted">\n    <Search className="h-6 w-6 text-muted-foreground" />\n  </div>\n  <p className="font-medium text-sm text-foreground">No checks match your search</p>\n</div>`}
        />
      </div>

      <div className="space-y-2">
        <h3 className="text-sm font-medium">Row accents</h3>
        <ExampleRow
          preview={
            <div className="flex flex-wrap items-center gap-4">
              <span className="flex h-7 w-7 items-center justify-center rounded-lg bg-muted/60">
                <Inbox className="h-3.5 w-3.5 text-muted-foreground/70" />
              </span>
              <span className="flex h-6 w-6 shrink-0 items-center justify-center rounded-full bg-primary/10 text-[10px] font-bold text-primary">
                3
              </span>
              <span className="rounded bg-muted px-1.5 py-0.5 font-mono text-xs font-semibold text-muted-foreground">
                #42
              </span>
            </div>
          }
          importLine={`// Icon tile — a squircle behind a row-leading glyph\n<span className="flex h-7 w-7 items-center justify-center rounded-lg bg-muted/60" />\n\n// Ordinal pip — position in an ordered list (escalation steps, rotation order)\n<span className="flex h-6 w-6 shrink-0 items-center justify-center rounded-full bg-primary/10 text-[10px] font-bold text-primary" />\n\n// Mono ref chip — incident numbers, short ids\n<span className="font-mono text-xs font-semibold text-muted-foreground px-1.5 py-0.5 rounded bg-muted" />`}
        />
      </div>
    </Section>
  );
}

// A sample of what a check with discovery on suggests: one thing, one
// suggestion that depends on its source, and one already promoted.
const DESIGN_REF_SUGGESTIONS: DiscoveredCheck[] = [
  {
    uid: "dr-1",
    organizationUid: "org",
    jobUid: "",
    source: "container",
    groupKey: "web",
    groupLabel: "web",
    name: "web",
    slug: "web",
    type: "docker",
    config: { containerName: "web" },
    discoveredAt: "2026-12-19T00:00:00Z",
    state: "new",
    relation: "depends",
    sourceCheckUid: "src",
  },
  {
    uid: "dr-2",
    organizationUid: "org",
    jobUid: "",
    source: "container",
    groupKey: "web",
    groupLabel: "web",
    name: "web:8080",
    slug: "web-8080",
    type: "tcp",
    config: { host: "10.0.0.5", port: 8080 },
    discoveredAt: "2026-12-19T00:00:00Z",
    state: "promoted",
    promotedToCheckUid: "chk",
    relation: "autonomous",
    sourceCheckUid: "src",
  },
];

const DISCOVERY_TAB_STATES = ["new", "promoted", "gone", "dismissed"] as const;

function DiscoverySuggestionsSection() {
  const [tab, setTab] = useState<DiscoveredCheckState>("new");
  const [relations, setRelations] = useState<Record<string, DiscoveryRelation>>({});
  return (
    <Section
      id="discovery-suggestions"
      title="Discovery suggestions"
      description="The grouped table of suggested checks, shared by the page of a scan and the suggestions of a check (spec 2026-12-19-04). State tabs carry their count and wrap on a phone instead of scrolling. One card per thing, one row per suggested check; a row a check found carries its relation to the source: a small select while it is new (Depends on the source by default, Autonomous to skip the dependency), a badge once promoted. A row stacks under sm so the select and the actions stay reachable at 375px."
    >
      <ExampleRow
        preview={
          <DiscoveryStateTabs
            states={DISCOVERY_TAB_STATES}
            counts={{ new: 1, promoted: 1, gone: 0, dismissed: 2 }}
            value={tab}
            onValueChange={setTab}
          />
        }
        importLine={`import { DiscoveryStateTabs } from "@/components/discovery/discovered-groups";\n\n<DiscoveryStateTabs states={DISCOVERED_STATES} counts={counts} value={tab} onValueChange={setTab} />`}
      />
      <ExampleRow
        preview={
          <div className="w-full">
            <GroupCard
              group={groupChecks(DESIGN_REF_SUGGESTIONS)[0]}
              selected={{}}
              onToggleCheck={() => {}}
              onToggleGroup={() => {}}
              onDismissGroup={() => {}}
              onDismissCheck={() => {}}
              relations={relations}
              onRelationChange={(uid, relation) => setRelations((prev) => ({ ...prev, [uid]: relation }))}
            />
          </div>
        }
        importLine={`import { DiscoveredChecksPanel } from "@/components/discovery/discovered-checks-panel";\n\n// Selection, Promote selected (with the relations), Dismiss and Restore.\n<DiscoveredChecksPanel org={org} rows={rows} isLoading={isLoading} onChanged={refetch} emptyTitle={title} emptyDescription={description} />`}
      />
    </Section>
  );
}

function DependencyRowSection() {
  const importLine = `import {
  DependencyRowList,
  DependencyRow,
  DependencyRowText,
  DependencyEmptyRow,
  DependencyKindBadge,
} from "@/components/checks/dependency-row";

<DependencyRowList tone="muted">
  <DependencyRow
    interactive
    identity={<Link className="font-medium hover:underline">{parent.name}</Link>}
    kind={<DependencyKindBadge kind={edge.kind} />}
    description={<DependencyRowText>{edge.description}</DependencyRowText>}
  />
  {/* Empty lists say so INSIDE the container, never as a bare paragraph. */}
  <DependencyEmptyRow>No dependencies configured.</DependencyEmptyRow>
  {/* The add row is a dashed footer inside the same box, not a second one. */}
  <div className="border-dashed">
    <DependencyRow identity={<CheckPicker … />} kind={<Select … />} … />
  </div>
</DependencyRowList>`;
  return (
    <Section
      id="dependency-row"
      title="Dependency row"
      description="The canonical fix for a list of stacked, same-background items: one bordered container with divide-y rows, tinted a step off the panel behind it (bg-muted/60, dark:bg-white/[0.035] — strong enough to read as an inset panel on both themes, not just the divide-y hairlines a flatter bg-muted/30 left on dark), instead of N separately-outlined rounded-md boxes floating on the page background. Columns are fixed — identity · kind · description · actions — so the eye can scan down each one; below sm the grid collapses to a single column and the description wraps under the identity. An optional hint slot sits right after kind, for a small per-row glyph like the dependency confirmation-margin warning (see the Dependency warnings section above) — it belongs on the one row it concerns, not stacked above the whole list. Rows keep a min-h-10 (40px) touch target. Built for the check Dependencies card and the check form's Dependencies section; reuse it for any short list of relationships."
    >
      <div className="space-y-2">
        <h3 className="text-sm font-medium">Read-only rows (view surface)</h3>
        <ExampleRow
          preview={
            <div className="w-full">
              <DependencyRowList>
                <DependencyRow
                  interactive
                  identity={
                    <span className="font-medium hover:underline">
                      api.example.com
                    </span>
                  }
                  kind={<DependencyKindBadge kind="hard" />}
                  description={
                    <DependencyRowText>
                      shares the primary database
                    </DependencyRowText>
                  }
                />
                <DependencyRow
                  interactive
                  identity={
                    <span className="font-medium hover:underline">
                      cdn.edge
                    </span>
                  }
                  kind={<DependencyKindBadge kind="soft" />}
                  description={
                    <DependencyRowText>
                      informational only — paging still fires
                    </DependencyRowText>
                  }
                />
              </DependencyRowList>
            </div>
          }
          importLine={importLine}
        />
      </div>

      <div className="space-y-2">
        <h3 className="text-sm font-medium">Empty list</h3>
        <p className="text-sm text-muted-foreground">
          An empty list keeps the container and says so in a muted row inside
          it, so the section does not collapse into a bare sentence under a
          heading — and so the surface does not jump when the first row lands.
        </p>
        <ExampleRow
          preview={
            <div className="w-full">
              <DependencyRowList>
                <DependencyEmptyRow>
                  No dependencies configured. Use Edit to add a parent and start
                  cascading-incident rollup.
                </DependencyEmptyRow>
              </DependencyRowList>
            </div>
          }
          importLine={`<DependencyRowList>
  <DependencyEmptyRow>No dependencies configured…</DependencyEmptyRow>
</DependencyRowList>`}
        />
      </div>

      <div className="space-y-2">
        <h3 className="text-sm font-medium">
          Editable rows + add row (edit surface)
        </h3>
        <p className="text-sm text-muted-foreground">
          On an edit form the same row hosts controls instead of text, and the
          add row is a <strong>dashed footer inside the same container</strong>{" "}
          — not a second floating dashed box below it. Removal is the standard
          destructive trash icon.
        </p>
        <ExampleRow
          preview={
            <div className="w-full">
              <DependencyRowList tone="card">
                <DependencyRow
                  identity="api.example.com"
                  kind={
                    <div className="flex h-10 w-full items-center rounded-md border px-3 text-sm sm:w-28">
                      Hard
                    </div>
                  }
                  description={
                    <Input
                      className="h-10"
                      readOnly
                      value="shares the primary database"
                    />
                  }
                  actions={
                    <Button
                      size="icon"
                      variant="ghost"
                      className="h-10 w-10 text-destructive hover:text-destructive"
                      aria-label="Remove dependency"
                    >
                      <Trash2 className="h-3.5 w-3.5" />
                    </Button>
                  }
                />
                <div className="border-dashed">
                  <DependencyRow
                    identity={
                      <div className="flex h-10 items-center rounded-md border px-3 text-sm text-muted-foreground">
                        Pick a check…
                      </div>
                    }
                    kind={
                      <div className="flex h-10 w-full items-center rounded-md border px-3 text-sm sm:w-28">
                        Hard
                      </div>
                    }
                    description={
                      <Input
                        className="h-10"
                        readOnly
                        placeholder="Optional — what is the relationship?"
                      />
                    }
                    actions={
                      <Button size="sm" className="h-10">
                        Add dependency
                      </Button>
                    }
                  />
                </div>
              </DependencyRowList>
            </div>
          }
          importLine={`// The add row: a plain wrapper carrying border-dashed, so the
// container's own divide-y rule renders dashed above it.
<DependencyRowList tone="card">
  {parents.map((p) => <DependencyRow key={p.uid} … />)}
  <div className="border-dashed">
    <DependencyRow identity={<CheckPicker … />} actions={<Button>Add dependency</Button>} />
  </div>
</DependencyRowList>`}
        />
      </div>

      <div className="space-y-2">
        <h3 className="text-sm font-medium">Kind badge</h3>
        <p className="text-sm text-muted-foreground">
          A dot-pill, deliberately the same shape as the{" "}
          <code className="rounded bg-muted px-1 py-0.5 text-xs">
            customized
          </code>{" "}
          marker on{" "}
          <a
            href="#collapsible-section"
            className="text-primary hover:underline"
          >
            Collapsible section
          </a>
          , so a kind reads at a glance without shouting like a full Badge. Red
          = hard (a failure here suppresses paging downstream), blue = soft
          (informational).
        </p>
        <ExampleRow
          preview={
            <>
              <DependencyKindBadge kind="hard" />
              <DependencyKindBadge kind="soft" />
            </>
          }
          importLine={`import { DependencyKindBadge } from "@/components/checks/dependency-row";

<DependencyKindBadge kind="hard" />
<DependencyKindBadge kind="soft" />`}
        />
      </div>
    </Section>
  );
}

function CommentBubbleSection() {
  return (
    <Section
      id="comment-bubble"
      title="Comment bubble"
      description="Each incident comment renders through CommentBody: autolinked URLs, `inline code`, and fenced code blocks over React elements only — never dangerouslySetInnerHTML, since comments arrive from untrusted sources (dash0, Slack, Telegram, API). The bubble itself uses bg-muted (full opacity, not the /30 used elsewhere) so it visibly separates from the surrounding bg-card panel in both themes — muted sits a step lighter than card in dark mode and a step darker in light mode."
    >
      <ExampleRow
        preview={
          <ul className="w-full space-y-3">
            <li className="flex flex-col gap-1 rounded-md border bg-muted p-3">
              <div className="flex flex-wrap items-center gap-2">
                <span className="text-sm font-medium">Alice</span>
                <span className="text-xs text-muted-foreground">
                  2 minutes ago
                </span>
              </div>
              <CommentBody
                text={
                  "Seeing timeouts on the health check, see https://status.acme.com/incidents/42 for context.\n\nRepro:\n```\ncurl -I https://api.acme.com/health\n```\nLooks like `connect: connection refused` on the pod."
                }
              />
            </li>
          </ul>
        }
        importLine={`import { CommentBody } from "@/components/shared/comment-body";\n\n// The li owns the bubble surface — bg-muted (full opacity) against the\n// Card's bg-card, verified in both light and dark mode.\n<li className="rounded-md border bg-muted p-3">\n  <CommentBody text={comment.text} />\n</li>`}
      />
    </Section>
  );
}

function ElevationSection() {
  return (
    <Section
      id="elevation"
      title="Elevation, aurora & glass"
      description="Elevation is neutral and shallow: a surface reads from its hairline border first, the shadow only separates it from the page. Three levels, already baked into the primitives: shadow-xs on controls, shadow-card on surfaces, shadow-card-hover on a hovered clickable surface. No tinted shadows, and nothing moves on hover. Reach for the utilities only when styling a bespoke surface. The aurora panel + glass utility are for marketing surfaces ONLY (login split-screen, 404, the no-org welcome), never operator data views. The aurora sits on the sidebar navy (--sidebar-gradient) and glows cyan (--aurora-cyan), primary blue and indigo-violet (chart-5), with no crimson: the logo is its only warm spot. Its highlighted text and icons use --aurora-accent."
    >
      <div className="space-y-2">
        <h3 className="text-sm font-medium">Elevation (three neutral levels)</h3>
        <ExampleRow
          preview={
            <div
              className="flex flex-wrap items-center gap-4"
              data-testid="elevation-levels"
            >
              <div className="flex h-9 items-center rounded-md border border-input bg-control px-3 text-sm shadow-xs">
                shadow-xs
              </div>
              <div className="rounded-xl border bg-card px-4 py-3 text-sm shadow-card">
                shadow-card
              </div>
              <div className="rounded-xl border bg-card px-4 py-3 text-sm shadow-card-hover">
                shadow-card-hover
              </div>
            </div>
          }
          importLine={`// shadow-xs is Tailwind's own; the card shadows are defined in index.css @theme.\n<Button variant="outline" />  {/* shadow-xs: buttons, inputs, textareas, select triggers */}\n<Card />                      {/* shadow-card: cards, KPI tiles, list surfaces */}\n<Card className="transition-shadow hover:shadow-card-hover" /> {/* clickable: deeper shadow, never a translate */}\n\n// Both card shadows are a fixed slate rgba: they read on light surfaces and\n// stay near-invisible in dark mode, where Card's lighter border and faint\n// inset top light do the separating instead.`}
        />
      </div>

      <div className="space-y-2">
        <h3 className="text-sm font-medium">Aurora panel + glass card</h3>
        <ExampleRow
          preview={
            <AuroraPanel className="h-64 w-full rounded-xl p-6">
              <Logo size={24} variant="wordmark" className="text-white" />
              <div className="flex flex-1 items-center justify-center">
                <div className="glass max-w-xs space-y-3 rounded-2xl p-5">
                  <p className="text-lg font-bold leading-tight text-white">
                    Glass on{" "}
                    <span className="text-aurora-accent">aurora</span>
                  </p>
                  <p className="text-xs text-white/70">
                    white/8 fill · blur 12 · white/18 border
                  </p>
                  <p className="flex items-center gap-2 text-xs text-white/90">
                    <CheckCircle2 className="h-4 w-4 shrink-0 text-aurora-accent" />
                    Feature line, check in --aurora-accent
                  </p>
                </div>
              </div>
            </AuroraPanel>
          }
          importLine={`import { AuroraPanel } from "@/components/ui/aurora-panel";

// Marketing surfaces only. Always dark (the sidebar navy) in both themes;
// renders white text. The \`glass\` utility (index.css) is the frosted card
// that sits on top. Highlight a word or an icon with text-aurora-accent —
// never a hardcoded oklch, never crimson (the logo is the only warm spot).
<AuroraPanel className="min-h-screen p-12">
  <div className="glass rounded-3xl p-8">
    <h2>Monitor <span className="text-aurora-accent">everything</span></h2>
  </div>
</AuroraPanel>

// Auth pages: don't hand-roll the panel — wrap your card in AuthSplitLayout,
// which renders this aurora (lg+), the page glow behind the card and the
// wordmark above it (below lg), the marketing copy and the theme toggle.
// Pass mobileWordmark={false} only when your card already shows the wordmark.
import { AuthSplitLayout } from "@/components/layout/auth-split-layout";`}
        />
      </div>

      <div className="space-y-2">
        <h3 className="text-sm font-medium">Aurora tokens (identical in both themes)</h3>
        <div className="grid gap-3 sm:grid-cols-2">
          <div className="dark rounded-md text-foreground">
            <Swatch
              varName="--aurora-accent"
              label="aurora-accent"
              description="Luminous cyan: the headline's highlighted word and the feature checks, on the navy"
            />
          </div>
          <div className="dark rounded-md text-foreground">
            <Swatch
              varName="--aurora-cyan"
              label="aurora-cyan"
              description="The cyan glow blob (40%) and the start of the cyan-to-indigo wash (25%)"
            />
          </div>
        </div>
      </div>
    </Section>
  );
}

function LabelFilterSection() {
  const { org } = Route.useParams();
  const [labels, setLabels] = useState<Record<string, string>>({
    env: "prod",
  });
  const snippet = `import { LabelFilter } from "@/components/shared/label-filter";

// Faceted label picker for list toolbars. Applied filters render as removable
// chips; the compact dashed "⊕ Labels" trigger (solid with a count badge once a
// label is applied) opens one popover with a guided two-step cmdk list (pick a key, then pick/type a value). Selecting a value applies
// immediately — no Add button. The caller owns URL serialization via onChange.
<LabelFilter
  org={org}
  value={labelFilters}
  onChange={(next) => {
    const serialized = serializeLabelsParam(next);
    void navigate({
      search: (prev) => ({ ...prev, labels: serialized || undefined }),
      replace: true,
    });
  }}
/>`;
  return (
    <Section
      id="label-filter"
      title="Label filter"
      description="Faceted key:value filter used in the checks-list toolbar. Reuse this instead of LabelInput when filtering a list (LabelInput stays for authoring labels in a form). Same trigger look as the faceted filter: dashed “⊕ Labels” when empty, solid with a count badge otherwise. Applied filters are removable accent chips right after the trigger; it opens a single popover with a two-step key→value cmdk picker that applies on select. Try it below."
    >
      <ExampleRow
        preview={
          <div className="flex flex-wrap items-center gap-4">
            <LabelFilter org={org} value={labels} onChange={setLabels} />
            <LabelFilter org={org} value={{}} onChange={() => {}} />
          </div>
        }
        importLine={snippet}
      />
    </Section>
  );
}

function SectionMembershipSection() {
  const { org } = Route.useParams();
  const [membership, setMembership] = useState<SectionMembershipValue>({
    mode: "labels",
    labels: { public: "true" },
  });
  const snippet = `import {
  SectionMembership,
  membershipFromSelector,
  membershipIsComplete,
  selectorFromMembership,
  type SectionMembershipValue,
} from "@/components/shared/section-membership";

// Mode picker for content that is either hand-curated or rule-driven.
// SegmentedControl for the mode + the matching editor underneath, and a
// warning whenever the rule would publish future items to a PUBLIC surface.
// selectorFromMembership() returns null for "manual" — send that null on an
// update to CLEAR an existing rule (omitting the key leaves it in place).
// groupMissing is the backend's selectorGroupMissing flag: the stored rule
// points to a deleted group, so the section renders empty and the picker
// explains why instead of looking neutral.
<SectionMembership
  org={org}
  value={membership}
  onChange={setMembership}
  visibility={page.visibility}
  groupMissing={section.selectorGroupMissing}
/>`;
  return (
    <Section
      id="section-membership"
      title="Section membership"
      description="Manual / rule-driven mode picker for a status page section (spec 2026-08-29-11, By group added in 2026-09-20-02). The mode sits in a four-option SegmentedControl that wraps on narrow screens; the label mode reuses LabelInput and the group mode reuses CheckGroupPicker. Switch to All checks, By label or By group below to see the public-page warning — it fires on any non-manual mode when the page is public, with stronger copy for All checks, because auto-inclusion there means every future check reaches the public internet the moment it is created. Private and password pages show nothing."
    >
      <ExampleRow
        preview={
          <div className="w-full max-w-md">
            <SectionMembership
              org={org}
              value={membership}
              onChange={setMembership}
              visibility="public"
            />
          </div>
        }
        importLine={snippet}
      />
    </Section>
  );
}

function FacetedFilterSection() {
  const [selected, setSelected] = useState<string[]>(["down"]);
  const options = [
    { value: "up", label: "Up" },
    { value: "down", label: "Down" },
    { value: "validating", label: "Validating" },
    { value: "warning", label: "Warning" },
    { value: "created", label: "Pending" },
  ];
  const snippet = `import { FacetedFilter } from "@/components/shared/faceted-filter";
import {
  parseFacetedFilterParam,
  serializeFacetedFilterParam,
} from "@/lib/faceted-filter";

// Multi-select popover for a small, known option set (status, check type) —
// the checkbox sibling of LabelFilter's open-ended key:value picker. The
// caller owns URL state: read selected values with parseFacetedFilterParam
// (lenient — unknown tokens are dropped so a stale URL never wedges the UI),
// and write back with serializeFacetedFilterParam. The trigger renders itself:
// inactive it is a dashed "⊕ Status"; active it is solid with the name, a
// separator and up to two value badges ("3 selected" from three; a plain
// count below sm).
const selected = parseFacetedFilterParam(statusParam, new Set(["up", "down", …]));
<FacetedFilter
  options={options}
  selected={selected}
  onChange={(next) =>
    void navigate({
      search: (prev) => ({ ...prev, status: serializeFacetedFilterParam(next) || undefined }),
      replace: true,
    })
  }
  title="Status"
  testId="status-filter"
/>
// Long lists (check types, groups): add searchPlaceholder for a text input
// that narrows the options by label or value; Enter ticks the first match.
<FacetedFilter options={typeOptions} selected={types} onChange={setTypes} title="Type"
  searchPlaceholder={t("filters.typeSearchPlaceholder")} />`;
  return (
    <Section
      id="faceted-filter"
      title="Faceted filter"
      description="Multi-select popover for a small, known option set — used for the checks-list status and check-type filters. A checkbox per option. The trigger is one shared look (FilterTrigger): dashed with a ⊕ and the dimension name when inactive, solid with a separator and accent value badges when active (up to two labels, then “N selected”; a count only below sm). The LabelFilter and the super-admin Scope filter use the same trigger. Reuse this instead of a single-value Select whenever several values can be picked at once; reuse LabelFilter instead when the facet is an open-ended key:value pair. Long lists (type, group) get a search input with searchPlaceholder. Try it below — the first trigger starts on “Down”, the second shows the inactive look with search."
    >
      <ExampleRow
        preview={
          <div className="flex flex-wrap items-center gap-2">
            <FacetedFilter
              options={options}
              selected={selected}
              onChange={setSelected}
              title="Status"
              testId="design-reference-faceted-filter"
            />
            <FacetedFilter
              options={options}
              selected={[]}
              onChange={() => {}}
              title="Type"
              searchPlaceholder="Filter by type…"
            />
          </div>
        }
        importLine={snippet}
      />
    </Section>
  );
}

// Demo groups of the checks filter bar section: no request, a fixed list.
const DESIGN_REF_FILTER_GROUPS = [
  { uid: "design-ref-prod", slug: "production", name: "Production", sortOrder: 1 },
  { uid: "design-ref-staging", slug: "staging", name: "Staging", sortOrder: 2 },
] as CheckGroup[];

function ChecksFilterBarSection() {
  const { org } = Route.useParams();
  // Local state stands in for the route search the real pages use.
  const [search, setSearch] = useState<ChecksFiltersSearch>({ status: "down", group: "production" });
  const filters = useChecksFilters({
    search,
    update: (patch) => setSearch((prev) => ({ ...prev, ...patch })),
    groups: DESIGN_REF_FILTER_GROUPS,
    groupsLoading: false,
  });
  const snippet = `import { ChecksFilterBar } from "@/components/checks/checks-filter-bar";
import {
  useChecksFilters,
  validateChecksFiltersSearch,
  type ChecksFiltersSearch,
} from "@/components/checks/use-checks-filters";

// The route keeps the filters in the URL: q, status, type, labels, group.
validateSearch: (search) => ({ ...validateChecksFiltersSearch(search) }),

const update = useCallback(
  (patch: ChecksFiltersSearch) => void navigate({ search: (prev) => ({ ...prev, ...patch }), replace: true }),
  [navigate],
);
const filters = useChecksFilters({ search: Route.useSearch(), update, groups, groupsLoading });

// Send the filters with the queries: filters.debouncedQuery (never the
// half-typed text), the raw status/type/labels params, and
// filters.groupFilterUid. Hold the queries while filters.groupFilterPending.
<ChecksFilterBar org={org} filters={filters} testId="dashboard-filter-bar" />

// The checks page adds its own controls around the same bar:
<ChecksFilterBar
  org={org}
  filters={filters}
  searchInputRef={searchInputRef}  // "/" focuses it, Esc clears it
  leading={<Checkbox … />}         // before the search box
  extraFilters={<ScopeFilter … />} // after the label filter
  showReset={hasActiveFacets}      // its own facets (scope, samples) too
  onReset={resetFilters}
  trailing={<div className="flex shrink-0 items-center gap-2 sm:ml-auto">…</div>}
/>`;
  return (
    <Section
      id="checks-filter-bar"
      title="Checks filter bar"
      description="The filter bar of the checks list, shared by the checks page and the dashboard: a debounced search box, then the status, type, group and label filters and “Reset filters”. useChecksFilters keeps every value in the URL under the same names on both pages (q, status, type, labels, group), so a filtered link can be shared and survives a reload, and a link from one page to the other carries the filter. Below sm the filters scroll sideways in their own strip, so the page never does. A page adds its own controls through the leading, extraFilters and trailing slots instead of forking the bar. Try it below: it starts on Down in Production."
    >
      <ExampleRow
        preview={<ChecksFilterBar org={org} filters={filters} testId="design-reference-checks-filter-bar" />}
        importLine={snippet}
      />
    </Section>
  );
}

function KpiTileSection() {
  const { org } = Route.useParams();
  const snippet = `import { Link } from "@tanstack/react-router";
import { KpiTile } from "@/components/shared/kpi-tile";
import { Badge } from "@/components/ui/badge";
import { AVAILABILITY_TIER_STYLE } from "@/lib/availability-tier";

// Wrap in <Link> for clickable tiles; omit the wrapper for static metrics.
// Pass a bare icon: the tile puts it on a chip. No nested interactive elements.
<Link to="/orgs/$org/checks" params={{ org }} className="block rounded-xl focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring">
  <KpiTile label="Monitored checks" value={42} icon={<ListChecks />} tone="primary" sub="2 disabled" />
</Link>

// tone = what the number means right now: the chip color and a faint wash
// from its corner. A count that needs attention takes a status tone; the
// same count at zero goes back to "neutral" (no wash).
<KpiTile
  label="Currently down"
  value={down}
  icon={<AlertTriangle />}
  tone={down > 0 ? "error" : "neutral"}
  valueClassName={down > 0 ? "text-status-error-foreground" : undefined}
/>

// A status word goes in a Badge next to the value; the tier also gives the
// value color and the tone.
<KpiTile
  label="24h availability"
  value="99.87%"
  valueClassName={AVAILABILITY_TIER_STYLE.operational.value}
  tone={AVAILABILITY_TIER_STYLE.operational.tone}
  icon={<TrendingUp />}
  badge={<Badge variant={AVAILABILITY_TIER_STYLE.operational.badge}>Operational</Badge>}
  sub="Fleet uptime health"
/>`;
  return (
    <Section
      id="kpi-tiles"
      title="KPI tiles"
      description="Large-number summary cards used on the org dashboard: the shared KpiTile (@/components/shared/kpi-tile). One Card for every tile: sentence-case label, the icon on a small chip, semibold tabular value, optional sub line. The tone prop says what the number means right now: primary for a plain count, ok / warning / error when it carries a status, neutral (the default, no wash) when there is nothing to say, e.g. zero down. It colors the chip and lays a faint wash fading from the chip's corner, so the eye finds the tile that needs a look without a glow or a saturated fill. The value takes the status color only when it needs attention. Hover deepens the shadow, the tile never moves. Two columns on a phone, four from lg. A wrapping Link carries the focus-visible ring — no nested interactive elements inside."
    >
      <div className="grid grid-cols-2 gap-3 sm:gap-4 lg:grid-cols-4" data-testid="kpi-tile-examples">
        <Link
          to="/orgs/$org/checks"
          params={{ org }}
          className="block rounded-xl focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
        >
          <KpiTile
            label="Monitored checks"
            value={42}
            icon={<ListChecks />}
            tone="primary"
            sub="2 disabled"
          />
        </Link>
        <KpiTile
          label="24h availability"
          value="99.87%"
          valueClassName={AVAILABILITY_TIER_STYLE.operational.value}
          tone={AVAILABILITY_TIER_STYLE.operational.tone}
          icon={<TrendingUp />}
          badge={<Badge variant={AVAILABILITY_TIER_STYLE.operational.badge}>Operational</Badge>}
          sub="Fleet uptime health"
        />
        <KpiTile
          label="Currently down"
          value={2}
          icon={<AlertTriangle />}
          tone="error"
          valueClassName="text-status-error-foreground"
          sub="Needs action"
        />
        <KpiTile
          label="Active incidents"
          value={3}
          icon={<Activity />}
          tone="warning"
          valueClassName="text-status-warning-foreground"
          sub="Oldest open 2h ago"
        />
        <KpiTile
          label="Currently down"
          value={0}
          icon={<AlertTriangle />}
          sub="All up (neutral: no wash)"
        />
      </div>
      <div className="flex flex-wrap gap-2" data-testid="kpi-tier-badges">
        {(Object.keys(AVAILABILITY_TIER_STYLE) as AvailabilityTier[]).map((tier) => (
          <Badge key={tier} variant={AVAILABILITY_TIER_STYLE[tier].badge}>
            {tier}
          </Badge>
        ))}
      </div>
      <CodeSnippet code={snippet} />
    </Section>
  );
}

function ClickableStatusBannerSection() {
  const { org } = Route.useParams();
  const snippet = `import { Link } from "@tanstack/react-router";
import { AlertTriangle } from "lucide-react";
import { Badge } from "@/components/ui/badge";

// A full-width status banner that IS the fastest path to acting on the
// problem it announces, not just a description of it — incidents take
// priority over a bare down check, since an incident carries the
// ack/snooze/resolve workflow. Wrap in <Link>, never a div + onClick, so
// keyboard focus, middle-click and copy-link keep working. The hover
// affordance (cursor-pointer + a deeper shadow) is what tells the operator
// the whole card is clickable, not just a decorative alert.
// The card is washed with the status color from its left edge, fading out
// by 70% of the width; a dot and a Badge carry the status too
// (BANNER_SURFACE / BANNER_TONE / BANNER_LINK in dashboard-page.tsx).
<Link
  to="/orgs/$org/incidents"
  params={{ org }}
  search={{ state: "active", showSuppressed: undefined, checkUid: undefined }}
  data-testid="overall-status-banner"
  className="block"
>
  <div className="cursor-pointer rounded-xl border border-status-error/30 bg-card bg-linear-to-r from-status-error/15 to-transparent to-70% px-4 py-3 shadow-card transition-shadow hover:shadow-card-hover">
    <div className="flex flex-wrap items-center justify-between gap-3">
      <div className="flex items-center gap-3">
        <span className="h-2.5 w-2.5 shrink-0 rounded-full bg-status-error" />
        <h2 className="text-sm font-semibold text-foreground">Issues detected</h2>
        <span className="text-xs text-muted-foreground">1 active incident</span>
      </div>
      <Badge variant="destructive" className="gap-1.5">
        <AlertTriangle className="h-3.5 w-3.5" />
        Active outage
      </Badge>
    </div>
  </div>
</Link>`;
  return (
    <Section
      id="clickable-status-banner"
      title="Clickable status banner"
      description="The org dashboard's full-width status banner (OverallStatusBanner in dashboard-page.tsx): a red or amber alert that is ALSO the fastest path to the list it is complaining about. Link priority is incidents first (an active incident carries the ack/snooze/resolve workflow; a down check without one is just a state), then the checks list filtered to the relevant status. The all-clear green banner stays inert — there's nothing to jump to. Every state shares one card surface washed with its status color from the left edge (from-status-*/15, or /12 for the green all-clear, fading out by 70%) and a status-tinted border. Same hover treatment as KPI tiles: cursor-pointer and a deeper shadow, never a moving or recolored surface."
    >
      <ExampleRow
        preview={
          <div className="w-full max-w-xl space-y-2">
            <Link
              to="/orgs/$org/incidents"
              params={{ org }}
              search={{
                state: "active" as const,
                showSuppressed: undefined,
                checkUid: undefined,
              }}
              data-testid="design-reference-clickable-banner-incidents"
              className="block"
            >
              <div className="cursor-pointer rounded-xl border border-status-error/30 bg-card bg-linear-to-r from-status-error/15 to-transparent to-70% px-4 py-3 shadow-card transition-shadow hover:shadow-card-hover">
                <div className="flex flex-wrap items-center justify-between gap-3">
                  <div className="flex items-center gap-3">
                    <span className="h-2.5 w-2.5 shrink-0 rounded-full bg-status-error" />
                    <h2 className="text-sm font-semibold text-foreground">
                      Issues detected
                    </h2>
                    <span className="text-xs text-muted-foreground">
                      1 active incident
                    </span>
                  </div>
                  <Badge variant="destructive" className="gap-1.5">
                    <AlertTriangle className="h-3.5 w-3.5" />
                    Active outage
                  </Badge>
                </div>
              </div>
            </Link>
            <Link
              to="/orgs/$org/checks"
              params={{ org }}
              search={{ status: "warning" }}
              data-testid="design-reference-clickable-banner-checks"
              className="block"
            >
              <div className="cursor-pointer rounded-xl border border-status-warning/30 bg-card bg-linear-to-r from-status-warning/15 to-transparent to-70% px-4 py-3 shadow-card transition-shadow hover:shadow-card-hover">
                <div className="flex items-center gap-3">
                  <span className="h-2.5 w-2.5 shrink-0 rounded-full bg-status-warning" />
                  <h2 className="text-sm font-semibold text-foreground">
                    Some checks degraded
                  </h2>
                  <span className="text-xs text-muted-foreground">
                    Timeouts detected on 3 checks
                  </span>
                </div>
              </div>
            </Link>
          </div>
        }
        importLine={snippet}
      />
    </Section>
  );
}

function UptimeStripSection() {
  // Read the clock once, outside render (react-hooks/purity).
  const [now] = useState(() => Date.now());
  // 24 hourly buckets, oldest → newest. A mix of full uptime, a partial hour,
  // a down hour, and a couple of no-data hours to exercise every cell color.
  const buckets = Array.from({ length: 24 }, (_, i) => {
    const periodStart = new Date(now - (23 - i) * 60 * 60 * 1000).toISOString();
    let availabilityPct: number | undefined = 100;
    if (i === 22 || i === 23)
      availabilityPct = undefined; // most recent hours: no data yet
    else if (i === 10)
      availabilityPct = 0; // a full outage hour
    else if (i === 11) availabilityPct = 66.7; // a partially-degraded hour
    return {
      periodStart,
      availabilityPct,
      durationMs: availabilityPct === undefined ? undefined : 120 + i,
    };
  });
  const snippet = `import { UptimeStrip } from "@/components/ui/uptime-strip";

// Pure presentational: pass hourly buckets (oldest → newest), no fetching.
// Cell color: green at 100%, yellow in between, red at 0%, gray for no data.
<UptimeStrip
  buckets={[
    { periodStart, availabilityPct, durationMs },
    // ...one per hour
  ]}
/>`;
  return (
    <Section
      id="uptime-strip"
      title="Uptime strip"
      description="A compact 24-hour availability sparkline used in the dashboard's Checks-at-a-glance rows. One cell per hour, oldest → newest; color comes from each bucket's availabilityPct. Hover a cell for the hour, availability %, and average latency. Presentational only — group results by check and pass buckets down."
    >
      <div className="rounded-md border bg-card p-4 space-y-4">
        <UptimeStrip buckets={buckets} />
        <p className="text-xs text-muted-foreground">
          Mostly green with one outage hour (red), one degraded hour (yellow),
          and the two most recent hours awaiting data (gray).
        </p>
      </div>
      <CodeSnippet code={snippet} />
    </Section>
  );
}

// 24 hourly cells, oldest → newest, exercising every state the server can send:
// up, degraded, down, and no-data. Shaped exactly like the API's
// AvailabilityBucket so the section doubles as the response's documentation.
//
// Built once at module scope rather than per render: the reference page is a
// static catalog, and reading the clock during render is both impure and
// pointless here.
const AVAILABILITY_STRIP_SAMPLE = (() => {
  const now = Date.now();

  return Array.from({ length: 24 }, (_, i) => {
    const start = new Date(now - (23 - i) * 60 * 60 * 1000);
    const end = new Date(start.getTime() + 60 * 60 * 1000);
    let total = 60;
    let successful = 60;
    if (i === 22 || i === 23)
      total = 0; // most recent hours: not measured yet
    else if (i === 10)
      successful = 12; // a bad hour
    else if (i === 11) successful = 59; // one failed probe: degraded, not red
    const hasData = total > 0;
    return {
      periodStart: start.toISOString(),
      periodEnd: end.toISOString(),
      hasData,
      availabilityPct: hasData ? (successful / total) * 100 : null,
      totalChecks: hasData ? total : 0,
      successfulChecks: hasData ? successful : 0,
      status: !hasData
        ? ("noData" as const)
        : successful === total
          ? ("up" as const)
          : total - successful <= 1
            ? ("degraded" as const)
            : ("down" as const),
    };
  });
})();

function AvailabilityStripSection() {
  const cells = AVAILABILITY_STRIP_SAMPLE;

  const snippet = `import { AvailabilityStrip } from "@/components/ui/availability-strip";

// Presentational only. Feed it the cells from
// GET /api/v1/orgs/:org/checks/:check/availability/buckets?from=&to=&bucket=&region=
// (see useCheckAvailabilityBuckets) — the colour comes from the SERVER's
// \`status\`, so this strip and the public status page can never paint the same
// numbers differently. (The badge SVG keeps its own four-tier scale on purpose.)
<AvailabilityStrip
  cells={buckets.data}
  testIdPrefix="my-strip"
  height="sm" // "sm" under a chart, "md" as a standalone widget
  onCellClick={(cell) => zoomTo(cell)} // optional: cells become buttons
/>`;

  return (
    <Section
      id="availability-strip"
      title="Availability strip"
      description="The colour-banded availability strip rendered under the check-detail response-time chart. One cell per bucket, oldest → newest, sharing the chart's window, zoom and region filter. Buckets are always whole-hour multiples (day → 1h, week → 6h, month → 1d); below a 3h window no strip is drawn at all and the chart header shows a single window figure instead. A cell with no probes is a distinct gray state — never a manufactured 100%. With onCellClick the cells are keyboard-accessible buttons (the check chart zooms to the clicked cell); without it they are inert."
    >
      <div className="rounded-md border bg-card p-4 space-y-4">
        <AvailabilityStrip cells={cells} height="md" />
        <p className="text-xs text-muted-foreground">
          Mostly green, one bad hour (red), one hour with a single failed probe
          (amber — the shared small-bucket guard never paints one failure red),
          and the two most recent hours awaiting data (gray).
        </p>
        <AvailabilityStrip cells={cells} height="sm" />
        <p className="text-xs text-muted-foreground">
          The same cells at <code>height="sm"</code>, the size used under the
          chart so the strip reads as an axis annotation rather than a second
          chart.
        </p>
      </div>
      <CodeSnippet code={snippet} />
    </Section>
  );
}

function ColorTokensSection() {
  return (
    <Section
      id="color-tokens"
      title="Color tokens"
      description="Use the CSS variable token, not a hex. Tailwind classes like bg-primary, text-destructive, and bg-muted resolve to these tokens — they swap correctly in dark mode."
    >
      <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
        {COLOR_TOKENS.map((t) => (
          <Swatch
            key={t.varName}
            varName={t.varName}
            label={t.name}
            description={t.description}
          />
        ))}
      </div>
      <div className="space-y-2">
        <h3 className="text-sm font-medium">Chart palette</h3>
        <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
          {CHART_TOKENS.map((t) => (
            <Swatch
              key={t.varName}
              varName={t.varName}
              label={t.name}
              description={t.description}
            />
          ))}
        </div>
      </div>
      <div className="space-y-1">
        <h3 className="text-sm font-medium">Primary gradient</h3>
        <div
          className="h-12 w-full rounded-md border bg-primary-fill bg-primary-gradient"
          data-testid="primary-gradient-swatch"
        />
        <p className="text-sm font-medium leading-tight">
          primary-gradient · bg-primary-gradient
        </p>
        <p className="font-mono text-xs text-muted-foreground">--primary-gradient</p>
        <p className="text-xs text-muted-foreground">
          Cyan-blue to deep electric blue, identical in both themes, over a 200%
          background: an element shows the lighter half, a hovered default
          Button the darker one. The default Button, the page-header tile and
          the Progress fill only.
        </p>
      </div>
      <div className="space-y-1">
        <h3 className="text-sm font-medium">Page glow (auth screens only)</h3>
        <div
          className="h-28 w-full rounded-md border bg-background"
          style={{ backgroundImage: "var(--page-glow)" }}
          data-testid="page-glow-swatch"
        />
        <p className="text-sm font-medium leading-tight">page-glow · bg-page-glow</p>
        <p className="font-mono text-xs text-muted-foreground">--page-glow</p>
        <p className="text-xs text-muted-foreground">
          A faint cyan and indigo glow, two radial gradients, stronger in dark
          mode. Painted only behind the auth screens&apos; form column and on
          /no-org. The org app never uses it.
        </p>
      </div>
    </Section>
  );
}

function CheckMultiPickerSection() {
  const { org } = Route.useParams();
  const [checkUids, setCheckUids] = useState<string[]>([]);
  const [groupUids, setGroupUids] = useState<string[]>([]);

  return (
    <Section
      id="check-multi-picker"
      title="Check multi-picker"
      description="Multi-select for checks or check groups, parameterized by kind. Selected items render as removable Badge chips. Used by the maintenance-window form (which needs multiple checks and multiple groups). Mirrors the single-value CheckPicker."
    >
      <p className="text-xs text-muted-foreground">
        import {"{ CheckMultiPicker }"} from
        "@/components/shared/check-multi-picker"
      </p>
      <div className="grid gap-4 sm:grid-cols-2 max-w-2xl">
        <div className="space-y-2">
          <Label>Checks</Label>
          <CheckMultiPicker
            org={org}
            kind="checks"
            value={checkUids}
            onChange={setCheckUids}
          />
        </div>
        <div className="space-y-2">
          <Label>Check groups</Label>
          <CheckMultiPicker
            org={org}
            kind="groups"
            value={groupUids}
            onChange={setGroupUids}
          />
        </div>
      </div>
    </Section>
  );
}

function CheckGroupPickerSection() {
  const { org } = Route.useParams();
  const [groupUid, setGroupUid] = useState<string | undefined>();
  const [groupLabel, setGroupLabel] = useState<string | undefined>();
  const [createGroupUid, setCreateGroupUid] = useState<string | undefined>();

  return (
    <Section
      id="check-group-picker"
      title="Check group picker"
      description='Single-select for one check GROUP — the group twin of CheckPicker, with the same popover + search + arrow-key navigation shape. Each entry is labelled with its member count ("N checks"), which is operator-only context: the public status page never says a component aggregates several probes. Used by the status page editor to publish a group as one component. Two optional entries: noneOption ("No group") above the groups, and createOption ("New group", or the searched name when no group matches) pinned under the list, both used by the bulk Move to group dialog.'
    >
      <p className="text-xs text-muted-foreground">
        import {"{ CheckGroupPicker }"} from
        "@/components/shared/check-group-picker"
      </p>
      <div className="grid gap-4 sm:grid-cols-2 max-w-2xl">
        <div className="space-y-2">
          <Label>Check group</Label>
          <CheckGroupPicker
            org={org}
            value={groupUid}
            selectedLabel={groupLabel}
            onChange={(uid, group) => {
              setGroupUid(uid);
              setGroupLabel(group ? group.name : undefined);
            }}
          />
        </div>
        <div className="space-y-2">
          <Label>With a create entry</Label>
          <CheckGroupPicker
            org={org}
            value={createGroupUid}
            onChange={setCreateGroupUid}
            createOption={{
              label: "New group",
              labelFor: (search) => `Create “${search}”`,
              onSelect: (search) => toast.info(search ? `Create the group “${search}”` : "Create a group"),
            }}
            triggerTestId="check-group-picker-create-demo"
          />
        </div>
      </div>
    </Section>
  );
}

function NewCheckGroupDialogSection() {
  const { org } = Route.useParams();
  const [open, setOpen] = useState(false);
  const [created, setCreated] = useState<string | undefined>();

  return (
    <Section
      id="new-check-group-dialog"
      title="New check group dialog"
      description="The create-a-group dialog, extracted from the checks list so a form that OFFERS a group can also let you make one without leaving the page. Name + optional slug (auto-derived from the name until you touch it), 409-on-slug surfaced inline on the field rather than as a toast. Pair it with a field whose empty state explains the concept — the check form's Group field is the reference use: it used to hide itself while an org had no groups, which is exactly how a feature stays undiscovered."
    >
      <p className="text-xs text-muted-foreground">
        import {"{ NewCheckGroupDialog }"} from
        "@/components/shared/new-check-group-dialog"
      </p>
      <div className="max-w-2xl space-y-2">
        <Button variant="outline" onClick={() => setOpen(true)}>
          <FolderPlus className="mr-2 h-4 w-4" />
          New group
        </Button>
        {created && (
          <p className="text-xs text-muted-foreground">Created: {created}</p>
        )}
        <NewCheckGroupDialog
          org={org}
          open={open}
          onOpenChange={setOpen}
          onCreated={(group) => setCreated(group.name)}
        />
      </div>
    </Section>
  );
}

function ParentGroupFieldSection() {
  const { org } = Route.useParams();
  const [parent, setParent] = useState("");

  return (
    <Section
      id="parent-group-field"
      title="Parent group field"
      description="Picks where a check group sits in the tree (groups nest up to three levels). Empty means top level; the picker lists groups in tree order, a sub-group as its path, and leaves out every parent the server would refuse: the group itself, its own sub-groups, and any group too deep to hold it with its sub-groups. Pass groupUid when editing an existing group, leave it out when creating one."
    >
      <p className="text-xs text-muted-foreground">
        import {"{ ParentGroupField }"} from
        "@/components/shared/parent-group-field"
      </p>
      <div className="max-w-md">
        <ParentGroupField org={org} value={parent} onChange={setParent} id="design-reference-parent" />
      </div>
    </Section>
  );
}

const DESIGN_REFERENCE_TREE_GROUPS = [
  { uid: "platform", slug: "platform", name: "Platform", sortOrder: 0 },
  { uid: "payments", slug: "payments", name: "Payments", sortOrder: 0, parentUid: "platform" },
  { uid: "card-api", slug: "card-api", name: "Card API", sortOrder: 0, parentUid: "payments" },
  { uid: "search", slug: "search", name: "Search", sortOrder: 1, parentUid: "platform" },
  { uid: "marketing", slug: "marketing", name: "Marketing", sortOrder: 1 },
];

function CheckGroupSelectItemsSection() {
  const [value, setValue] = useState("none");

  return (
    <Section
      id="check-group-select-items"
      title="Group select (tree)"
      description="The options of a plain group Select (the check form's Group field, the bulk Move to group dialog): groups in tree order, each sub-group right under its parent and indented by its depth. The option text is the group's own name, so the closed trigger reads as before. Use CheckGroupPicker instead when the list needs search."
    >
      <p className="text-xs text-muted-foreground">
        import {"{ CheckGroupSelectItems }"} from
        "@/components/shared/check-group-select-items"
      </p>
      <div className="max-w-md">
        <Select value={value} onValueChange={setValue}>
          <SelectTrigger data-testid="design-reference-group-tree-select">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="none">No group</SelectItem>
            <CheckGroupSelectItems
              groups={DESIGN_REFERENCE_TREE_GROUPS}
              testIdPrefix="design-reference-group-tree-option-"
            />
          </SelectContent>
        </Select>
      </div>
    </Section>
  );
}

function TokenChipsInputSection() {
  const [valid, setValid] = useState<string[]>(["ops@example.com"]);
  const [withInvalid, setWithInvalid] = useState<string[]>([
    "oncall@example.com",
    "not-an-email",
  ]);
  const [statusCodes, setStatusCodes] = useState<string[]>(["200", "4XX"]);

  return (
    <Section
      id="token-chips-input"
      title="Token chips input"
      description="Generic chip/tag input for a free-form list of validated tokens — parameterized by validate, an optional normalize, placeholder, and data-testid. Each entry is a removable Badge chip, destructive-red when it fails validate. Typing a separator (space/comma/semicolon), pressing Enter, pasting a delimited list, or blurring all commit the current token(s) — normalize (if given) runs on commit and also sets the de-dupe key. Backspace on an empty field pops the last chip. RecipientsInput (email recipients, below) is a thin wrapper over this component; the HTTP check form's expected-status field is another."
    >
      <p className="text-xs text-muted-foreground">
        import {"{ TokenChipsInput }"} from
        "@/components/shared/token-chips-input"
      </p>
      <div className="grid gap-4 sm:grid-cols-2 max-w-2xl">
        <div className="space-y-2">
          <Label>Email recipients — all valid</Label>
          <p className="text-xs text-muted-foreground">
            import {"{ RecipientsInput }"} from
            "@/components/shared/recipients-input"
          </p>
          <RecipientsInput
            value={valid}
            onChange={setValid}
            placeholder="ops@example.com"
          />
        </div>
        <div className="space-y-2">
          <Label>Email recipients — with an invalid entry</Label>
          <RecipientsInput
            value={withInvalid}
            onChange={setWithInvalid}
            placeholder="ops@example.com"
          />
        </div>
        <div className="space-y-2">
          <Label>HTTP expected-status codes (exact or NXX wildcard)</Label>
          <TokenChipsInput
            value={statusCodes}
            onChange={setStatusCodes}
            validate={isValidStatusPattern}
            normalize={normalizeStatusPattern}
            placeholder="200"
          />
        </div>
      </div>
    </Section>
  );
}

function TranslationsEditorSection() {
  const [withBody, setWithBody] = useState<Translations>({
    fr: { title: "Incident en cours", body: "Nous enquêtons." },
  });
  const [titleOnly, setTitleOnly] = useState<Translations>({});

  return (
    <Section
      id="translations-editor"
      title="Translations editor"
      description="The 'Other languages' block of the status update and incident publication editors. One CollapsibleSection per supported language (the page's own language is skipped: the literal text is that language), each with a title and, for updates, a markdown body. A group with text opens by default and is marked customized; an empty group means no translation. Groups stack, so it works on a phone."
    >
      <p className="text-xs text-muted-foreground">
        import {"{ TranslationsEditor }"} from
        "@/components/shared/translations-editor"
      </p>
      <div className="grid gap-6 sm:grid-cols-2 max-w-3xl">
        <div className="space-y-2">
          <Label>Status update (title and body), page language en</Label>
          <TranslationsEditor
            value={withBody}
            onChange={setWithBody}
            withBody
            pageLanguage="en"
          />
        </div>
        <div className="space-y-2">
          <Label>Publication title (title only), page language fr</Label>
          <TranslationsEditor
            value={titleOnly}
            onChange={setTitleOnly}
            withBody={false}
            pageLanguage="fr"
          />
        </div>
      </div>
    </Section>
  );
}

function JsonAssertionEditorSection() {
  const [empty, setEmpty] = useState<AssertionNode | null>(null);
  const [header, setHeader] = useState<AssertionNode | null>({
    type: "assertion",
    path: "X-Powered-By",
    operator: "not_exists",
  });
  const [body, setBody] = useState<AssertionNode | null>({
    type: "assertion",
    operator: "eq",
    value: "Healthy",
    ignoreCase: true,
  });
  const [single, setSingle] = useState<AssertionNode | null>({
    type: "assertion",
    path: "$.status",
    operator: "eq",
    value: "ok",
  });
  const [group, setGroup] = useState<AssertionNode | null>({
    type: "and",
    children: [
      { type: "assertion", path: "$.status", operator: "eq", value: "ok" },
      { type: "assertion", path: "$.uptime", operator: "gt", value: "0" },
    ],
  });

  return (
    <Section
      id="json-assertion-editor"
      title="JSON assertion editor"
      description="Recursive editor for the HTTP checker's assertion AST — a leaf tests one subject against an operator, and and/or group nodes nest arbitrarily. One component serves both editors: showPath + the full operator list gives the JSONPath editor, while BodyAssertionEditor hides the path input and narrows the operators to the five that are meaningful against a raw response body (eq/neq/contains/not_contains/regex). Every textual leaf carries an Ignore case checkbox wired to ignoreCase. testIdPrefix keeps two editors on one form from colliding. onChange(null) clears the whole tree. Used in the HTTP check form's Advanced section; JsonAssertionResults (not shown here) renders the matching evaluation result on a failed check."
    >
      <p className="text-xs text-muted-foreground">
        import {"{ JsonAssertionEditor, BodyAssertionEditor, HeaderAssertionEditor }"} from
        "@/components/checks/json-assertion-editor"
      </p>
      <div className="grid gap-4 max-w-2xl">
        <div className="space-y-2">
          <Label>Empty — shows the add-assertion button</Label>
          <JsonAssertionEditor value={empty} onChange={setEmpty} />
        </div>
        <div className="space-y-2">
          <Label>Single leaf assertion</Label>
          <JsonAssertionEditor value={single} onChange={setSingle} />
        </div>
        <div className="space-y-2">
          <Label>AND group with two assertions</Label>
          <JsonAssertionEditor value={group} onChange={setGroup} />
        </div>
        <div className="space-y-2">
          <Label>
            Body assertion — no path input, narrowed operators, ignore case on
          </Label>
          <BodyAssertionEditor value={body} onChange={setBody} />
        </div>
        <div className="space-y-2">
          <Label>
            Header assertion: path is the header name, exists/not_exists offered
          </Label>
          <HeaderAssertionEditor value={header} onChange={setHeader} />
        </div>
      </div>
    </Section>
  );
}

function JobsPrimitivesSection() {
  const [tab, setTab] = useState("first");
  const [segmented, setSegmented] = useState("first");
  const [segmentedFour, setSegmentedFour] = useState("manual");

  return (
    <Section
      id="jobs-primitives"
      title="Jobs primitives"
      description="Building blocks for the admin Jobs observability page: compact stat tiles for the activity overview, in-page Tabs (dependency-free), a two-way segmented Button toggle, and a read-only JSON viewer for config/output blocks."
    >
      <div className="space-y-2">
        <h3 className="text-sm font-medium">Stat tile</h3>
        <p className="text-xs text-muted-foreground">
          import {"{ StatTile }"} from "@/components/shared/stat-tile"
        </p>
        <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
          <StatTile label="Pending" value={3} tone="info" />
          <StatTile label="Running" value={1} tone="info" />
          <StatTile label="Failed (24h)" value={2} tone="destructive" />
          <StatTile label="In-flight" value={5} tone="success" />
        </div>
      </div>

      <div className="space-y-2">
        <h3 className="text-sm font-medium">Tabs</h3>
        <p className="text-xs text-muted-foreground">
          import {"{ Tabs, TabsList, TabsTrigger, TabsContent }"} from
          "@/components/ui/tabs"
        </p>
        <Tabs value={tab} onValueChange={setTab}>
          <TabsList>
            <TabsTrigger value="first">First</TabsTrigger>
            <TabsTrigger value="second">Second</TabsTrigger>
          </TabsList>
          <TabsContent value="first">
            <div className="rounded-md border bg-card p-4 text-sm">
              First panel
            </div>
          </TabsContent>
          <TabsContent value="second">
            <div className="rounded-md border bg-card p-4 text-sm">
              Second panel
            </div>
          </TabsContent>
        </Tabs>
      </div>

      <div className="space-y-2">
        <h3 className="text-sm font-medium">
          Segmented toggle (two-way view switch)
        </h3>
        <p className="text-xs text-muted-foreground">
          import {"{ SegmentedControl }"} from
          "@/components/ui/segmented-control"
        </p>
        <p className="text-xs text-muted-foreground">
          The pattern used for the jobs page's org-scope toggle, the checks
          index's &ldquo;Group by&rdquo; view switch, and the check charts'
          Hour / Day / Week / Month range and Response time / Timing switch.
          Always render it through the <code>SegmentedControl</code> primitive
          rather than a row of separate Buttons.
        </p>
        <p className="text-xs text-muted-foreground">
          <strong>Selected = primary segment on a recessed track.</strong> The
          track is <code>bg-muted</code> (<code>dark:bg-background</code>, since
          dark <code>--muted</code> is lighter than <code>--card</code>), the
          selected segment is a <code>default</code> Button and the others are{" "}
          <code>ghost</code>. A neutral raised pill (<code>bg-card</code>) was
          too close to the track to tell apart in dark mode.
        </p>
        <p className="text-xs text-muted-foreground">
          When the toggle is a page's primary navigation (like a view mode),
          drive it from a URL search param and push a history entry on change
          (see tech note on frontend URL state); use <code>replace: true</code>{" "}
          instead for incidental refinements. Each option carries an optional{" "}
          <code>testId</code> (rendered as <code>data-testid</code>) and{" "}
          <code>tooltip</code>; the primitive always emits{" "}
          <code>aria-pressed</code>.
        </p>
        <SegmentedControl
          value={segmented}
          onValueChange={setSegmented}
          aria-label="Group by"
          options={[
            { value: "first", label: "Groups" },
            {
              value: "second",
              label: "Host",
              tooltip: "Bucket checks by the host they target",
            },
          ]}
        />
        <p className="text-xs text-muted-foreground">
          <code>size=&quot;md&quot;</code> renders the control 36px high (same
          as a default Button) for a toolbar next to buttons and inputs; give
          each option an <code>ariaLabel</code> when its label is an icon that
          collapses below <code>sm</code> (checks index &ldquo;By group / By
          host&rdquo;).
        </p>
        <SegmentedControl
          size="md"
          value={segmented}
          onValueChange={setSegmented}
          aria-label="Group by"
          options={[
            {
              value: "first",
              label: (
                <>
                  <Folder className="h-4 w-4" />
                  <span className="hidden sm:inline">By group</span>
                </>
              ),
              ariaLabel: "By group",
            },
            {
              value: "second",
              label: (
                <>
                  <Server className="h-4 w-4" />
                  <span className="hidden sm:inline">By host</span>
                </>
              ),
              ariaLabel: "By host",
            },
          ]}
        />
        <p className="text-xs text-muted-foreground">
          <strong>Four options must not overflow a phone.</strong> The
          section-membership picker (Manual / All checks / By label / By group)
          is the widest shipped case at 375&nbsp;px: the control carries{" "}
          <code>flex-wrap</code> so excess segments drop to a second row rather
          than overflowing the dialog. If your four-option control overflows,
          wrap it the same way — never shrink the touch targets.
        </p>
        <SegmentedControl
          value={segmentedFour}
          onValueChange={setSegmentedFour}
          aria-label="Four-option example"
          className="w-full flex-wrap"
          options={[
            { value: "manual", label: "Manual" },
            { value: "all", label: "All checks" },
            { value: "labels", label: "By label" },
            { value: "group", label: "By group" },
          ]}
        />
      </div>

      <div className="space-y-2">
        <h3 className="text-sm font-medium">JSON viewer</h3>
        <p className="text-xs text-muted-foreground">
          import {"{ JsonViewer }"} from "@/components/shared/json-viewer"
        </p>
        <JsonViewer value={{ url: "https://example.com", timeout: 5000 }} />
      </div>
    </Section>
  );
}

function MaintenanceScheduleSection() {
  const [weekday, setWeekday] = useState(3); // Wed
  const [durationValue, setDurationValue] = useState("1");
  const [durationUnit, setDurationUnit] = useState("hours");

  // Mon..Sun, labelled via Intl from a reference week (2024-01-01 is a Monday).
  const weekdayOrder = [1, 2, 3, 4, 5, 6, 0];
  const weekdayLabel = (dow: number) =>
    new Date(2024, 0, 1 + ((dow - 1 + 7) % 7)).toLocaleDateString(undefined, {
      weekday: "short",
    });

  // A sample weekly window for the summary panel preview. Computed once (the
  // current date is read in an effect-free memo to avoid impure render calls).
  const sampleWindow = useMemo(() => {
    const now = new Date();
    const sampleStart = new Date(
      Date.UTC(
        now.getUTCFullYear(),
        now.getUTCMonth(),
        now.getUTCDate(),
        22,
        0,
      ),
    );
    return {
      uid: "dr-sample",
      title: "Weekly DB backup",
      startAt: sampleStart.toISOString(),
      endAt: new Date(sampleStart.getTime() + 3600000).toISOString(),
      recurrence: "weekly" as const,
      createdAt: now.toISOString(),
      updatedAt: now.toISOString(),
    };
  }, []);

  return (
    <Section
      id="maintenance-schedule"
      title="Maintenance schedule"
      description="Recurrence-aware controls used by the maintenance-window form: a single-select weekday chip row, a number+unit duration input, and the plain-language schedule summary panel (which also previews the next occurrences)."
    >
      <div className="space-y-2">
        <h3 className="text-sm font-medium">Weekday chips (single-select)</h3>
        <p className="text-xs text-muted-foreground">
          Built from {"<Button>"} — variant "default" when selected, "outline"
          otherwise, with aria-pressed.
        </p>
        <div className="flex flex-wrap gap-2" role="group">
          {weekdayOrder.map((dow) => (
            <Button
              key={dow}
              type="button"
              size="sm"
              variant={weekday === dow ? "default" : "outline"}
              aria-pressed={weekday === dow}
              onClick={() => setWeekday(dow)}
            >
              {weekdayLabel(dow)}
            </Button>
          ))}
        </div>
      </div>

      <div className="space-y-2">
        <h3 className="text-sm font-medium">Duration input (number + unit)</h3>
        <p className="text-xs text-muted-foreground">
          {'<Input type="number">'} paired with a unit {"<Select>"}. Also used
          inline in <code>check-form.tsx</code>'s Scheduling card for the check
          period (minutes/hours/days/weeks) and the optional "Region Spread"
          override (seconds/minutes/hours — spread needs finer granularity than
          a whole-minute period).
        </p>
        <div className="flex flex-wrap gap-2 max-w-xs">
          <Input
            type="number"
            min={1}
            step={1}
            value={durationValue}
            onChange={(e) => setDurationValue(e.target.value)}
            className="max-w-[7rem]"
          />
          <Select value={durationUnit} onValueChange={setDurationUnit}>
            <SelectTrigger className="flex-1" aria-label="Duration unit">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="seconds">seconds</SelectItem>
              <SelectItem value="minutes">minutes</SelectItem>
              <SelectItem value="hours">hours</SelectItem>
            </SelectContent>
          </Select>
        </div>
      </div>

      <div className="space-y-2">
        <h3 className="text-sm font-medium">Schedule summary panel</h3>
        <p className="text-xs text-muted-foreground">
          import {"{ MaintenanceScheduleSummary }"} from
          "@/components/shared/maintenance-schedule-summary"
        </p>
        <MaintenanceScheduleSummary window={sampleWindow} />
      </div>
    </Section>
  );
}

function StatsStripSection() {
  const snippet = `// Compact wrapping row of labeled min/avg/max/p95(+count) numbers, scoped
// to a selected facet (e.g. one region) over the page's current time window.
// Renders ONLY when a specific facet is selected — never for an "All" state,
// since a combined-facet number is usually meaningless. Values combined
// client-side from an already-fetched dataset (no dedicated stats endpoint)
// get a "~" prefix on any estimated (non-exact) figure — e.g. when the
// window mixes raw rows with aggregated rollups, avg/p95 become weighted
// combinations rather than exact values; min/max stay exact either way.
<div className="flex flex-wrap items-center gap-x-4 gap-y-1 rounded-md border bg-muted/30 px-3 py-2 text-sm">
  <span className="text-xs text-muted-foreground">Last week</span>
  <span><span className="text-muted-foreground">Min: </span><span className="font-medium">42ms</span></span>
  <span><span className="text-muted-foreground">Avg: </span><span className="font-medium">~108ms</span></span>
  <span><span className="text-muted-foreground">Max: </span><span className="font-medium">891ms</span></span>
  <span><span className="text-muted-foreground">P95: </span><span className="font-medium">~340ms</span></span>
  <span><span className="text-muted-foreground">Samples: </span><span className="font-medium">1,204</span></span>
</div>`;
  return (
    <Section
      id="stats-strip"
      title="Stats strip"
      description="A compact, mobile-friendly summary row for min/avg/max/p95(+count)-style numbers scoped to one selected facet — used by the check-detail Recent Results card once a region is selected. Only render it for a specific selection, never for an unfiltered/'All' state. Prefix any client-combined (non-exact) figure with a plain '~' so it reads as an estimate, not a precise measurement."
    >
      <ExampleRow
        preview={
          <div className="flex flex-wrap items-center gap-x-4 gap-y-1 rounded-md border bg-muted/30 px-3 py-2 text-sm">
            <span className="text-xs text-muted-foreground">Last week</span>
            <span>
              <span className="text-muted-foreground">Min: </span>
              <span className="font-medium">42ms</span>
            </span>
            <span>
              <span className="text-muted-foreground">Avg: </span>
              <span className="font-medium">~108ms</span>
            </span>
            <span>
              <span className="text-muted-foreground">Max: </span>
              <span className="font-medium">891ms</span>
            </span>
            <span>
              <span className="text-muted-foreground">P95: </span>
              <span className="font-medium">~340ms</span>
            </span>
            <span>
              <span className="text-muted-foreground">Samples: </span>
              <span className="font-medium">1,204</span>
            </span>
          </div>
        }
        importLine={snippet}
      />
      <p className="text-xs text-muted-foreground">
        Resize your viewport — the row wraps to multiple lines rather than
        overflowing or shrinking its text.
      </p>
    </Section>
  );
}

function SwatchLegendChipsSection() {
  const regions = [
    { slug: "eu-west", label: "🇪🇺 EU West", color: "var(--chart-1)" },
    { slug: "us-east", label: "🇺🇸 US East", color: "var(--chart-2)" },
    { slug: "ap-south", label: "🇸🇬 AP South", color: "var(--chart-3)" },
  ];
  const [selected, setSelected] = useState<string | null>(null);
  const snippet = `// Segmented Button filter chips that double as a multi-series chart legend:
// each chip gets a small leading color swatch matching its line's stroke
// color. The "All" chip (no single facet selected) gets NO swatch — it
// doesn't correspond to any one line. Only add swatches when there truly
// are multiple simultaneously-rendered series to key against; a single
// selected facet (or a single-series chart) goes back to plain chips.
<Button variant={selected === null ? "default" : "outline"} size="sm" onClick={() => setSelected(null)}>
  All regions
</Button>
{regions.map((r) => (
  <Button key={r.slug} variant={selected === r.slug ? "default" : "outline"} size="sm" className="gap-1.5" onClick={() => setSelected(r.slug)}>
    <span className="inline-block h-2.5 w-2.5 shrink-0 rounded-sm" style={{ backgroundColor: r.color }} aria-hidden="true" />
    {r.label}
  </Button>
))}`;
  return (
    <Section
      id="swatch-legend-chips"
      title="Swatch-legend chips"
      description="Region/facet filter chips (the segmented-Button pattern) that double as a legend when a chart renders more than one simultaneous colored series — each chip gains a small leading color swatch matching that series' stroke color. Used by the check-detail response-time chart's multi-region 'All regions' view. The 'All' chip itself never gets a swatch (it isn't one line); selecting a single facet goes back to plain chips with no swatch, since there's only one line left to describe."
    >
      <ExampleRow
        preview={
          <div className="flex flex-wrap items-center gap-1" role="group">
            <Button
              variant={selected === null ? "default" : "outline"}
              size="sm"
              className="px-2 text-xs"
              onClick={() => setSelected(null)}
            >
              All regions
            </Button>
            {regions.map((r) => (
              <Button
                key={r.slug}
                variant={selected === r.slug ? "default" : "outline"}
                size="sm"
                className="gap-1.5 px-2 text-xs"
                onClick={() => setSelected(r.slug)}
              >
                <span
                  className="inline-block h-2.5 w-2.5 shrink-0 rounded-sm"
                  style={{ backgroundColor: r.color }}
                  aria-hidden="true"
                />
                {r.label}
              </Button>
            ))}
          </div>
        }
        importLine={snippet}
      />
    </Section>
  );
}

function PagingCoverageSection() {
  const snippet = `import {
  PagingCoverageCell,
  EmailOnlyBadge,
  useEmailOnlyUserUids,
} from "@/components/notifications/member-coverage";

// In a member table row:
<PagingCoverageCell coverage={coverageByUser.get(member.userUid)} />

// Next to any rostered member / \`user\` escalation target:
const emailOnly = useEmailOnlyUserUids(org);
{emailOnly.has(member.userUid) && <EmailOnlyBadge />}`;

  return (
    <Section
      id="paging-coverage"
      title="Paging coverage"
      description="How reachable a member actually is. Solid icon = enabled AND verified (it can page); dashed/muted = unverified or disabled (it cannot). When email is all that remains, the warning badge says so out loud — a row of quiet icons must never read as 'covered'. Data comes from the admin-only coverage endpoint, which exposes channel types and flags but never a contact value."
    >
      <div className="space-y-4 rounded-md border bg-card p-4">
        <div className="flex flex-wrap items-center gap-6">
          <div className="space-y-1">
            <p className="text-xs text-muted-foreground">Well covered</p>
            <PagingCoverageCell
              coverage={{
                userUid: "u1",
                email: "zoe@example.com",
                role: "admin",
                emailFallbackOnly: false,
                channels: [
                  { type: "email", verified: true, enabled: true },
                  { type: "phone", verified: true, enabled: true },
                  { type: "telegram", verified: true, enabled: true },
                ],
              }}
            />
          </div>
          <div className="space-y-1">
            <p className="text-xs text-muted-foreground">Unverified phone</p>
            <PagingCoverageCell
              coverage={{
                userUid: "u2",
                email: "bob@example.com",
                role: "user",
                emailFallbackOnly: true,
                channels: [
                  { type: "email", verified: true, enabled: true },
                  { type: "phone", verified: false, enabled: true },
                ],
              }}
            />
          </div>
          <div className="space-y-1">
            <p className="text-xs text-muted-foreground">Badge on its own</p>
            <EmailOnlyBadge />
          </div>
        </div>
      </div>
      <CodeSnippet code={snippet} />
    </Section>
  );
}

function AcquisitionPromptSection() {
  const snippet = `import { AcquisitionPrompt } from "@/components/dashboard/acquisition-prompt";

// Container: decides from the public config, the user's role and the
// user-global \`acquisition\` ui-state whether to show, stores the answer or
// the dismissal, and posts the answer to the SolidPing contact service.
<AcquisitionPrompt totalChecks={stats.total} onVisibleChange={setVisible} />

// Presentation only:
<AcquisitionPromptCard onSubmit={(source, other, details) => send(source, other, details)} onDismiss={dismiss} />`;

  return (
    <Section
      id="acquisition-prompt"
      title="Acquisition prompt"
      description="Asks once, optionally, how the user heard about SolidPing. Shown on the dashboard home once the org has a check: to every user in SaaS mode, to organization admins only on a self-hosted instance, never in a demo session. One select, a free-text field for Other, and a close button; an answer or a dismissal is final. The GitHub star prompt waits while it is on screen."
    >
      <ExampleRow
        preview={
          <div className="max-w-2xl space-y-4">
            <AcquisitionPromptCard />
            <AcquisitionPromptCard initialSource="other" />
          </div>
        }
        importLine={snippet}
      />
    </Section>
  );
}

function GitHubStarPromptSection() {
  const snippet = `import { GitHubStarPrompt } from "@/components/dashboard/github-star-prompt";

// Container: decides from the checks stats and the user-global \`github-star\`
// ui-state whether to show, and writes the outcome itself.
<GitHubStarPrompt stats={stats} onboardingVisible={false} />

// Presentation only:
<GitHubStarPromptCard onStar={star} onDismiss={dismiss} />`;

  return (
    <Section
      id="github-star-prompt"
      title="GitHub star prompt"
      description="A small, dismissible card asking once to star the repository. Shown on the dashboard home only, when the org has had an enabled check for 7+ days and nothing is down, never in a demo session and never next to the onboarding checklist. Any click (Star, Not now, close) is final; an ignored card expires after 14 days. It must stay discreet and never hint at a reward."
    >
      <ExampleRow
        preview={
          <div className="max-w-2xl">
            <GitHubStarPromptCard />
          </div>
        }
        importLine={snippet}
      />
    </Section>
  );
}

function OnboardingChecklistSection() {
  const { org } = Route.useParams();
  const snippet = `import { OnboardingChecklist } from "@/components/dashboard/onboarding-checklist";

// Container: reads the server's progress and the per-user state
// (\`onboarding.<org>\` ui-state: minimizedAt / dismissedAt) through
// useSetupGuide, the hook the sidebar entry shares.
<OnboardingChecklist org={org} />

// Presentation only, for a surface that already has the data:
import { OnboardingChecklistCard } from "@/components/dashboard/onboarding-checklist";
<OnboardingChecklistCard
  org={org}
  steps={steps}
  allSet={false}
  onDismiss={minimize}        // the "X": minimizes to the sidebar entry
  onHideForever={hideForever} // "Don't show this again"
/>

// The sidebar footer entry (container, then presentation):
import { SetupGuideLink, SetupGuideLinkItem } from "@/components/layout/setup-guide-link";
<SetupGuideLink org={org} />
<SetupGuideLinkItem done={2} total={5} onClick={reopen} />

// Reduced-motion convention (set by this card, reuse it everywhere):
// put EVERY animation class behind motion-safe: so prefers-reduced-motion
// drops the motion instead of the element.
<div className="motion-safe:animate-in motion-safe:fade-in motion-safe:slide-in-from-bottom-2 motion-safe:fill-mode-both" />`;

  return (
    <Section
      id="onboarding-checklist"
      title="Onboarding checklist"
      description="The dashboard's getting-started card. Every row's tick is DERIVED from a real resource — never a stored per-step flag — so it stays honest for a user who joins an already-configured org. The only persisted bits are whether the user minimized it (the X) or hid it for good ('Don’t show this again', or every step done), held server-side per user per org so it follows them to every device. A minimized guide lives on as a 'Getting started 2/5' entry at the top of the sidebar footer, on every page, until it is complete or hidden; the account profile page and the command menu bring a hidden one back. Reuse this pattern for any 'guide the user through setup' surface: derived state, one dismissal, an explicit way back. PRESENTATION: a Card whose only decoration is a 2px primary line along its top edge, fading out to the right (no blobs, no glow). The header icon sits on the primary gradient, like the page-header tile, and the progress bar is the gradient Progress fill. Each row is one stretched click target (the CTA link's after:absolute after:inset-0 over the row's relative box), so nothing may sit on top of it. Rows come in THREE tones, not two: the first still-open step is the focal 'next up' row (a primary border, a primary wash fading from its left edge, a tinted Next pill, and the card's only default-variant CTA), later pending rows are quiet, and done rows recede onto the muted surface with a filled status-ok tick. Never a strikethrough, which reads as deletion rather than achievement. Hover only changes the row's surface or border. The header progress bar passes destructiveWhenFull={false}: Progress defaults to TRUE and would paint a finished checklist red, the colour that means 'down' everywhere else here. Once all steps are done its fill turns bg-status-ok. MOTION: this is the surface that sets dash0's reduced-motion convention — every animation class is behind Tailwind's motion-safe: variant (staggered row reveal, the tick's zoom-in, the all-set strip), so prefers-reduced-motion simply drops them. FIRST ROW: while the org has no check of its own (a fresh install holds only its first-boot samples), the check row is a one-field form, not a link: 'Monitor something of your own', a URL field and 'Start monitoring' (the card's single filled button), and a quiet 'Other check types' link. It creates an HTTP check through useQuickCheckCreate, the hook the zero-check hero shares, then opens the check's page. That row drops the stretched link target (a form inside one is not operable) and takes no focus on mount. Three fixtures below: nothing done yet, a mixed in-progress state and the 5/5 all-set reward strip."
    >
      <ExampleRow
        preview={
          <div className="max-w-2xl" data-testid="onboarding-checklist-nothing-done-reference">
            {/* Nothing done yet, on an install holding 11 samples: the check
                row is the form. */}
            <OnboardingChecklistCard
              org={org}
              samples={11}
              steps={[
                { id: "check", done: false },
                { id: "alerts", done: false },
                { id: "report", done: false },
                { id: "statusPage", done: false },
                { id: "team", done: false },
              ]}
              allSet={false}
              onDismiss={() => {}}
              onHideForever={() => {}}
            />
          </div>
        }
        importLine={
          "<OnboardingChecklistCard org={org} samples={stats.samples} steps={steps} allSet={false} />"
        }
      />
      <ExampleRow
        preview={
          <div className="max-w-2xl">
            <OnboardingChecklistCard
              org={org}
              steps={[
                { id: "check", done: true },
                // The first still-open step: this is the "next up" row —
                // primary ring, Next pill, and the only default-variant CTA
                // on the card (there is no onTestAlert prop in this fixture,
                // so nothing else is competing for that weight).
                { id: "alerts", done: false },
                // Pending but not next: deliberately quieter, outline CTA.
                { id: "report", done: false },
                // Done — its CTA reads "View status pages" instead of
                // reusing the pending "Create a status page" label.
                { id: "statusPage", done: true },
                { id: "team", done: false },
              ]}
              allSet={false}
              onDismiss={() => {}}
              onHideForever={() => {}}
            />
          </div>
        }
        importLine={
          'import { OnboardingChecklistCard } from "@/components/dashboard/onboarding-checklist";'
        }
      />
      <p className="text-xs text-muted-foreground">
        The sidebar entry, expanded and collapsed to icons. dash0&apos;s
        sidebar collapses off-canvas today, but on an icon rail the badge is
        hidden and the tooltip (shown statically here, it appears on hover)
        carries the progress. Same label as the card&apos;s title, in every
        locale.
      </p>
      <ExampleRow
        preview={
          <div className="flex flex-wrap items-start gap-6" data-testid="setup-guide-link-reference">
            <div
              inert
              className="dark w-64 rounded-lg border border-sidebar-border bg-sidebar bg-sidebar-gradient p-2 text-sidebar-foreground"
            >
              <SidebarMenu>
                <SetupGuideLinkItem done={2} total={5} />
              </SidebarMenu>
            </div>
            <div className="flex items-center gap-2">
              <div
                inert
                className="group dark w-12 rounded-lg border border-sidebar-border bg-sidebar bg-sidebar-gradient p-2 text-sidebar-foreground"
                data-collapsible="icon"
                data-state="collapsed"
              >
                <SidebarMenu>
                  <SetupGuideLinkItem done={2} total={5} />
                </SidebarMenu>
              </div>
              <span className="rounded-md bg-foreground px-3 py-1.5 text-xs text-background">
                Getting started: 2 of 5 done
              </span>
            </div>
          </div>
        }
        importLine={
          'import { SetupGuideLinkItem } from "@/components/layout/setup-guide-link";\n\n<SetupGuideLinkItem done={2} total={5} onClick={reopen} />'
        }
      />
      <ExampleRow
        preview={
          <div
            inert
            className="dark w-64 rounded-lg border border-sidebar-border bg-sidebar bg-sidebar-gradient p-2 text-sidebar-foreground"
            data-testid="app-settings-link-reference"
          >
            <SidebarMenu>
              <AppSettingsLinkItem isNew />
              <AppSettingsLinkItem isNew={false} />
            </SidebarMenu>
          </div>
        }
        importLine={
          'import { AppSettingsLinkItem } from "@/components/layout/app-settings-link";\n\n<AppSettingsLinkItem isNew onClick={open} />'
        }
      />
      <p className="text-xs text-muted-foreground">
        And the finish line — every step done. The emerald→primary strip is the
        card&apos;s one celebratory moment; note that the progress bar goes
        emerald at 5/5 rather than the destructive red{" "}
        <code className="font-mono">Progress</code> would pick by default, and
        that five done rows read as a completed set because nothing is struck
        through.
      </p>
      <ExampleRow
        preview={
          <div className="max-w-2xl">
            <OnboardingChecklistCard
              org={org}
              steps={[
                { id: "check", done: true },
                { id: "alerts", done: true },
                { id: "report", done: true },
                { id: "statusPage", done: true },
                { id: "team", done: true },
              ]}
              allSet
              onDismiss={() => {}}
            />
          </div>
        }
        importLine={
          "<OnboardingChecklistCard org={org} steps={allDoneSteps} allSet onDismiss={hide} />"
        }
      />
      <CodeSnippet code={snippet} />
    </Section>
  );
}

function MagicWandSection() {
  const snippet = `import { Wand2 } from "lucide-react";

// One-click sensible default, next to the page's primary "New …" action.
// Visible only while the derivation helper says the step is unsatisfied —
// it disappears the instant the resource it offers to create exists.
<Button
  variant="outline"
  onClick={onWandClick}
  disabled={createMutation.isPending}
  data-testid="wand-create-email-alerts"
  aria-label={t("wand.createEmailAlerts")}
>
  {createMutation.isPending ? (
    <Loader2 className="h-4 w-4 animate-spin sm:mr-2" />
  ) : (
    <Wand2 className="h-4 w-4 sm:mr-2" />
  )}
  <span className="hidden sm:inline">{t("wand.createEmailAlerts")}</span>
</Button>`;

  return (
    <Section
      id="magic-wand"
      title="Magic wand"
      description="One-click sensible default for a Getting Started step (spec 2026-08-29-03). Two flavors: DIRECT CREATE for a private, reversible resource whose default is exactly what the backend already seeds (alerts, report) — one click and the resource exists; PREFILL ONLY for a public-facing artifact with a slug (the status page) — the wand fills the form and the operator still clicks Create. Always outline variant with the Wand2 icon, icon-only on mobile. Visibility is derived the same way the checklist itself derives step completion — never a stored flag — so the wand vanishes the moment its step is satisfied, from any source (wand click, manual creation, or an org that was seeded from the start)."
    >
      <div className="flex flex-wrap items-center gap-3">
        <div className="space-y-1">
          <p className="text-xs text-muted-foreground">
            Direct create (enabled, ready to click)
          </p>
          <Button variant="outline" data-testid="wand-create-email-alerts">
            <Wand2 className="h-4 w-4 sm:mr-2" />
            <span className="hidden sm:inline">Set up email alerts for me</span>
          </Button>
        </div>
        <div className="space-y-1">
          <p className="text-xs text-muted-foreground">
            Pending (mutation in flight)
          </p>
          <Button variant="outline" disabled>
            <Loader2 className="h-4 w-4 animate-spin sm:mr-2" />
            <span className="hidden sm:inline">Set up email alerts for me</span>
          </Button>
        </div>
        <div className="space-y-1">
          <p className="text-xs text-muted-foreground">
            Prefill only (status page — form still needs Create)
          </p>
          <Button variant="outline" data-testid="wand-prefill-status-page">
            <Wand2 className="h-4 w-4 sm:mr-2" />
            <span className="hidden sm:inline">Prefill for me</span>
          </Button>
        </div>
      </div>
      <CodeSnippet code={snippet} />
    </Section>
  );
}

// Static fixtures: a generation half-way through, and one that failed.
const designReferenceAIProgress: AIGenerationState = {
  startedAt: 0,
  lastEventAt: 0,
  turn: 3,
  maxTurns: 12,
  steps: [
    { kind: "message", text: "The home page is a sign-in form. Probing the login flow next." },
    { kind: "tool", tool: "fetch_page", url: "https://app.acme.com", status: "up", detail: "statusCode: 200", durationMs: 84, done: true },
    { kind: "tool", tool: "run_script", status: "down", detail: "step: login, failure: drift", durationMs: 2140, done: true },
    { kind: "tool", tool: "run_script", final: true, done: false },
  ],
};

const designReferenceAIFailure: AIGenerationFailed = {
  title: "No script passed its test run",
  code: "AI_GENERATION_FAILED",
  detail: "The AI stopped after 8 turns. The last test run returned down (step: login, failure: assertion).",
  explanation: "The login form answers 401 with these credentials. Check secrets.PASSWORD.",
  lastRun: { status: "down", output: { step: "login", failure: "assertion", statusCode: 401 } },
  lastScript: "var r = http.post(env.BASE_URL + \"/login\", { body: ... });",
  turns: 8,
};

function AIGenerationProgressSection() {
  return (
    <Section
      id="ai-generation-progress"
      title="AI generation progress"
      description="Live view of a streamed AI script generation (POST /checks/ai/generate with Accept: application/x-ndjson): elapsed time, turn counter, what the model says, each page it opens and each script it tests, with a thinking row while the model works. A generation can take minutes, so it is never just a spinner. On failure, AIGenerationFailure shows the reason, the model's last message, the last test run and the last script."
    >
      <div className="grid gap-4 md:grid-cols-2">
        <AIGenerationProgress state={designReferenceAIProgress} running={false} />
        <AIGenerationFailure failure={designReferenceAIFailure} />
      </div>
      <CodeSnippet
        code={`import { AIGenerationFailure, AIGenerationProgress } from "@/components/checks/ai-generation-progress";\nimport { useAIGenerationProgress } from "@/components/checks/use-ai-generation-progress";\n\nconst progress = useAIGenerationProgress();\nprogress.start();\nawait generate.mutateAsync({ ...req, onProgress: progress.onProgress });\n\n<AIGenerationProgress state={progress.state} running={generate.isPending} />\n{failure && <AIGenerationFailure failure={failure} />}`}
      />
    </Section>
  );
}

// --- Dependency tree --------------------------------------------------------
//
// Static sample graph for the catalogue: 5 nodes, one down node with a
// root-cause ring, one rolled-up child, one soft edge. Layout runs through the
// same pure module the page uses, so the sample is exactly what ships.

const DESIGN_REFERENCE_TREE_NODES: GraphNode[] = [
  {
    uid: "chk-edge",
    slug: "edge-gateway",
    name: "edge gateway",
    status: "up",
    type: "http",
    checkGroupUid: "platform",
    enabled: true,
  },
  {
    uid: "chk-api",
    slug: "api-gateway",
    name: "api gateway",
    status: "down",
    statusChangedAt: "2026-12-06T09:30:00Z",
    type: "http",
    checkGroupUid: "platform",
    enabled: true,
    // Root of an open cascade: solid red ring on the canvas, and the panel
    // says so in words.
    openIncident: true,
    incidentRolledUp: false,
  },
  {
    uid: "chk-db",
    slug: "db-primary",
    name: "db primary",
    status: "up",
    type: "tcp",
    checkGroupUid: "platform",
    enabled: true,
    openIncident: true,
    // Down itself, but paging rolls up under api gateway: thin dashed ring.
    incidentRolledUp: true,
  },
  {
    uid: "chk-web",
    slug: "web-app",
    name: "web app",
    status: "up",
    type: "browser",
    checkGroupUid: "platform",
    enabled: true,
  },
  {
    uid: "chk-status",
    slug: "public-status",
    name: "public status page",
    status: "up",
    type: "http",
    enabled: true,
    openIncident: true,
    incidentRolledUp: true,
  },
];

const DESIGN_REFERENCE_TREE_EDGES = [
  { uid: "e1", parentCheckUid: "chk-db", childCheckUid: "chk-api", kind: "hard" },
  { uid: "e2", parentCheckUid: "chk-api", childCheckUid: "chk-web", kind: "hard" },
  { uid: "e3", parentCheckUid: "chk-api", childCheckUid: "chk-edge", kind: "soft" },
  { uid: "e4", parentCheckUid: "chk-api", childCheckUid: "chk-status", kind: "soft" },
];

function DependencyTreeCanvasSection() {
  // ELK-backed, therefore async — the same hook the page uses.
  const { layout } = useDependencyTreeLayout(
    DESIGN_REFERENCE_TREE_NODES,
    DESIGN_REFERENCE_TREE_EDGES,
  );
  const importLine = `import { DependencyTreeCanvas } from "@/components/dependencies/dependency-tree-canvas";
import { useDependencyTreeLayout } from "@/hooks/use-dependency-tree-layout";

// Presentational: the page owns URL state and data, the canvas draws it.
// Health overlay (spec 2026-12-06-01): up = green, down/warning = amber/red +
// "!" glyph, stale = hollow grey. openIncident && !incidentRolledUp draws the
// solid root-cause ring; incidentRolledUp draws the thin dashed rollup ring.
// Soft edges are dashed, hard edges solid. Pan by drag, zoom with the
// buttons or wheel, Up/Down move across ranks, Left/Right within one, Enter
// selects. Routing is ELK's layered algorithm (spec 2026-12-06-01).
const { layout } = useDependencyTreeLayout(nodes, edges);
<DependencyTreeCanvas
  layout={layout}
  nodesByUid={nodesByUid}
  selectedUid={sel}
  focusedUid={focus}
  hiddenByNode={visible.hiddenByNode}
  onSelectNode={(uid) => setParam({ sel: uid ?? undefined })}
  onFocusNode={(uid) => setParam({ focus: uid ?? undefined })}
/>`;
  return (
    <Section
      id="dependency-tree-canvas"
      title="Dependency tree canvas"
      description="Org-wide dependency topology with a live health overlay (dependency tree page, spec 2026-12-06-01). Top-to-bottom layered SVG laid out by ELK (the layered algorithm Mermaid bundles) through lib/dependency-tree-layout.ts: right-angle routes stay clear of the cards, ranks are ordered to minimise crossings, and the result is deterministic. Colour is never the only signal: every status pairs with a glyph, and the two open-incident states differ by ring style (solid root cause vs dashed rollup). Sample below: api gateway is down and is the root of the cascade; public status page and db primary are its rolled-up children; edge gateway hangs off a soft edge. The node data is a fixture at the bottom of this file."
    >
      <ExampleRow
        preview={
          <div className="w-full">
            {layout ? (
              <DependencyTreeCanvas
                layout={layout}
                nodesByUid={
                  new Map(DESIGN_REFERENCE_TREE_NODES.map((n) => [n.uid, n]))
                }
                hiddenByNode={new Map<string, number>()}
                onSelectNode={() => undefined}
                onFocusNode={() => undefined}
              />
            ) : (
              <Skeleton className="h-[420px] w-full rounded-xl" />
            )}
          </div>
        }
        importLine={importLine}
      />
    </Section>
  );
}

function DependencyTreePanelSection() {
  const [open, setOpen] = useState(false);
  const node = DESIGN_REFERENCE_TREE_NODES[1];
  const importLine = `import { DependencyTreePanel } from "@/components/dependencies/dependency-tree-panel";

// Read-only detail panel for the dependency tree page. side = "bottom" on
// phones, "right" from md up (useMediaQuery). Closing clears the \`sel\` URL
// param; "Focus on this node" sets \`focus\`. Every other action is a link:
// the check page, the edit route's ?section=dependencies deep-link, and the
// incidents list filtered to the check.
<DependencyTreePanel
  node={selectedNode}
  org={org}
  open={!!selectedNode}
  side={isDesktop ? "right" : "bottom"}
  focusActive={search.focus === selectedNode.uid}
  onOpenChange={(next) => { if (!next) setParam({ sel: undefined }); }}
  onFocus={(uid) => setParam({ focus: uid })}
  onClearFocus={() => setParam({ focus: undefined })}
/>`;
  return (
    <Section
      id="dependency-tree-panel"
      title="Dependency tree detail panel"
      description="Read-only right-side Sheet behind a node click on the dependency tree page (spec 2026-12-06-01, Detail panel section). Name links to the check, StatusBadge + CheckTypeBadge carry health and identity, a Disabled badge appears only when the check is actually disabled, and last status change renders as a relative TimeAgo. The open-incident line distinguishes root cause from rolled-up paging — the whole point of the feature, said in words and not just ring styles. The button below opens it with the api gateway fixture (root cause of an open cascade)."
    >
      <ExampleRow
        preview={
          <div className="flex flex-wrap items-center gap-2">
            <Button type="button" onClick={() => setOpen(true)}>
              <Crosshair className="mr-2 h-4 w-4" />
              Open detail panel
            </Button>
          </div>
        }
        importLine={importLine}
      />
      <DependencyTreePanel
        node={node}
        org="demo"
        open={open}
        side="right"
        focusActive={false}
        onOpenChange={setOpen}
        onFocus={() => undefined}
        onClearFocus={() => undefined}
      />
    </Section>
  );
}
