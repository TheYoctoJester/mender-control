import type { ReactNode } from "react";
import { cn } from "./cn";

// Th and Td were redefined locally on every page that rendered a
// table. Lifted into shared primitives so a styling tweak (e.g.
// changing the uppercase tracking-wide treatment on column headers)
// is one edit, not twelve.
//
// Use the surrounding <table>/<thead>/<tbody>/<tr> from JSX directly;
// the tag-soup is mild and keeping table semantics local helps when
// individual pages need rowspan/colspan tricks.

export function Th({
  children,
  className,
  align = "left",
}: {
  children: ReactNode;
  className?: string;
  align?: "left" | "right";
}) {
  return (
    <th
      className={cn(
        "px-4 py-2 text-xs font-medium uppercase tracking-wide text-slate-500",
        align === "right" ? "text-right" : "text-left",
        className,
      )}
    >
      {children}
    </th>
  );
}

export function Td({
  children,
  className,
  align = "left",
  colSpan,
}: {
  children: ReactNode;
  className?: string;
  align?: "left" | "right";
  colSpan?: number;
}) {
  return (
    <td
      colSpan={colSpan}
      className={cn(
        "px-4 py-2 text-sm",
        align === "right" ? "text-right" : "",
        className,
      )}
    >
      {children}
    </td>
  );
}
