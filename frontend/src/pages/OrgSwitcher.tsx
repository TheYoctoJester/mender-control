import { useMemo } from "react";
import { useAuth } from "../lib/auth/hooks";
import { useCurrentOrg } from "../lib/org/context";
import { useListOrganizations, useMyOrganizations } from "../lib/queries/organizations";
import { Button } from "../lib/ui/Button";
import {
  Menu,
  MenuContent,
  MenuLabel,
  MenuRadioGroup,
  MenuRadioItem,
  MenuSeparator,
  MenuTrigger,
} from "../lib/ui/Menu";

const ALL = "__all__";

// OrgSwitcher is the admin-shell header control for narrowing the view
// to a single organization. Platform admins choose from every org;
// org admins/members choose from the orgs they belong to. The choice
// is a UX scope hint persisted by CurrentOrgProvider; pages that honour
// it (e.g. Devices) pass `organization_id` to their queries. Hidden
// when the caller has only one (or no) org to switch between.
export function OrgSwitcher() {
  const { user } = useAuth();
  const { currentOrgID, setCurrentOrgID } = useCurrentOrg();
  const isPlatformAdmin = user?.role === "platform_admin";

  // Both hooks must be called unconditionally (rules of hooks); only
  // the role-appropriate one's data is read. For a non-platform-admin
  // the all-orgs query 403s and is ignored.
  const allOrgs = useListOrganizations();
  const myOrgs = useMyOrganizations();

  const options = useMemo<{ id: string; name: string }[]>(() => {
    if (isPlatformAdmin) {
      return (allOrgs.data?.items ?? []).map((o) => ({ id: o.id, name: o.name }));
    }
    return (myOrgs.data?.items ?? []).map((o) => ({ id: o.organization_id, name: o.name }));
  }, [isPlatformAdmin, allOrgs.data?.items, myOrgs.data?.items]);

  if (options.length < 2) {
    return null;
  }

  const currentName = currentOrgID
    ? (options.find((o) => o.id === currentOrgID)?.name ?? "Unknown organization")
    : "All organizations";

  return (
    <Menu>
      <MenuTrigger asChild>
        <Button variant="secondary" size="sm">
          {currentName}
        </Button>
      </MenuTrigger>
      <MenuContent align="start">
        <MenuLabel>Organization scope</MenuLabel>
        <MenuRadioGroup
          value={currentOrgID ?? ALL}
          onValueChange={(v) => setCurrentOrgID(v === ALL ? null : v)}
        >
          <MenuRadioItem value={ALL}>All organizations</MenuRadioItem>
          <MenuSeparator />
          {options.map((o) => (
            <MenuRadioItem key={o.id} value={o.id}>
              {o.name}
            </MenuRadioItem>
          ))}
        </MenuRadioGroup>
      </MenuContent>
    </Menu>
  );
}
