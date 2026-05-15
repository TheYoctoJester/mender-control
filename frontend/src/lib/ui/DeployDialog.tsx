import { useEffect, useMemo, useState } from "react";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { useLocation, useNavigate } from "react-router-dom";
import { useListDevices } from "../queries/devices";
import { useListMyDevices } from "../queries/myDevices";
import { useCreateDeployment } from "../queries/deployments";
import { ApiError } from "../api/client";
import { Button } from "./Button";
import { Dialog } from "./Dialog";
import { Field, Input } from "./Input";
import type { Listing, DeviceListItem } from "../api/types";

const schema = z.object({
  name: z.string().min(1).max(256),
});

type Values = z.infer<typeof schema>;

type Props = {
  open: boolean;
  onClose: () => void;
  release: Listing | null;
  // preselectedDeviceIDs seeds the picker selection when the
  // dialog opens. Used by the "deploy from group" shortcut, which
  // pre-fills the group's current device set. Intersected with the
  // compatible-device subset on each open; mismatched ids are
  // silently dropped because the API would reject them anyway.
  preselectedDeviceIDs?: string[];
};

// DeployDialog runs the "create a deployment" flow for both admins
// and end users. The device picker is filtered by the listing's
// device_types — the API rejects mismatched targets too, but
// pre-filtering keeps the UI honest. The picker source and the
// post-deploy redirect both follow the *current shell* (URL
// prefix), so an admin previewing /me/* deploys against the
// end-user device list, and an org admin in /listings deploys
// against the admin device list scoped server-side to their orgs.
export function DeployDialog({ open, onClose, release, preselectedDeviceIDs }: Props) {
  const navigate = useNavigate();
  const location = useLocation();
  // The picker source uses the *current shell* rather than the
  // caller's global role: an admin in /me/* gets the end-user
  // device list (matches what they're previewing), an org admin
  // in /listings (admin shell) gets the admin /devices list which
  // the API scopes to their orgs server-side.
  const inEndUserShell = location.pathname.startsWith("/me");
  const isAdmin = !inEndUserShell;
  const create = useCreateDeployment();

  // Bumped from 200 to 2000 — the previous cap silently truncated
  // the picker on any fleet larger than that, which is well within
  // v1's deployment.DefaultMaxDevices ceiling. The picker still
  // shows a caption when the response is paginated so an admin
  // doesn't get a partial list without realising it.
  const devicePageSize = 2000;
  const adminDevices = useListDevices({ page_size: devicePageSize });
  const myDevices = useListMyDevices({ page_size: devicePageSize });
  const devicesQuery = isAdmin ? adminDevices : myDevices;
  const allDevices = useMemo(
    () => devicesQuery.data?.items ?? [],
    [devicesQuery.data?.items],
  );
  const moreAvailable = !!devicesQuery.data?.next_cursor;

  const compatibleDevices = useMemo(
    () => filterByDeviceTypes(allDevices, release?.device_types ?? []),
    [allDevices, release?.device_types],
  );

  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [serverError, setServerError] = useState<string | null>(null);

  const form = useForm<Values>({
    resolver: zodResolver(schema),
    defaultValues: { name: "" },
  });

  useEffect(() => {
    if (open && release) {
      form.reset({ name: defaultName(release) });
      // Seed the picker from preselectedDeviceIDs, intersected with
      // the compatible-device set so a mixed-type group doesn't
      // try to deploy to a device the listing can't target. The
      // intersection is recomputed once the devices query lands
      // (see the second effect below).
      const want = new Set(preselectedDeviceIDs ?? []);
      if (want.size === 0) {
        setSelected(new Set());
      } else {
        const compatibleIDs = new Set(compatibleDevices.map((d) => d.id));
        const initial = new Set<string>();
        for (const id of want) {
          if (compatibleIDs.has(id)) initial.add(id);
        }
        setSelected(initial);
      }
      setServerError(null);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, release?.id]);

  // When the devices query lands after the dialog already opened,
  // re-apply the preselected ∩ compatible intersection so the
  // picker reflects the freshly arrived rows. Idempotent for
  // already-selected ids the user might have toggled.
  useEffect(() => {
    if (!open || !preselectedDeviceIDs?.length) return;
    if (devicesQuery.isLoading) return;
    const want = new Set(preselectedDeviceIDs);
    const compatibleIDs = new Set(compatibleDevices.map((d) => d.id));
    setSelected((prev) => {
      const next = new Set(prev);
      for (const id of want) {
        if (compatibleIDs.has(id)) next.add(id);
      }
      return next;
    });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, devicesQuery.isLoading, release?.id]);

  function toggle(id: string) {
    setSelected((prev) => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  }

  function selectAll() {
    setSelected(new Set(compatibleDevices.map((d) => d.id)));
  }

  function clearAll() {
    setSelected(new Set());
  }

  async function onSubmit(values: Values) {
    if (!release) return;
    if (selected.size === 0) {
      setServerError("Pick at least one device.");
      return;
    }
    setServerError(null);
    try {
      const detail = await create.mutateAsync({
        name: values.name,
        release_id: release.id,
        device_ids: Array.from(selected),
      });
      onClose();
      // Land in whichever shell the caller deployed from. Using
      // the URL prefix (instead of the caller's role) keeps the
      // post-deploy detail page consistent with the page the
      // dialog was opened from — works for org admins in /listings,
      // for admins in /me/listings, and for plain end users.
      const detailPath = inEndUserShell
        ? `/me/deployments/${detail.deployment.id}`
        : `/deployments/${detail.deployment.id}`;
      navigate(detailPath);
    } catch (err) {
      if (err instanceof ApiError) {
        setServerError(err.message || "Could not create deployment.");
        return;
      }
      setServerError("Could not create deployment. Network error?");
    }
  }

  if (!release) return null;

  return (
    <Dialog
      open={open}
      onOpenChange={(o) => {
        if (!o) onClose();
      }}
      title={`Deploy ${release.name}`}
      description={`Mender release ${release.mender_release_name}. Select the devices to roll this out to.`}
    >
      <form className="flex flex-col gap-3" onSubmit={form.handleSubmit(onSubmit)} noValidate>
        <Field
          label="Deployment name"
          htmlFor="dd-name"
          hint="Free-form label for this rollout (visible in the deployment list)."
          error={form.formState.errors.name?.message}
        >
          <Input id="dd-name" {...form.register("name")} />
        </Field>
        <div className="flex flex-col gap-2">
          <div className="flex items-center justify-between text-xs">
            <div className="text-slate-500 dark:text-slate-400">
              {compatibleDevices.length} compatible device
              {compatibleDevices.length === 1 ? "" : "s"} ·{" "}
              <strong>{selected.size}</strong> selected
              {moreAvailable ? (
                <>
                  {" "}
                  <span className="text-amber-700 dark:text-amber-300">
                    (showing the first {devicePageSize}; narrow your search to see the rest)
                  </span>
                </>
              ) : null}
            </div>
            <div className="flex items-center gap-2">
              <button
                type="button"
                className="text-slate-600 hover:underline disabled:opacity-50 dark:text-slate-300"
                onClick={selectAll}
                disabled={!compatibleDevices.length}
              >
                Select all
              </button>
              <span className="text-slate-300 dark:text-slate-700">·</span>
              <button
                type="button"
                className="text-slate-600 hover:underline disabled:opacity-50 dark:text-slate-300"
                onClick={clearAll}
                disabled={!selected.size}
              >
                Clear
              </button>
            </div>
          </div>
          <div className="max-h-64 overflow-y-auto rounded-md border border-slate-200 dark:border-slate-800">
            {devicesQuery.isLoading ? (
              <div className="p-4 text-center text-xs text-slate-500">Loading devices…</div>
            ) : !compatibleDevices.length ? (
              <div className="p-4 text-center text-xs text-slate-500">
                {release?.device_types.length
                  ? `No compatible devices (${release?.device_types.join(", ")}).`
                  : "No devices available."}
              </div>
            ) : (
              <ul className="divide-y divide-slate-100 dark:divide-slate-800">
                {compatibleDevices.map((d) => (
                  <li key={d.id} className="flex items-center gap-3 px-3 py-2">
                    <input
                      type="checkbox"
                      className="h-4 w-4"
                      checked={selected.has(d.id)}
                      onChange={() => toggle(d.id)}
                      id={`dd-d-${d.id}`}
                    />
                    <label
                      htmlFor={`dd-d-${d.id}`}
                      className="flex flex-1 flex-wrap items-baseline gap-2 text-xs"
                    >
                      <code className="font-mono">{d.id.slice(0, 8)}…</code>
                      <span className="text-slate-500 dark:text-slate-400">{d.device_type}</span>
                      <span className="text-slate-500 dark:text-slate-400">
                        {d.installed_artifact || "no artifact yet"}
                      </span>
                    </label>
                  </li>
                ))}
              </ul>
            )}
          </div>
        </div>
        {serverError ? (
          <div className="rounded-md border border-red-300 bg-red-50 p-2 text-xs text-red-700 dark:border-red-900 dark:bg-red-950 dark:text-red-300">
            {serverError}
          </div>
        ) : null}
        <div className="flex items-center justify-end gap-2 pt-1">
          <Button type="button" variant="secondary" onClick={onClose}>
            Cancel
          </Button>
          <Button type="submit" disabled={create.isPending || selected.size === 0}>
            {create.isPending ? "Starting…" : `Deploy to ${selected.size}`}
          </Button>
        </div>
      </form>
    </Dialog>
  );
}

function defaultName(release: Listing): string {
  const date = new Date().toISOString().slice(0, 10);
  return `${release.name} — ${date}`;
}

function filterByDeviceTypes(devices: DeviceListItem[], types: string[]): DeviceListItem[] {
  if (!types.length) return devices;
  const set = new Set(types);
  return devices.filter((d) => set.has(d.device_type));
}
