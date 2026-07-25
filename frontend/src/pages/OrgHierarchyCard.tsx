import { useEffect, useMemo, useState } from "react";
import { Link } from "react-router-dom";
import { ReactFlow, Background, type Edge, type Node } from "@xyflow/react";
import "@xyflow/react/dist/style.css";
import ELK from "elkjs/lib/elk.bundled.js";
import {
  useAddOrgParent,
  useCreateSubOrg,
  useOrgChildren,
  useOrgDescendants,
  useOrgParents,
  useRemoveOrgParent,
} from "../lib/queries/orgHierarchy";
import { useListOrganizations } from "../lib/queries/organizations";
import type { OrgRef } from "../lib/api/types";
import { Button } from "../lib/ui/Button";
import { Card, CardBody, CardHeader, CardTitle } from "../lib/ui/Card";
import { useConfirm } from "../lib/ui/ConfirmDialog";
import { Dialog } from "../lib/ui/Dialog";
import { Field, Input, Select } from "../lib/ui/Input";
import { StatePanel } from "../lib/ui/StatePanel";
import { ApiError } from "../lib/api/client";
import { useOrgCan } from "../lib/auth/hooks";
import { Cap } from "../lib/auth/capabilities";

const elk = new ELK();
const NODE_W = 168;
const NODE_H = 44;

type PositionedNode = Node & { data: { label: string } };

// layoutGraph runs elk's layered layout and returns react-flow nodes
// with absolute positions plus the edges.
async function layoutGraph(
  nodes: { id: string; label: string; kind: "self" | "parent" | "child" }[],
  edges: { source: string; target: string }[],
): Promise<{ nodes: PositionedNode[]; edges: Edge[] }> {
  const graph = {
    id: "root",
    layoutOptions: {
      "elk.algorithm": "layered",
      "elk.direction": "DOWN",
      "elk.spacing.nodeNode": "36",
      "elk.layered.spacing.nodeNodeBetweenLayers": "64",
    },
    children: nodes.map((n) => ({ id: n.id, width: NODE_W, height: NODE_H })),
    edges: edges.map((e, i) => ({ id: `e${i}`, sources: [e.source], targets: [e.target] })),
  };
  const res = await elk.layout(graph);
  const pos = new Map((res.children ?? []).map((c) => [c.id, c]));
  return {
    nodes: nodes.map((n) => {
      const p = pos.get(n.id);
      return {
        id: n.id,
        position: { x: p?.x ?? 0, y: p?.y ?? 0 },
        data: { label: n.label },
        draggable: false,
        connectable: false,
        selectable: false,
        style: {
          width: NODE_W,
          height: NODE_H,
          fontSize: 12,
          borderRadius: 8,
          border: n.kind === "self" ? "2px solid #2563eb" : "1px solid #94a3b8",
          background: n.kind === "self" ? "#eff6ff" : "#ffffff",
          color: "#0f172a",
          display: "flex",
          alignItems: "center",
          justifyContent: "center",
        } as React.CSSProperties,
      };
    }),
    edges: edges.map((e, i) => ({ id: `e${i}`, source: e.source, target: e.target })),
  };
}

// OrgHierarchyCard visualises an org's direct parents and children and
// provides the graph-mutation controls (create sub-org, add/detach
// parent). The full DAG is not drawn — a focused parents/self/children
// view keeps arbitrary multi-parent graphs legible.
export function OrgHierarchyCard({ orgID, orgName }: { orgID: string; orgName: string }) {
  const orgCan = useOrgCan(orgID);
  const canReparent = orgCan(Cap.OrgReparent);
  const canCreateSubOrg = orgCan(Cap.OrgCreateSubOrg);
  const parents = useOrgParents(orgID);
  const children = useOrgChildren(orgID);
  const [flow, setFlow] = useState<{ nodes: PositionedNode[]; edges: Edge[] }>({ nodes: [], edges: [] });
  const [subOrgOpen, setSubOrgOpen] = useState(false);
  const [addParentOpen, setAddParentOpen] = useState(false);

  const ready = parents.data && children.data;

  useEffect(() => {
    if (!ready) return;
    const nodes = [
      { id: orgID, label: orgName, kind: "self" as const },
      ...parents.data!.items.map((p) => ({ id: p.id, label: p.name, kind: "parent" as const })),
      ...children.data!.items.map((c) => ({ id: c.id, label: c.name, kind: "child" as const })),
    ];
    const edges = [
      ...parents.data!.items.map((p) => ({ source: p.id, target: orgID })),
      ...children.data!.items.map((c) => ({ source: orgID, target: c.id })),
    ];
    let cancelled = false;
    void layoutGraph(nodes, edges).then((laid) => {
      if (!cancelled) setFlow(laid);
    });
    return () => {
      cancelled = true;
    };
  }, [ready, orgID, orgName, parents.data, children.data]);

  return (
    <Card>
      <CardHeader>
        <div className="flex items-center justify-between">
          <CardTitle>Hierarchy</CardTitle>
          <div className="flex gap-2">
            {canReparent ? (
              <Button size="sm" variant="secondary" onClick={() => setAddParentOpen(true)}>
                Add parent
              </Button>
            ) : null}
            {canCreateSubOrg ? (
              <Button size="sm" onClick={() => setSubOrgOpen(true)}>
                New sub-org
              </Button>
            ) : null}
          </div>
        </div>
      </CardHeader>
      <CardBody>
        {!ready ? (
          <StatePanel kind="loading" />
        ) : parents.data!.items.length === 0 && children.data!.items.length === 0 ? (
          <StatePanel kind="empty" message="This organization has no parents or sub-organizations yet." />
        ) : (
          <div style={{ height: 320 }} className="rounded-md border border-slate-200 dark:border-slate-700">
            <ReactFlow
              nodes={flow.nodes}
              edges={flow.edges}
              fitView
              nodesDraggable={false}
              nodesConnectable={false}
              elementsSelectable={false}
              panOnScroll={false}
              zoomOnScroll={false}
              proOptions={{ hideAttribution: true }}
            >
              <Background />
            </ReactFlow>
          </div>
        )}

        {ready && parents.data!.items.length > 0 ? (
          <ParentsList orgID={orgID} parents={parents.data!.items} canDetach={canReparent} />
        ) : null}
      </CardBody>

      {subOrgOpen ? <SubOrgDialog parentID={orgID} onClose={() => setSubOrgOpen(false)} /> : null}
      {addParentOpen ? (
        <AddParentDialog orgID={orgID} onClose={() => setAddParentOpen(false)} />
      ) : null}
    </Card>
  );
}

function ParentsList({
  orgID,
  parents,
  canDetach,
}: {
  orgID: string;
  parents: OrgRef[];
  canDetach: boolean;
}) {
  const remove = useRemoveOrgParent();
  const confirm = useConfirm();
  const [error, setError] = useState<string | null>(null);

  async function detach(p: OrgRef) {
    setError(null);
    const ok = await confirm({
      title: `Detach parent “${p.name}”?`,
      body: "Members who reached this org only through that parent will lose access.",
      confirmLabel: "Detach",
      tone: "danger",
    });
    if (!ok) return;
    try {
      await remove.mutateAsync({ orgID, parentID: p.id });
    } catch (err) {
      setError(
        err instanceof ApiError && err.status === 422
          ? "That would leave an organization without an admin."
          : "Could not detach the parent.",
      );
    }
  }

  return (
    <div className="mt-3">
      <div className="mb-1 text-xs font-medium text-slate-500 dark:text-slate-400">Parents</div>
      {error ? (
        <div className="mb-2 rounded-md border border-red-300 bg-red-50 p-2 text-xs text-red-700 dark:border-red-900 dark:bg-red-950 dark:text-red-300">
          {error}
        </div>
      ) : null}
      <ul className="flex flex-col gap-1">
        {parents.map((p) => (
          <li key={p.id} className="flex items-center justify-between text-sm">
            <Link to={`/organizations/${p.id}`} className="hover:underline">
              {p.name}
            </Link>
            {canDetach ? (
              <Button size="sm" variant="ghost" onClick={() => void detach(p)}>
                Detach
              </Button>
            ) : null}
          </li>
        ))}
      </ul>
    </div>
  );
}

function SubOrgDialog({ parentID, onClose }: { parentID: string; onClose: () => void }) {
  const create = useCreateSubOrg();
  const [name, setName] = useState("");
  const [error, setError] = useState<string | null>(null);

  async function onCreate() {
    setError(null);
    try {
      await create.mutateAsync({ parentID, body: { name: name.trim() } });
      onClose();
    } catch (err) {
      setError(err instanceof ApiError ? err.message || "Could not create the sub-organization." : "Could not create.");
    }
  }

  return (
    <Dialog open onOpenChange={(o) => !o && onClose()} title="New sub-organization">
      <div className="flex flex-col gap-3">
        <Field label="Name" htmlFor="suborg-name">
          <Input id="suborg-name" value={name} onChange={(e) => setName(e.target.value)} />
        </Field>
        {error ? (
          <div className="rounded-md border border-red-300 bg-red-50 p-2 text-xs text-red-700 dark:border-red-900 dark:bg-red-950 dark:text-red-300">
            {error}
          </div>
        ) : null}
        <div className="flex justify-end gap-2">
          <Button variant="secondary" onClick={onClose}>
            Cancel
          </Button>
          <Button onClick={() => void onCreate()} disabled={create.isPending || name.trim() === ""}>
            {create.isPending ? "Creating…" : "Create"}
          </Button>
        </div>
      </div>
    </Dialog>
  );
}

function AddParentDialog({ orgID, onClose }: { orgID: string; onClose: () => void }) {
  const add = useAddOrgParent();
  const orgs = useListOrganizations();
  const descendants = useOrgDescendants(orgID);
  const parents = useOrgParents(orgID);
  const [parentID, setParentID] = useState("");
  const [error, setError] = useState<string | null>(null);

  // Exclude self, existing parents, and descendants (which would form
  // a cycle — the backend rejects it too).
  const excluded = useMemo(() => {
    const s = new Set<string>([orgID]);
    for (const d of descendants.data?.items ?? []) s.add(d.id);
    for (const p of parents.data?.items ?? []) s.add(p.id);
    return s;
  }, [orgID, descendants.data, parents.data]);

  const options = (orgs.data?.items ?? []).filter((o) => !excluded.has(o.id));

  async function onAdd() {
    setError(null);
    try {
      await add.mutateAsync({ orgID, body: { parent_id: parentID } });
      onClose();
    } catch (err) {
      setError(
        err instanceof ApiError && err.status === 422
          ? "That parent would create a cycle in the graph."
          : "Could not add the parent.",
      );
    }
  }

  return (
    <Dialog open onOpenChange={(o) => !o && onClose()} title="Add a parent organization">
      <div className="flex flex-col gap-3">
        {orgs.isError ? (
          <p className="text-xs text-slate-500">
            Listing organizations requires platform admin. Paste a parent organization id below.
          </p>
        ) : null}
        {options.length > 0 ? (
          <Field label="Parent organization" htmlFor="add-parent-sel">
            <Select id="add-parent-sel" value={parentID} onChange={(e) => setParentID(e.target.value)}>
              <option value="">Select…</option>
              {options.map((o) => (
                <option key={o.id} value={o.id}>
                  {o.name}
                </option>
              ))}
            </Select>
          </Field>
        ) : (
          <Field label="Parent organization id" htmlFor="add-parent-id">
            <Input id="add-parent-id" value={parentID} onChange={(e) => setParentID(e.target.value)} />
          </Field>
        )}
        {error ? (
          <div className="rounded-md border border-red-300 bg-red-50 p-2 text-xs text-red-700 dark:border-red-900 dark:bg-red-950 dark:text-red-300">
            {error}
          </div>
        ) : null}
        <div className="flex justify-end gap-2">
          <Button variant="secondary" onClick={onClose}>
            Cancel
          </Button>
          <Button onClick={() => void onAdd()} disabled={add.isPending || parentID.trim() === ""}>
            {add.isPending ? "Adding…" : "Add parent"}
          </Button>
        </div>
      </div>
    </Dialog>
  );
}
