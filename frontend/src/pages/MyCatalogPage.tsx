import { useState } from "react";
import { useListMyCatalog } from "../lib/queries/myCatalog";
import { Button } from "../lib/ui/Button";
import { Card, CardBody, CardHeader, CardTitle } from "../lib/ui/Card";
import { DeployDialog } from "../lib/ui/DeployDialog";
import { Pill } from "../lib/ui/Status";
import { formatTimestamp } from "../lib/format";
import type { CatalogChannel, CatalogEntry } from "../lib/api/types";

const channelTone: Record<CatalogChannel, "neutral" | "success" | "warning"> = {
  stable: "success",
  beta: "warning",
  internal: "neutral",
};

export function MyCatalogPage() {
  const { data, isLoading, isError, error } = useListMyCatalog({ page_size: 50 });
  const [deployTarget, setDeployTarget] = useState<CatalogEntry | null>(null);

  return (
    <div className="flex flex-col gap-4">
      <Card>
        <CardHeader>
          <CardTitle>Available releases</CardTitle>
          <p className="text-xs text-slate-500 dark:text-slate-400">
            Releases published by your admin that are compatible with at least one of your
            devices.
          </p>
        </CardHeader>
        <CardBody className="p-0">
          {isLoading ? (
            <div className="p-8 text-center text-sm text-slate-500">Loading…</div>
          ) : isError ? (
            <div className="p-8 text-center text-sm text-red-600">
              {(error as Error)?.message ?? "Failed to load catalog."}
            </div>
          ) : !data?.items.length ? (
            <div className="p-8 text-center text-sm text-slate-500">
              Nothing's available for your devices yet. Your admin curates which releases show
              up here.
            </div>
          ) : (
            <ul className="divide-y divide-slate-100 dark:divide-slate-800">
              {data.items.map((e) => (
                <li key={e.id} className="p-4">
                  <div className="flex flex-wrap items-baseline justify-between gap-3">
                    <div className="flex flex-wrap items-baseline gap-3">
                      <h3 className="text-sm font-semibold text-slate-900 dark:text-slate-100">
                        {e.name}
                      </h3>
                      <Pill tone={channelTone[e.channel]}>{e.channel}</Pill>
                      <span className="text-xs text-slate-500 dark:text-slate-400">
                        published {formatTimestamp(e.published_at)}
                      </span>
                    </div>
                    <Button size="sm" onClick={() => setDeployTarget(e)}>
                      Deploy
                    </Button>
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
        entry={deployTarget}
        onClose={() => setDeployTarget(null)}
      />
    </div>
  );
}
