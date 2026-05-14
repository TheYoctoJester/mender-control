import { useCallback } from "react";
import { useSearchParams } from "react-router-dom";

// useUrlFilter binds a single named URL search-param to a
// useState-shaped getter/setter so list pages can keep filter
// state in the URL. Drill-down links from dashboards arrive
// pre-filtered; the browser back button restores prior state;
// bookmarks survive reloads.
//
// Empty / falsy values are written as "remove this param" so the
// URL stays clean (no ?status=&device_type=).
//
// Generic T is just for caller convenience — the underlying
// storage is always string; T is the "valid value" shape (e.g.
// `DeviceStatus | ""` so the caller can keep its enum-narrowed
// guards).
export function useUrlFilter<T extends string = string>(
  key: string,
  defaultValue: T = "" as T,
): [T, (next: T) => void] {
  const [params, setParams] = useSearchParams();
  const value = (params.get(key) ?? defaultValue) as T;

  const set = useCallback(
    (next: T) => {
      setParams(
        (prev) => {
          const out = new URLSearchParams(prev);
          if (next) {
            out.set(key, next);
          } else {
            out.delete(key);
          }
          return out;
        },
        { replace: true },
      );
    },
    [key, setParams],
  );

  return [value, set];
}
