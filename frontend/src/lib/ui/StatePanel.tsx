import type { ReactNode } from "react";

// StatePanel encapsulates the loading / error / empty messages that
// every list-and-detail page used to redefine inline. Use it inside
// a Card body wrapping a query result:
//
//   {q.isLoading ? <StatePanel kind="loading" /> :
//    q.isError   ? <StatePanel kind="error" error={q.error} /> :
//    !q.data?.items.length
//                ? <StatePanel kind="empty" message="No deployments yet." /> :
//    <Table … />}
//
// The component sets a uniform p-8 + centered + small + slate-500
// chrome and adapts the colour for errors. Anything fancier (e.g.
// page-level skeletons, retry buttons) goes in the page itself.
export type StateKind = "loading" | "error" | "empty";

type Props = {
  kind: StateKind;
  message?: ReactNode;
  /** Used when kind="error". Pulls .message off Error-shaped values. */
  error?: unknown;
};

export function StatePanel({ kind, message, error }: Props) {
  if (kind === "loading") {
    return (
      <div className="p-8 text-center text-sm text-slate-500">
        {message ?? "Loading…"}
      </div>
    );
  }
  if (kind === "error") {
    const fallback = (error as Error | undefined)?.message ?? "Something went wrong.";
    return (
      <div className="p-8 text-center text-sm text-red-600">{message ?? fallback}</div>
    );
  }
  return (
    <div className="p-8 text-center text-sm text-slate-500">
      {message ?? "No items."}
    </div>
  );
}
