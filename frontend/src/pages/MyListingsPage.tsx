import { useMemo, useState } from "react";
import { useListMyListings } from "../lib/queries/myListings";
import { useListMyDevices } from "../lib/queries/myDevices";
import { Button } from "../lib/ui/Button";
import { Card, CardBody, CardHeader, CardTitle } from "../lib/ui/Card";
import { DeployDialog } from "../lib/ui/DeployDialog";
import { DownloadDialog } from "../lib/ui/DownloadDialog";
import { StatePanel } from "../lib/ui/StatePanel";
import { formatTimestamp } from "../lib/format";
import type { Listing } from "../lib/api/types";

export function MyListingsPage() {
  const { data, isLoading, isError, error } = useListMyListings({ page_size: 50 });
  const myDevices = useListMyDevices({ page_size: 200 });
  const ownedDeviceTypes = useMemo(
    () =>
      Array.from(
        new Set((myDevices.data?.items ?? []).map((d) => d.device_type).filter(Boolean)),
      ),
    [myDevices.data?.items],
  );
  const [deployTarget, setDeployTarget] = useState<Listing | null>(null);
  const [downloadTarget, setDownloadTarget] = useState<Listing | null>(null);

  return (
    <div className="flex flex-col gap-4">
      <Card>
        <CardHeader>
          <CardTitle>Available releases</CardTitle>
          <p className="text-xs text-slate-500 dark:text-slate-400">
            Releases reachable through any channel you're subscribed to and compatible with at
            least one of your devices.
          </p>
        </CardHeader>
        <CardBody className="p-0">
          {isLoading ? (
            <StatePanel kind="loading" />
          ) : isError ? (
            <StatePanel kind="error" error={error} message="Failed to load channel." />
          ) : !data?.items.length ? (
            <StatePanel
              kind="empty"
              message="Nothing's available for your devices yet. Your admin curates which releases show up here."
            />
          ) : (
            <ul className="divide-y divide-slate-100 dark:divide-slate-800">
              {data.items.map((e) => (
                <li key={e.id} className="p-4">
                  <div className="flex flex-wrap items-baseline justify-between gap-3">
                    <div className="flex flex-wrap items-baseline gap-3">
                      <h3 className="text-sm font-semibold text-slate-900 dark:text-slate-100">
                        {e.name}
                      </h3>
                      <span className="text-xs text-slate-500 dark:text-slate-400">
                        updated {formatTimestamp(e.updated_at)}
                      </span>
                    </div>
                    <div className="flex items-center gap-2">
                      <Button size="sm" variant="secondary" onClick={() => setDownloadTarget(e)}>
                        Download
                      </Button>
                      <Button size="sm" onClick={() => setDeployTarget(e)}>
                        Deploy
                      </Button>
                    </div>
                  </div>
                  <div className="mt-1 text-xs text-slate-500 dark:text-slate-400">
                    Mender release{" "}
                    <code className="font-mono">{e.mender_release_name}</code> · device types{" "}
                    {e.device_types.length ? (
                      <code className="font-mono">{e.device_types.join(", ")}</code>
                    ) : (
                      <span>—</span>
                    )}
                  </div>
                  {e.description ? (
                    <p className="mt-3 whitespace-pre-wrap text-sm text-slate-700 dark:text-slate-200">
                      {e.description}
                    </p>
                  ) : null}
                  {e.changelog ? (
                    <details className="mt-2">
                      <summary className="cursor-pointer text-xs text-slate-500 hover:text-slate-700 dark:text-slate-400 dark:hover:text-slate-200">
                        Changelog
                      </summary>
                      <pre className="mt-2 whitespace-pre-wrap rounded-md bg-slate-100 p-2 text-xs dark:bg-slate-950">
                        {e.changelog}
                      </pre>
                    </details>
                  ) : null}
                </li>
              ))}
            </ul>
          )}
        </CardBody>
      </Card>
      <DeployDialog
        open={deployTarget != null}
        release={deployTarget}
        onClose={() => setDeployTarget(null)}
      />
      <DownloadDialog
        open={downloadTarget != null}
        release={downloadTarget}
        scope="me"
        ownedDeviceTypes={ownedDeviceTypes}
        onClose={() => setDownloadTarget(null)}
      />
    </div>
  );
}
