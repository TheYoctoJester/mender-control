import { createContext, useCallback, useContext, useMemo, useRef, useState } from "react";
import type { ReactNode } from "react";
import { Button } from "./Button";
import { Dialog } from "./Dialog";

// Confirm options drive the visual + copy of a single confirm
// invocation. tone="danger" turns the confirm button red — used for
// delete / abort / revoke flows.
export type ConfirmOptions = {
  title: string;
  body?: ReactNode;
  confirmLabel?: string;
  cancelLabel?: string;
  tone?: "primary" | "danger";
};

// confirmFn returns a Promise that resolves true when the user clicks
// confirm and false on cancel / dismiss. Drop-in replacement for
// window.confirm(): `if (!await confirm({title}); return;`.
export type ConfirmFn = (opts: ConfirmOptions) => Promise<boolean>;

const ConfirmContext = createContext<ConfirmFn | null>(null);

// useConfirm returns the imperative confirm function. Throws if the
// caller's tree isn't wrapped in <ConfirmProvider>.
export function useConfirm(): ConfirmFn {
  const ctx = useContext(ConfirmContext);
  if (!ctx) {
    throw new Error("useConfirm must be used inside <ConfirmProvider>");
  }
  return ctx;
}

// ConfirmProvider mounts the shared confirm dialog. The hook stores
// pending opts + a resolver so a single dialog covers the whole tree
// without each call site building one. Stack depth is capped at one —
// concurrent calls overwrite the prior; in practice every confirm
// flow is user-driven and serial.
export function ConfirmProvider({ children }: { children: ReactNode }) {
  const [opts, setOpts] = useState<ConfirmOptions | null>(null);
  const resolverRef = useRef<((value: boolean) => void) | null>(null);

  const confirm = useCallback<ConfirmFn>((next) => {
    return new Promise<boolean>((resolve) => {
      // If a previous confirm is still on screen (shouldn't happen),
      // resolve it false so callers don't deadlock.
      if (resolverRef.current) resolverRef.current(false);
      resolverRef.current = resolve;
      setOpts(next);
    });
  }, []);

  const close = useCallback(
    (value: boolean) => {
      const resolve = resolverRef.current;
      resolverRef.current = null;
      setOpts(null);
      resolve?.(value);
    },
    [],
  );

  const ctxValue = useMemo(() => confirm, [confirm]);

  const tone = opts?.tone ?? "primary";
  const confirmVariant = tone === "danger" ? "danger" : "primary";

  return (
    <ConfirmContext.Provider value={ctxValue}>
      {children}
      <Dialog
        open={opts != null}
        onOpenChange={(o) => {
          // Closing the dialog (Escape, overlay click) counts as cancel.
          if (!o) close(false);
        }}
        title={opts?.title ?? ""}
      >
        <div className="flex flex-col gap-3">
          {opts?.body ? (
            <div className="text-sm text-slate-700 dark:text-slate-300">{opts.body}</div>
          ) : null}
          <div className="flex items-center justify-end gap-2 pt-1">
            <Button type="button" variant="secondary" onClick={() => close(false)}>
              {opts?.cancelLabel ?? "Cancel"}
            </Button>
            <Button
              type="button"
              variant={confirmVariant}
              autoFocus
              onClick={() => close(true)}
            >
              {opts?.confirmLabel ?? "Confirm"}
            </Button>
          </div>
        </div>
      </Dialog>
    </ConfirmContext.Provider>
  );
}
