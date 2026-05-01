import * as RadixMenu from "@radix-ui/react-dropdown-menu";
import type { ReactNode } from "react";
import { cn } from "./cn";

// Thin wrappers around Radix DropdownMenu so the call sites read
// like a regular component tree without the verbosity. The styling
// here is the chrome shared by every menu in the SPA — header
// menus, future row-overflow menus, etc.

export const Menu = RadixMenu.Root;

export function MenuTrigger({
  children,
  className,
  asChild,
}: {
  children: ReactNode;
  className?: string;
  asChild?: boolean;
}) {
  return (
    <RadixMenu.Trigger className={className} asChild={asChild}>
      {children}
    </RadixMenu.Trigger>
  );
}

export function MenuContent({
  children,
  align = "end",
  sideOffset = 6,
  className,
}: {
  children: ReactNode;
  align?: "start" | "center" | "end";
  sideOffset?: number;
  className?: string;
}) {
  return (
    <RadixMenu.Portal>
      <RadixMenu.Content
        align={align}
        sideOffset={sideOffset}
        className={cn(
          "z-50 min-w-[12rem] overflow-hidden rounded-md border border-slate-200 bg-white p-1 shadow-lg outline-none dark:border-slate-800 dark:bg-slate-900",
          className,
        )}
      >
        {children}
      </RadixMenu.Content>
    </RadixMenu.Portal>
  );
}

type MenuItemProps = {
  children: ReactNode;
  onSelect?: (event: Event) => void;
  disabled?: boolean;
  destructive?: boolean;
};

export function MenuItem({ children, onSelect, disabled, destructive }: MenuItemProps) {
  return (
    <RadixMenu.Item
      onSelect={onSelect}
      disabled={disabled}
      className={cn(
        "flex cursor-pointer items-center gap-2 rounded px-3 py-1.5 text-sm outline-none",
        "data-[highlighted]:bg-slate-100 dark:data-[highlighted]:bg-slate-800",
        "data-[disabled]:pointer-events-none data-[disabled]:opacity-50",
        destructive
          ? "text-red-700 data-[highlighted]:bg-red-50 dark:text-red-400 dark:data-[highlighted]:bg-red-950"
          : "text-slate-700 dark:text-slate-200",
      )}
    >
      {children}
    </RadixMenu.Item>
  );
}

export function MenuSeparator() {
  return <RadixMenu.Separator className="my-1 h-px bg-slate-200 dark:bg-slate-800" />;
}

export function MenuLabel({ children }: { children: ReactNode }) {
  return (
    <RadixMenu.Label className="px-3 pb-1 pt-1.5 text-xs uppercase tracking-wide text-slate-400">
      {children}
    </RadixMenu.Label>
  );
}
