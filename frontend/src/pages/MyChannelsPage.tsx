import { useMemo, useState } from "react";
import { useListMyChannels } from "../lib/queries/myChannels";
import { useListMyDevices } from "../lib/queries/myDevices";
import { Button } from "../lib/ui/Button";
import { Card, CardBody, CardHeader, CardTitle } from "../lib/ui/Card";
import { DeployDialog } from "../lib/ui/DeployDialog";
import { DownloadDialog } from "../lib/ui/DownloadDialog";
import { StatePanel } from "../lib/ui/StatePanel";
import { formatTimestamp } from "../lib/format";
import type { Listing } from "../lib/api/types";

// MyChannelsPage groups the user's available releases by channel,
// the admin-curated container that decides what's reachable. The
// flat /me/listings view stays around for cross-channel browsing
// — this is the channel-first navigation surface that closes
// slice-8.1 grumpy-review finding #7.
export function MyChannelsPage() {
  const { data, isLoading, isError, error } = useListMyChannels();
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

  if (isLoading) {
    return <StatePanel kind="loading" />;
  }
  if (isError) {
    return <StatePanel kind="error" error={error} message="Failed to load channels." />;
  }
  if (!data?.items.length) {
    return (
      <StatePanel
        kind="empty"
        message="You aren't subscribed to any release channels yet. Your admin curates which channels you see."
      />
    );
  }

  return (
    <div className="flex flex-col gap-4">
      {data.items.map((item) => (
        <Card key={item.channel.id}>
          <CardHeader>
            <CardTitle>{item.channel.name}</CardTitle>
            {item.channel.description ? (
              <p className="text-xs text-slate-500 dark:text-slate-400">
                {item.channel.description}
              </p>
            ) : null}
          </CardHeader>
          <CardBody className="p-0">
            {item.listings.length === 0 ? (
              <div className="p-6 text-center text-sm text-slate-500">
                Nothing in this channel matches your devices yet.
              </div>
            ) : (
              <ul className="divide-y divide-slate-100 dark:divide-slate-800">
                {item.listings.map((l) => (
                  <li key={l.id} className="p-4">
                    <div className="flex flex-wrap items-baseline justify-between gap-3">
                      <div className="flex flex-wrap items-baseline gap-3">
                        <h3 className="text-sm font-semibold text-slate-900 dark:text-slate-100">
                          {l.name}
                        </h3>
                        <span className="text-xs text-slate-500 dark:text-slate-400">
                          updated {formatTimestamp(l.updated_at)}
                        </span>
                      </div>
                      <div className="flex items-center gap-2">
                        <Button size="sm" variant="secondary" onClick={() => setDownloadTarget(l)}>
                          Download
                        </Button>
                        <Button size="sm" onClick={() => setDeployTarget(l)}>
                          Deploy
                        </Button>
                      </div>
                    </div>
                    <div className="mt-1 text-xs text-slate-500 dark:text-slate-400">
                      Mender release{" "}
                      <code className="font-mono">{l.mender_release_name}</code> · device types{" "}
                      {l.device_types.length ? (
                        <code className="font-mono">{l.device_types.join(", ")}</code>
                      ) : (
                        <span>—</span>
                      )}
                    </div>
                    {l.description ? (
                      <p className="mt-3 whitespace-pre-wrap text-sm text-slate-700 dark:text-slate-200">
                        {l.description}
                      </p>
                    ) : null}
                    {l.changelog ? (
                      <details className="mt-2">
                        <summary className="cursor-pointer text-xs text-slate-500 hover:text-slate-700 dark:text-slate-400 dark:hover:text-slate-200">
                          Changelog
                        </summary>
                        <pre className="mt-2 whitespace-pre-wrap rounded-md bg-slate-100 p-2 text-xs dark:bg-slate-950">
                          {l.changelog}
                        </pre>
                      </details>
                    ) : null}
                  </li>
                ))}
              </ul>
            )}
          </CardBody>
        </Card>
      ))}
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
