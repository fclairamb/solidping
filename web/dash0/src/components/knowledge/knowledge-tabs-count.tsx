import { useToValidate } from "@/api/knowledge";
import { CheckTabs, GroupTabs } from "@/components/knowledge/knowledge-tabs";

// The tab bars with the count of agent notes to validate (spec 2026-12-11-12).
// The scope takes a uid or a slug, as the knowledge API does.

type Active = "main" | "knowledge";

export function CheckTabsWithCount({
  org,
  checkUid,
  active,
}: {
  org: string;
  checkUid: string;
  active: Active;
}) {
  const { data } = useToValidate(org, { scopeType: "check", scopeUid: checkUid });
  return <CheckTabs org={org} checkUid={checkUid} active={active} toValidate={data?.data.length} />;
}

export function GroupTabsWithCount({ org, uid, active }: { org: string; uid: string; active: Active }) {
  const { data } = useToValidate(org, { scopeType: "group", scopeUid: uid });
  return <GroupTabs org={org} uid={uid} active={active} toValidate={data?.data.length} />;
}
