import { Fragment, useCallback, useEffect, useRef, useState } from "react";
import { Link, useLocation, useNavigate } from "@tanstack/react-router";
import { useTranslation } from "react-i18next";
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectLabel,
  SelectSeparator,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";

export interface Tab {
  label: string;
  path: string;
  badge?: number;
  /** Heading of the section the tab sits under in the phone picker. */
  group?: string;
}

interface TabGroup {
  label?: string;
  tabs: Tab[];
}

// Groups in order of first appearance; tabs without a group form unlabelled
// groups of their own, so a tab row without groups is one plain list.
function groupTabs(tabs: Tab[]): TabGroup[] {
  const groups: TabGroup[] = [];
  for (const tab of tabs) {
    const last = groups[groups.length - 1];
    const existing = tab.group ? groups.find((g) => g.label === tab.group) : undefined;
    if (existing) {
      existing.tabs.push(tab);
    } else if (!tab.group && last && !last.label) {
      last.tabs.push(tab);
    } else {
      groups.push({ label: tab.group, tabs: [tab] });
    }
  }
  return groups;
}

function TabBadge({ tab }: { tab: Tab }) {
  if (tab.badge === undefined || tab.badge <= 0) {
    return null;
  }
  return (
    <span
      data-testid={`tab-badge-${tab.path.split("/").pop()}`}
      className="inline-flex items-center justify-center rounded-full bg-primary text-primary-foreground text-xs px-1.5 min-w-[1.25rem] h-5"
    >
      {tab.badge}
    </span>
  );
}

/**
 * Section navigation for a layout with sub-pages (Server, Organization,
 * Account). Below `sm` it is a full-width picker, so a long list never hides
 * off-screen; from `sm` up it is a tab row that scrolls sideways, with fade
 * edges showing that more tabs are out of view.
 */
export function TabNav({ tabs, org }: { tabs: Tab[]; org: string }) {
  const { t } = useTranslation("nav");
  const location = useLocation();
  const navigate = useNavigate();

  const isActive = (tab: Tab) => location.pathname.startsWith(tab.path.replace("$org", org));
  const active = tabs.find(isActive);
  const groups = groupTabs(tabs);

  return (
    <>
      <div className="sm:hidden">
        <Select
          value={active?.path ?? ""}
          onValueChange={(path) => navigate({ to: path, params: { org } })}
        >
          <SelectTrigger
            className="h-11 text-[15px] font-medium"
            aria-label={t("section", "Section")}
            data-testid="tab-nav-picker"
          >
            <SelectValue placeholder={t("section", "Section")} />
          </SelectTrigger>
          <SelectContent className="max-h-[70vh]">
            {groups.map((group, index) => (
              <Fragment key={group.label ?? `group-${index}`}>
                {index > 0 && <SelectSeparator />}
                <SelectGroup>
                  {group.label && (
                    <SelectLabel className="text-xs font-semibold uppercase tracking-wide text-muted-foreground">
                      {group.label}
                    </SelectLabel>
                  )}
                  {group.tabs.map((tab) => (
                    <SelectItem
                      key={tab.path}
                      value={tab.path}
                      className="h-11"
                      data-testid={`tab-nav-option-${tab.path.split("/").pop()}`}
                    >
                      <span className="flex items-center gap-1.5">
                        <span>{tab.label}</span>
                        <TabBadge tab={tab} />
                      </span>
                    </SelectItem>
                  ))}
                </SelectGroup>
              </Fragment>
            ))}
          </SelectContent>
        </Select>
      </div>
      <ScrollingTabRow tabs={tabs} org={org} isActive={isActive} activePath={active?.path} />
    </>
  );
}

function ScrollingTabRow({
  tabs,
  org,
  isActive,
  activePath,
}: {
  tabs: Tab[];
  org: string;
  isActive: (tab: Tab) => boolean;
  activePath?: string;
}) {
  const navRef = useRef<HTMLElement>(null);
  const [fade, setFade] = useState({ left: false, right: false });

  const updateFade = useCallback(() => {
    const el = navRef.current;
    if (!el) return;
    const left = el.scrollLeft > 1;
    const right = el.scrollLeft + el.clientWidth < el.scrollWidth - 1;
    setFade((prev) => (prev.left === left && prev.right === right ? prev : { left, right }));
  }, []);

  useEffect(() => {
    const el = navRef.current;
    if (!el) return;
    updateFade();
    if (typeof ResizeObserver === "undefined") return;
    const observer = new ResizeObserver(updateFade);
    observer.observe(el);
    return () => observer.disconnect();
  }, [updateFade, tabs.length]);

  // Keep the active tab in view when the row is wider than its box. Only the
  // row scrolls: scrollIntoView would also scroll every ancestor, shifting the
  // whole page sideways.
  useEffect(() => {
    const nav = navRef.current;
    const el = nav?.querySelector<HTMLElement>('[aria-current="page"]');
    if (!nav || !el) return;
    const left = el.offsetLeft - nav.offsetLeft;
    const right = left + el.offsetWidth;
    if (left < nav.scrollLeft) {
      nav.scrollLeft = left;
    } else if (right > nav.scrollLeft + nav.clientWidth) {
      nav.scrollLeft = right - nav.clientWidth;
    }
    updateFade();
  }, [activePath, updateFade]);

  return (
    // contain:inline-size stops the row's full width from leaking into the
    // layout's min-content width: without it a long row widened <main> past
    // the screen next to the sidebar instead of scrolling.
    <div className="relative hidden [contain:inline-size] sm:block">
      <nav
        ref={navRef}
        onScroll={updateFade}
        className="flex gap-4 overflow-x-auto border-b [scrollbar-width:none] [&::-webkit-scrollbar]:hidden"
        data-testid="tab-nav"
      >
        {tabs.map((tab) => {
          const active = isActive(tab);
          return (
            <Link
              key={tab.path}
              to={tab.path}
              params={{ org }}
              aria-current={active ? "page" : undefined}
              data-testid={`tab-nav-link-${tab.path.split("/").pop()}`}
              className={`shrink-0 whitespace-nowrap pb-2 text-sm font-medium border-b-2 -mb-px transition-colors flex items-center gap-1.5 ${
                active
                  ? "border-primary text-primary"
                  : "border-transparent text-muted-foreground hover:text-foreground"
              }`}
            >
              <span>{tab.label}</span>
              <TabBadge tab={tab} />
            </Link>
          );
        })}
      </nav>
      {fade.left && (
        <div
          aria-hidden="true"
          data-testid="tab-nav-fade-left"
          className="pointer-events-none absolute inset-y-0 left-0 w-10 bg-gradient-to-r from-background to-transparent"
        />
      )}
      {fade.right && (
        <div
          aria-hidden="true"
          data-testid="tab-nav-fade-right"
          className="pointer-events-none absolute inset-y-0 right-0 w-10 bg-gradient-to-l from-background to-transparent"
        />
      )}
    </div>
  );
}
